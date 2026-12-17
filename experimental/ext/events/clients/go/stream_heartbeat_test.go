package eventsclient_test

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/panyam/mcpkit/core"
	eventsclient "github.com/panyam/mcpkit/experimental/ext/events/clients/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStream_SuggestsHeartbeat pins that StreamOptions.Heartbeat goes out as
// heartbeatMs on events/stream (SEP-3415 § Lifecycle → Heartbeat interval).
func TestStream_SuggestsHeartbeat(t *testing.T) {
	c, ss := scriptedStack(t, func(_ int, ctx core.MethodContext, id json.RawMessage) *core.Response {
		return holdOpen(ctx, id, strp("p-0"))
	})
	stream, err := eventsclient.Stream(t.Context(), c, eventsclient.StreamOptions{EventName: "replay.type", Heartbeat: 2 * time.Second})
	require.NoError(t, err)
	defer stream.Stop()

	ss.awaitCall(t, 1, time.Second)
	assert.EqualValues(t, 2000, ss.call(0)["heartbeatMs"])
}

// TestStream_DeadAfterThreeGrants pins the Final deadline: no message for
// three times the granted heartbeatMs, counted from active, means the stream
// is dead. The server grants 60ms and then goes silent without a single
// heartbeat, so the client has only the grant to go on.
func TestStream_DeadAfterThreeGrants(t *testing.T) {
	const grant = 60 * time.Millisecond
	var activeAt atomic.Int64 // unix nanos of the first active
	c, ss := scriptedStack(t, func(n int, ctx core.MethodContext, id json.RawMessage) *core.Response {
		if n == 1 {
			activeAt.Store(time.Now().UnixNano())
			ctx.Notify("notifications/events/active", map[string]any{"cursor": "p-0", "heartbeatMs": grant.Milliseconds()})
			<-ctx.Done()
			return core.NewResponse(id, map[string]any{"_meta": map[string]any{}})
		}
		return holdOpen(ctx, id, strp("p-0"))
	})
	stream, err := eventsclient.Stream(t.Context(), c, eventsclient.StreamOptions{EventName: "replay.type"})
	require.NoError(t, err)
	defer stream.Stop()

	ss.awaitCall(t, 2, 2*time.Second)
	assert.GreaterOrEqual(t, time.Since(time.Unix(0, activeAt.Load())), 3*grant-10*time.Millisecond,
		"reconnected before three grants of silence")
}
