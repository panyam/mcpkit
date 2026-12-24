package gormstore

import (
	"gorm.io/gorm"

	ekgorm "github.com/panyam/eventkit/gorm"

	"github.com/panyam/mcpkit/experimental/ext/events"
)

// EventBufferTable is the entries table the GORM EventBufferStore uses.
// eventkit adds a second table, EventBufferTable + "_streams", with one
// row per source. Before eventkit (issue 1817) the store used
// `event_buffer`, with a different schema. Nothing reads that table any more, and its rows expired within
// the buffer TTL, so an operator can drop it after upgrading.
const EventBufferTable = "mcpkit_event_log"

// NewEventBufferStore returns a GORM-backed EventBufferStore: an
// events.LogEventBufferStore over eventkit's gorm Log. db must be
// writable. AutoMigrate creates the table unless WithoutAutoMigrate is
// passed. Every Append sets the row to expire after the BufferTTL.
//
// The caller owns the connection. Expired rows stay until an
// EventBufferEvictionSweeper deletes them; run one per replica.
//
// With WithProvideCursors the store mints cursors 1, 2, 3 per source
// from a counter in the streams table, and implements events.CursorProvidingStore for every
// source (issue 833). Otherwise it keeps the caller's cursors.
func NewEventBufferStore(db *gorm.DB, opts ...Option) (events.EventBufferStore, error) {
	cfg := defaultConfig()
	for _, opt := range opts {
		opt(cfg)
	}
	log, err := ekgorm.NewLog(db, ekgorm.LogOptions[events.Event]{
		Table:           EventBufferTable,
		TTL:             cfg.bufferTTL,
		SkipAutoMigrate: cfg.skipAutoMigrate,
	})
	if err != nil {
		return nil, err
	}
	return events.NewLogEventBufferStore(log, cfg.provideCursors), nil
}
