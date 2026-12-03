package events

import "time"

// WebhookRetryPolicy caps how long a server keeps retrying one webhook
// delivery after retryable failures (5xx responses and transport errors).
// SEP-3415 § "Webhook event delivery": servers SHOULD cap both the attempt
// count and the elapsed retry window, and SHOULD NOT retry indefinitely.
//
// A zero field takes its default from DefaultWebhookRetryPolicy.
type WebhookRetryPolicy struct {
	// MaxAttempts counts every POST of one message, the first one included.
	MaxAttempts int
	// MaxElapsed is measured from the first attempt. A retry whose backoff
	// would end at or past it is not made.
	MaxElapsed time.Duration
	// InitialBackoff is the wait before the first retry. Each later wait
	// doubles, up to MaxBackoff. Set both to one value for a fixed gap.
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
}

// DefaultWebhookRetryPolicy is 4 attempts with a 500ms backoff doubling to
// 5s, so a message gives up after about 3.5s of waiting. MaxElapsed is 15
// minutes, the top of the SEP's suggested window. The attempt cap binds
// first under these defaults. The elapsed cap matters for a policy with a
// higher count or a longer backoff.
func DefaultWebhookRetryPolicy() WebhookRetryPolicy {
	return WebhookRetryPolicy{
		MaxAttempts:    4,
		MaxElapsed:     15 * time.Minute,
		InitialBackoff: 500 * time.Millisecond,
		MaxBackoff:     5 * time.Second,
	}
}

// orDefaults fills each zero field from base.
func (p WebhookRetryPolicy) orDefaults(base WebhookRetryPolicy) WebhookRetryPolicy {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = base.MaxAttempts
	}
	if p.MaxElapsed <= 0 {
		p.MaxElapsed = base.MaxElapsed
	}
	if p.InitialBackoff <= 0 {
		p.InitialBackoff = base.InitialBackoff
	}
	if p.MaxBackoff <= 0 {
		p.MaxBackoff = base.MaxBackoff
	}
	if p.MaxBackoff < p.InitialBackoff {
		p.MaxBackoff = p.InitialBackoff
	}
	return p
}

// WithWebhookRetryPolicy sets the retry policy for every delivery. Zero
// fields keep their defaults.
func WithWebhookRetryPolicy(p WebhookRetryPolicy) WebhookOption {
	return func(r *WebhookRegistry) {
		r.retryPolicy = p.orDefaults(DefaultWebhookRetryPolicy())
	}
}

// WithWebhookRetryPolicyFunc picks a policy per delivery, for example a
// longer window for one tenant. The registry calls f once per message,
// before the first attempt. Zero fields in its result come from the
// registry-wide policy.
func WithWebhookRetryPolicyFunc(f func(WebhookTarget) WebhookRetryPolicy) WebhookOption {
	return func(r *WebhookRegistry) { r.retryPolicyFunc = f }
}

func (r *WebhookRegistry) retryPolicyFor(t WebhookTarget) WebhookRetryPolicy {
	if r.retryPolicyFunc == nil {
		return r.retryPolicy
	}
	return r.retryPolicyFunc(t).orDefaults(r.retryPolicy)
}

// DeliveryAbandonReason names the cap that ended a delivery's retries.
type DeliveryAbandonReason string

const (
	DeliveryAbandonedAttempts DeliveryAbandonReason = "attempts"
	DeliveryAbandonedElapsed  DeliveryAbandonReason = "elapsed"
)

// DeliveryAbandoned describes one message the server gave up on after
// retryable failures.
type DeliveryAbandoned struct {
	Target    WebhookTarget
	EventName string
	// WebhookID is the message's webhook-id header, the same on every attempt.
	WebhookID string
	Reason    DeliveryAbandonReason
	// Attempts is how many POSTs were made, the first one included.
	Attempts  int
	LastError DeliveryErrorBucket
}

// WithWebhookOnDeliveryAbandoned registers a hook that fires when a message
// runs out of retries, for example to feed a dead-letter queue or a metric.
// It fires after the failure is recorded on the target's deliveryStatus. It
// does not fire for 3xx, 4xx, 410 or 413, which end a delivery without
// retrying. Multiple calls accumulate.
func WithWebhookOnDeliveryAbandoned(h func(DeliveryAbandoned)) WebhookOption {
	return func(r *WebhookRegistry) {
		if h != nil {
			r.onAbandoned = append(r.onAbandoned, h)
		}
	}
}
