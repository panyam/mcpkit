package gormstore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/panyam/mcpkit/experimental/ext/events"
)

// Say a source goes quiet for longer than the buffer TTL and the sweeper
// empties it. A caught-up poller missed nothing and must not be told to
// resync, while a poller with unseen expired events must be.
func TestEventBufferEviction_TruncatedOnlyForReadersBehind(t *testing.T) {
	dbs := map[string]func(*testing.T) *gorm.DB{"sqlite": openSQLite}
	if dsn := postgresDSN(); dsn != "" {
		dbs["postgres"] = func(t *testing.T) *gorm.DB { return openPostgres(t, dsn) }
	}
	for name, open := range dbs {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			db := open(t)
			s, err := NewEventBufferStore(db, WithProvideCursors(), WithBufferTTL(time.Millisecond))
			require.NoError(t, err)
			var cursors []string
			for range 2 {
				resp, err := s.Append(ctx, events.AppendEventRequest{SourceName: "quiet", Event: events.Event{Name: "quiet"}})
				require.NoError(t, err)
				cursors = append(cursors, resp.Cursor)
			}
			go func() { _ = NewEventBufferEvictionSweeper(db, 5*time.Millisecond).Run(ctx) }()
			require.Eventually(t, func() bool {
				l, err := s.Latest(ctx, events.LatestCursorRequest{SourceName: "quiet"})
				return err == nil && l.Cursor == ""
			}, 5*time.Second, 5*time.Millisecond)

			poll := func(c string) events.PollEventsResponse {
				resp, err := s.Poll(ctx, events.PollEventsRequest{SourceName: "quiet", Cursor: c, Limit: 10})
				require.NoError(t, err)
				return resp
			}
			assert.False(t, poll(cursors[1]).Truncated, "caught-up reader")
			assert.Equal(t, cursors[1], poll(cursors[1]).NextCursor)
			assert.True(t, poll(cursors[0]).Truncated, "reader one event behind")
		})
	}
}
