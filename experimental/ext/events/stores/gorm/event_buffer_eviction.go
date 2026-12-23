package gormstore

import (
	"context"
	"log"
	"time"

	"gorm.io/gorm"

	ekgorm "github.com/panyam/eventkit/gorm"
)

// EventBufferEvictionSweeper periodically deletes expired rows from the
// EventBufferStore's table. Run one per replica. Two sweepers deleting
// the same rows is harmless: the second DELETE finds nothing.
//
//	sw := gormstore.NewEventBufferEvictionSweeper(db, 60*time.Second)
//	go sw.Run(ctx)
//
// It wraps eventkit's gorm Sweeper (issue 1817).
type EventBufferEvictionSweeper struct {
	sw *ekgorm.Sweeper
}

// NewEventBufferEvictionSweeper returns a sweeper that fires every
// interval. interval <= 0 means 60s. The default logger is log.Printf.
func NewEventBufferEvictionSweeper(db *gorm.DB, interval time.Duration, opts ...EvictionOption) *EventBufferEvictionSweeper {
	cfg := &evictionConfig{logf: log.Printf}
	for _, o := range opts {
		o(cfg)
	}
	return &EventBufferEvictionSweeper{sw: ekgorm.NewSweeper(db, ekgorm.SweeperOptions{
		Table:    EventBufferTable,
		Interval: interval,
		Logger:   cfg.logf,
	})}
}

type evictionConfig struct {
	logf func(format string, args ...any)
}

// EvictionOption configures a sweeper.
type EvictionOption func(*evictionConfig)

// WithEvictionLogger sets the logger. nil keeps log.Printf.
func WithEvictionLogger(f func(format string, args ...any)) EvictionOption {
	return func(c *evictionConfig) {
		if f != nil {
			c.logf = f
		}
	}
}

// Run sweeps once at start, then every interval, until ctx ends. A
// failed sweep is logged and the loop goes on. Run returns nil.
func (s *EventBufferEvictionSweeper) Run(ctx context.Context) error {
	return s.sw.Run(ctx)
}
