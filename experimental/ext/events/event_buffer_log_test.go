package events

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A reader that has seen every removed event missed nothing, so Poll must
// not send it back to resync. A reader one event behind did miss one.
func TestLogEventBufferStore_TruncatedOnlyWhenAnUnseenEventIsGone(t *testing.T) {
	ctx := t.Context()
	store := NewInMemoryEventBufferStore(100)
	poll := func(cursor string) PollEventsResponse {
		resp, err := store.Poll(ctx, PollEventsRequest{SourceName: "s", Cursor: cursor, Limit: 10})
		require.NoError(t, err)
		return resp
	}
	add := func(cursor string) {
		_, err := store.Append(ctx, AppendEventRequest{SourceName: "s", Event: makeTestEvent(cursor, "e"+cursor)})
		require.NoError(t, err)
	}
	add("8")
	add("9")
	add("10")
	_, err := store.Truncate(ctx, TruncateEventsRequest{SourceName: "s", BeforeCursor: "10"})
	require.NoError(t, err)

	caughtUp := poll("10")
	assert.False(t, caughtUp.Truncated, "empty buffer, caught-up reader")
	assert.Equal(t, "10", caughtUp.NextCursor)
	assert.True(t, poll("9").Truncated, "event 10 is gone and unseen")

	add("11")
	resumed := poll("10")
	assert.False(t, resumed.Truncated, "caught-up reader after a new event")
	require.Len(t, resumed.Events, 1)
	assert.Equal(t, "11", *resumed.Events[0].Cursor)
	assert.True(t, poll("9").Truncated)
}

// No cursor follows the largest one, so a Poll from it finds nothing and
// must not wrap around to the start.
func TestLogEventBufferStore_PollAfterLargestCursor(t *testing.T) {
	ctx := t.Context()
	store := NewInMemoryEventBufferStore(100)
	const largest = "18446744073709551615"
	_, err := store.Append(ctx, AppendEventRequest{SourceName: "s", Event: makeTestEvent(largest, "e")})
	require.NoError(t, err)
	_, err = store.Truncate(ctx, TruncateEventsRequest{SourceName: "s"})
	require.NoError(t, err)
	resp, err := store.Poll(ctx, PollEventsRequest{SourceName: "s", Cursor: largest, Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, resp.Events)
	assert.False(t, resp.Truncated)
	assert.Equal(t, largest, resp.NextCursor)
}
