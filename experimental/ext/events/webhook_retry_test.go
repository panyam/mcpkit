package events

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retryProbe is a receiver that answers every POST with status. It records
// each attempt's webhook-id and arrival time.
type retryProbe struct {
	srv   *httptest.Server
	hits  atomic.Int32
	mu    sync.Mutex
	ids   []string
	times []time.Time
}

func newRetryProbe(t *testing.T, status int) *retryProbe {
	p := &retryProbe{}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		p.hits.Add(1)
		p.mu.Lock()
		p.ids = append(p.ids, req.Header.Get("webhook-id"))
		p.times = append(p.times, time.Now())
		p.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

// abandonedSink collects DeliveryAbandoned values from the hook.
type abandonedSink struct {
	mu  sync.Mutex
	got []DeliveryAbandoned
}

func (s *abandonedSink) hook(a DeliveryAbandoned) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, a)
}

func (s *abandonedSink) wait(t *testing.T) DeliveryAbandoned {
	t.Helper()
	require.Eventually(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.got) > 0
	}, 5*time.Second, 5*time.Millisecond, "abandonment hook never fired")
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got[0]
}

func deliverRetryProbe(r *WebhookRegistry, url string) {
	r.Register(RegisterParams{CanonicalKey: []byte("k"), DerivedID: "sub_retry", URL: url, Secret: "whsec_secret"})
	r.Deliver(context.Background(), MakeEvent("fake.event", "evt_retry", "1", time.Now(), map[string]string{"text": "x"}))
}

func retryTestRegistry(opts ...WebhookOption) *WebhookRegistry {
	base := []WebhookOption{WithWebhookAllowPrivateNetworks(true), WithUnsafeWebhookAllowPlaintextCallbacks(), WithUnsafeSkipEndpointVerification()}
	return NewWebhookRegistry(append(base, opts...)...)
}

// The defaults keep the shape deliver had before the policy existed:
// 4 attempts, 500ms doubling to 5s. The elapsed cap is 15 minutes.
func TestWebhookRetryPolicy_Defaults(t *testing.T) {
	assert.Equal(t, WebhookRetryPolicy{
		MaxAttempts:    4,
		MaxElapsed:     15 * time.Minute,
		InitialBackoff: 500 * time.Millisecond,
		MaxBackoff:     5 * time.Second,
	}, DefaultWebhookRetryPolicy())
	assert.Equal(t, DefaultWebhookRetryPolicy(), NewWebhookRegistry().retryPolicy)
}

// Zero fields in a supplied policy keep their defaults.
func TestWebhookRetryPolicy_ZeroFieldsKeepDefaults(t *testing.T) {
	r := NewWebhookRegistry(WithWebhookRetryPolicy(WebhookRetryPolicy{MaxAttempts: 7}))
	want := DefaultWebhookRetryPolicy()
	want.MaxAttempts = 7
	assert.Equal(t, want, r.retryPolicy)
}

// A 503 receiver gets exactly MaxAttempts POSTs of one message, all with one
// webhook-id. The hook then reports the attempt cap.
func TestWebhookRetry_AttemptCap(t *testing.T) {
	p := newRetryProbe(t, http.StatusServiceUnavailable)
	sink := &abandonedSink{}
	r := retryTestRegistry(
		WithWebhookRetryPolicy(WebhookRetryPolicy{MaxAttempts: 3, InitialBackoff: 5 * time.Millisecond, MaxBackoff: 5 * time.Millisecond}),
		WithWebhookOnDeliveryAbandoned(sink.hook),
	)
	deliverRetryProbe(r, p.srv.URL)

	a := sink.wait(t)
	assert.Equal(t, DeliveryAbandonedAttempts, a.Reason)
	assert.Equal(t, 3, a.Attempts)
	assert.Equal(t, DeliveryError5xx, a.LastError)
	assert.Equal(t, "fake.event", a.EventName)
	assert.Equal(t, int32(3), p.hits.Load())
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, id := range p.ids {
		assert.Equal(t, a.WebhookID, id, "every attempt reuses the message's webhook-id")
	}
	// The failure is recorded before the hook fires.
	assert.Equal(t, DeliveryError5xx, r.DeliveryStatus([]byte("k")).LastError)
}

// With a high attempt count, the elapsed cap ends the retries: a retry whose
// backoff would end at or past MaxElapsed is not made.
func TestWebhookRetry_ElapsedCap(t *testing.T) {
	p := newRetryProbe(t, http.StatusServiceUnavailable)
	sink := &abandonedSink{}
	gap := 40 * time.Millisecond
	r := retryTestRegistry(
		WithWebhookRetryPolicy(WebhookRetryPolicy{MaxAttempts: 50, MaxElapsed: 150 * time.Millisecond, InitialBackoff: gap, MaxBackoff: gap}),
		WithWebhookOnDeliveryAbandoned(sink.hook),
	)
	deliverRetryProbe(r, p.srv.URL)

	a := sink.wait(t)
	assert.Equal(t, DeliveryAbandonedElapsed, a.Reason)
	// Attempts at about 0, 40, 80 and 120ms. A fifth would end near 160ms.
	assert.Equal(t, 4, a.Attempts)
	assert.Equal(t, int32(a.Attempts), p.hits.Load())
	p.mu.Lock()
	defer p.mu.Unlock()
	assert.Less(t, p.times[len(p.times)-1].Sub(p.times[0]), 150*time.Millisecond)
}

// The per-target func overrides the registry policy, and its zero fields come
// from the registry policy.
func TestWebhookRetry_PolicyFuncPerTarget(t *testing.T) {
	p := newRetryProbe(t, http.StatusBadGateway)
	sink := &abandonedSink{}
	var seen atomic.Value
	r := retryTestRegistry(
		WithWebhookRetryPolicy(WebhookRetryPolicy{MaxAttempts: 9, InitialBackoff: time.Millisecond}),
		WithWebhookRetryPolicyFunc(func(t WebhookTarget) WebhookRetryPolicy {
			seen.Store(t.URL)
			return WebhookRetryPolicy{MaxAttempts: 2}
		}),
		WithWebhookOnDeliveryAbandoned(sink.hook),
	)
	deliverRetryProbe(r, p.srv.URL)

	a := sink.wait(t)
	assert.Equal(t, 2, a.Attempts)
	assert.Equal(t, p.srv.URL, seen.Load())
}

// Non-retryable statuses end a delivery without the hook.
func TestWebhookRetry_HookSkipsNonRetryable(t *testing.T) {
	for _, status := range []int{http.StatusGone, http.StatusRequestEntityTooLarge, http.StatusBadRequest, http.StatusFound} {
		p := newRetryProbe(t, status)
		sink := &abandonedSink{}
		r := retryTestRegistry(withFastRetries(), WithWebhookOnDeliveryAbandoned(sink.hook))
		deliverRetryProbe(r, p.srv.URL)
		time.Sleep(100 * time.Millisecond)
		assert.Equal(t, int32(1), p.hits.Load(), "status %d", status)
		sink.mu.Lock()
		assert.Empty(t, sink.got, "status %d", status)
		sink.mu.Unlock()
	}
}

// A receiver that recovers stops the retries, and nothing is abandoned.
func TestWebhookRetry_SuccessAfterFailureNoHook(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) < 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	sink := &abandonedSink{}
	r := retryTestRegistry(withFastRetries(), WithWebhookOnDeliveryAbandoned(sink.hook))
	deliverRetryProbe(r, srv.URL)
	require.Eventually(t, func() bool { return n.Load() == 2 }, 2*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	sink.mu.Lock()
	defer sink.mu.Unlock()
	assert.Empty(t, sink.got)
}
