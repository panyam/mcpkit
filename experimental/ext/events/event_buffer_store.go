package events

import (
	"context"

	"github.com/panyam/eventkit"
)

// EventBufferStore is the storage seam behind YieldingSource's poll
// buffer. The default in-memory implementation (InMemoryEventBufferStore
// in this file) matches the historical ring behavior bit-for-bit;
// alternative implementations plug in via WithEventBufferStore on
// YieldingSource so multi-replica deployments can share a common
// backend (e.g., Postgres-backed via stores/gorm) and answer Poll
// consistently regardless of which replica nginx routes the request
// to.
//
// Each event-source instance (`(YieldingSource[Data]).Def().Name`) is
// a logically independent buffer namespace. Implementations MUST
// partition state by the SourceName field — two YieldingSources with
// different Def().Name MUST NOT see each other's Append'd events.
//
// API shape: every method follows the gRPC-style
//
//	Method(ctx context.Context, req XRequest) (XResponse, error)
//
// convention pinned in STORAGE_SEAMS.md. ctx threads cancellation,
// deadlines, and trace context. Application-level state (Events,
// NextCursor, Truncated) lives on the response; error is reserved
// for storage-layer failures.
//
// Concurrency contract: YieldingSource takes its own write lock
// around Append calls, so a single-source implementation does NOT
// need internal locks against concurrent Appends from the same
// source. Implementations that share state across multiple sources
// (Postgres) or that allow concurrent Poll while Append runs MUST
// take their own locks.
type EventBufferStore interface {
	// Append records a single yielded event. Caller MUST set
	// AppendEventRequest.SourceName + Event.EventID + Event.Cursor.
	Append(ctx context.Context, req AppendEventRequest) (AppendEventResponse, error)

	// Poll returns up to Limit events from SourceName whose cursor is
	// strictly greater than Cursor. Cursor=="" means "start from now"
	// — return zero events + the source's current Latest cursor.
	//
	// Response.Truncated=true when the requested Cursor is older than
	// the oldest event the store still has (slice the client wanted
	// has been evicted). Clients re-subscribe from Latest. Per spec,
	// Truncated=true is the replay-failure signal.
	Poll(ctx context.Context, req PollEventsRequest) (PollEventsResponse, error)

	// Latest returns the cursor of the most recent Append'd event
	// for SourceName. Used by YieldingSource.Latest() to answer
	// `cursor: null` subscribe resolution. Empty when the source has
	// never been Append'd to (or has been fully evicted).
	Latest(ctx context.Context, req LatestCursorRequest) (LatestCursorResponse, error)

	// Recent returns the most recent N events for SourceName,
	// ordered oldest-first within the returned slice — same ordering
	// YieldingSource historically used.
	Recent(ctx context.Context, req RecentEventsRequest) (RecentEventsResponse, error)

	// Truncate drops events from SourceName whose Cursor is less
	// than or equal to BeforeCursor. Caller MAY pass BeforeCursor=""
	// to mean "drop everything for this source." Returns the number
	// of rows removed; implementations are free to approximate when
	// the underlying backend doesn't surface an exact count.
	//
	// Backends implement TTL eviction by periodically calling
	// Truncate with a BeforeCursor derived from "oldest event whose
	// expires_at < NOW()" — the store interface is intentionally
	// cursor-driven (not time-driven).
	Truncate(ctx context.Context, req TruncateEventsRequest) (TruncateEventsResponse, error)
}

// AppendEventRequest carries the event to record.
type AppendEventRequest struct {
	SourceName string
	Event      Event
}

// AppendEventResponse carries the cursor the store assigned to the event,
// when the store mints cursors on write (see CursorProvidingStore, issue
// 833). It is empty for stores that store the caller's cursor verbatim —
// the historical behavior — so existing implementations that return
// AppendEventResponse{} are unaffected.
type AppendEventResponse struct {
	// Cursor is the store-assigned cursor for the just-appended event.
	// Populated only when the store minted it (the caller passed a nil
	// Event.Cursor and the store provides cursors for the source);
	// empty when the caller supplied the cursor.
	Cursor string
}

// PollEventsRequest carries the (source, cursor, limit) tuple.
// Cursor=="" means "start from now". Limit<=0 is treated as 1 to
// preserve the existing YieldingSource contract that Poll always
// returns at least an empty page rather than an error.
type PollEventsRequest struct {
	SourceName string
	Cursor     string
	Limit      int
}

// PollEventsResponse carries the page of events + the next cursor
// the client should send on its next Poll. Truncated=true marks the
// requested cursor as too old (slice already evicted).
type PollEventsResponse struct {
	Events     []Event
	NextCursor string
	Truncated  bool
}

// LatestCursorRequest identifies a source. No paging.
type LatestCursorRequest struct {
	SourceName string
}

// LatestCursorResponse carries the source's most recent cursor.
// Cursor=="" when the source has never been Append'd to.
type LatestCursorResponse struct {
	Cursor string
}

// RecentEventsRequest asks for the most recent N events. Backends
// MAY return fewer when the buffer is smaller than N.
type RecentEventsRequest struct {
	SourceName string
	N          int
}

// RecentEventsResponse carries the most recent N events, ordered
// oldest-first within the returned slice.
type RecentEventsResponse struct {
	Events []Event
}

// TruncateEventsRequest carries the (source, beforeCursor) pair.
// BeforeCursor=="" drops the whole source's buffer.
type TruncateEventsRequest struct {
	SourceName   string
	BeforeCursor string
}

// TruncateEventsResponse reports how many events were dropped.
type TruncateEventsResponse struct {
	Removed int
}

// InMemoryEventBufferStore is the default implementation: a ring per
// source of at most maxSize events, dropping the oldest past the cap. A
// Poll for a cursor at or below the newest dropped one reports
// Truncated. NewYieldingSource uses one when no WithEventBufferStore is
// given.
//
// It's a LogEventBufferStore over eventkit.MemoryLog (issue 1817).
// Thread-safe.
type InMemoryEventBufferStore struct {
	*LogEventBufferStore
}

// NewInMemoryEventBufferStore returns an in-memory store with the given
// per-source max size. maxSize <= 0 never evicts. The caller's
// CursorProvider mints cursors, and the store keeps them as given.
func NewInMemoryEventBufferStore(maxSize int) *InMemoryEventBufferStore {
	return newInMemoryStore(maxSize, false)
}

// NewCursorMintingInMemoryStore returns an in-memory store that mints
// cursors on write from one counter shared by all sources
// (CursorProvidingStore, issue 833). N YieldingSources for one source
// that share the store get unique, increasing cursors. That's the
// multi-writer topology a shared Postgres store gives in production, in
// one process.
func NewCursorMintingInMemoryStore(maxSize int) *InMemoryEventBufferStore {
	return newInMemoryStore(maxSize, true)
}

func newInMemoryStore(maxSize int, mint bool) *InMemoryEventBufferStore {
	log := eventkit.NewMemoryLog[Event](eventkit.MemoryOptions{MaxPerStream: max(maxSize, 0)})
	return &InMemoryEventBufferStore{NewLogEventBufferStore(log, mint)}
}

// Compile-time checks.
var (
	_ EventBufferStore     = (*InMemoryEventBufferStore)(nil)
	_ CursorProvidingStore = (*InMemoryEventBufferStore)(nil)
)
