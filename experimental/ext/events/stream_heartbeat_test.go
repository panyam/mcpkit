package events

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHeartbeatPolicy_Grant pins how a suggested heartbeatMs becomes the
// grant (SEP-3415 § Lifecycle → Heartbeat interval, #1733): honored within
// the bounds, clamped outside them, and the default without a suggestion.
func TestHeartbeatPolicy_Grant(t *testing.T) {
	ms := func(v int64) *int64 { return &v }
	p := newHeartbeatPolicy(Config{})
	for _, tc := range []struct {
		name    string
		suggest *int64
		want    time.Duration
	}{
		{"no suggestion", nil, 30 * time.Second},
		{"zero is no suggestion", ms(0), 30 * time.Second},
		{"negative is no suggestion", ms(-5), 30 * time.Second},
		{"inside the bounds", ms(5000), 5 * time.Second},
		{"below the minimum", ms(200), time.Second},
		{"above the maximum", ms(600_000), 60 * time.Second},
	} {
		assert.Equal(t, tc.want, p.grant(tc.suggest), tc.name)
	}

	// A configured default outside the bounds widens them to include it.
	wide := newHeartbeatPolicy(Config{StreamHeartbeatInterval: 90 * time.Second})
	assert.Equal(t, 90*time.Second, wide.grant(ms(120_000)))
	narrow := newHeartbeatPolicy(Config{StreamHeartbeatInterval: 50 * time.Millisecond})
	assert.Equal(t, 50*time.Millisecond, narrow.grant(ms(10)))
}

func activeGrant(t *testing.T, n capturedNotif) int64 {
	t.Helper()
	var p struct {
		HeartbeatMs *int64 `json:"heartbeatMs"`
	}
	require.NoError(t, json.Unmarshal(n.params, &p))
	require.NotNil(t, p.HeartbeatMs, "active must carry heartbeatMs: %s", n.params)
	return *p.HeartbeatMs
}

// TestStream_ActiveCarriesClampedGrant pins that the confirmation carries
// the grant, and that a heartbeat follows at the granted interval rather
// than the configured default.
func TestStream_ActiveCarriesClampedGrant(t *testing.T) {
	st := newStreamTestStack(t, "test-principal", withStreamHeartbeatBounds(40*time.Millisecond, time.Hour))
	params := validStreamParams()
	params["heartbeatMs"] = 10 // below the 40ms minimum
	rs := st.startStream(t, params)
	defer rs.endAndAwait(t, time.Second)

	assert.EqualValues(t, 40, activeGrant(t, expectNotif(t, st.notifs, "notifications/events/active", time.Second)))
	expectNotif(t, st.notifs, "notifications/events/heartbeat", time.Second)
}

// TestStream_NoSuggestionGrantsDefault pins the grant for a client that
// suggests nothing: the configured default.
func TestStream_NoSuggestionGrantsDefault(t *testing.T) {
	st := newStreamTestStack(t, "test-principal")
	rs := st.startStream(t, validStreamParams())
	defer rs.endAndAwait(t, time.Second)

	assert.EqualValues(t, time.Hour.Milliseconds(), activeGrant(t, expectNotif(t, st.notifs, "notifications/events/active", time.Second)))
}

// TestStream_TruncationActiveCarriesGrant pins "on every active": the fresh
// active sent after a gap carries the grant too.
func TestStream_TruncationActiveCarriesGrant(t *testing.T) {
	st := newStreamTestStack(t, "test-principal", withStreamHeartbeatBounds(10*time.Millisecond, time.Hour))
	params := validStreamParams()
	params["heartbeatMs"] = 5000
	rs := st.startStream(t, params)
	defer rs.endAndAwait(t, time.Second)

	expectNotif(t, st.notifs, "notifications/events/active", time.Second)
	require.NoError(t, st.yield(context.Background(), fakePayload{}))
	expectNotif(t, st.notifs, "notifications/events/event", time.Second)
	require.NoError(t, st.source.YieldGap())
	assert.EqualValues(t, 5000, activeGrant(t, expectNotif(t, st.notifs, "notifications/events/active", time.Second)))
}

// TestStream_EventResetsHeartbeat pins "whenever heartbeatMs passes without
// any other message": an event restarts the clock, so the next heartbeat
// comes a full grant after the event, not on the old schedule.
func TestStream_EventResetsHeartbeat(t *testing.T) {
	const grant = 300 * time.Millisecond
	st := newStreamTestStack(t, "test-principal", withStreamHeartbeatBounds(10*time.Millisecond, time.Hour))
	params := validStreamParams()
	params["heartbeatMs"] = grant.Milliseconds()
	rs := st.startStream(t, params)
	defer rs.endAndAwait(t, time.Second)

	expectNotif(t, st.notifs, "notifications/events/active", time.Second)
	time.Sleep(grant * 2 / 3)
	require.NoError(t, st.yield(context.Background(), fakePayload{}))
	expectNotif(t, st.notifs, "notifications/events/event", time.Second)
	eventAt := time.Now()

	expectNotif(t, st.notifs, "notifications/events/heartbeat", 2*grant)
	assert.GreaterOrEqual(t, time.Since(eventAt), grant*3/4,
		"heartbeat came on the old schedule instead of a grant after the event")
}
