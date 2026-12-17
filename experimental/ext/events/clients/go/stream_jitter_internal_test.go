package eventsclient

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestReconnectWait_IsFullJitter pins the SHOULD that clients wait a random
// jitter before reconnecting: every wait falls between zero and the backoff,
// and the waits vary, so a server restart does not bring every client back
// at the same moment.
func TestReconnectWait_IsFullJitter(t *testing.T) {
	const backoff = time.Second
	seen := map[time.Duration]bool{}
	for range 200 {
		w := reconnectWait(backoff)
		assert.GreaterOrEqual(t, w, time.Duration(0))
		assert.LessOrEqual(t, w, backoff)
		seen[w] = true
	}
	assert.Greater(t, len(seen), 100, "waits barely vary: %d distinct of 200", len(seen))
}
