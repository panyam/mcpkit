package events

import (
	"context"
	"fmt"
	"math"
	"strconv"

	"github.com/panyam/eventkit"
)

// LogEventBufferStore is an EventBufferStore over any eventkit.Log of
// Events (issue 1817). A source name is the Log's stream name. The
// in-memory store here and the gorm store in stores/gorm both wrap one,
// and an adopter can wrap another backend, such as eventkit's Redis Log.
//
// mcpkit cursors are base-10 integers, and eventkit cursors compare as
// bytes. The store keeps cursor n in the Log as eventkit.EncodeUint64(n),
// so byte order matches numeric order, and turns it back into n on the
// way out. A Poll, Append or Truncate with a cursor that isn't a base-10
// integer returns an error wrapping eventkit.ErrBadCursor.
type LogEventBufferStore struct {
	log  eventkit.Log[Event]
	mint bool
}

// NewLogEventBufferStore wraps log. With mint set, the store implements
// CursorProvidingStore for every source: an Append with a nil
// Event.Cursor makes the Log mint one, counting 1, 2, 3 per source. With
// mint unset, the store keeps the caller's cursors and drops an event
// without one, since no Poll could return it.
func NewLogEventBufferStore(log eventkit.Log[Event], mint bool) *LogEventBufferStore {
	return &LogEventBufferStore{log: log, mint: mint}
}

// ProvidesCursor reports whether the store mints cursors on write, for
// every source.
func (s *LogEventBufferStore) ProvidesCursor(string) bool { return s.mint }

// Append implements EventBufferStore. A minted cursor comes back in the
// response.
func (s *LogEventBufferStore) Append(ctx context.Context, req AppendEventRequest) (AppendEventResponse, error) {
	ev := req.Event
	if ev.Cursor == nil {
		if !s.mint {
			return AppendEventResponse{}, nil
		}
		resp, err := s.log.Append(ctx, eventkit.AppendRequest[Event]{Stream: req.SourceName, Value: ev})
		if err != nil {
			return AppendEventResponse{}, err
		}
		return AppendEventResponse{Cursor: fromLogCursor(resp.Cursor)}, nil
	}
	c, err := toLogCursor(*ev.Cursor)
	if err != nil {
		return AppendEventResponse{}, err
	}
	_, err = s.log.Append(ctx, eventkit.AppendRequest[Event]{Stream: req.SourceName, Cursor: c, Value: ev})
	return AppendEventResponse{}, err
}

// Poll implements EventBufferStore. The Log reads at or after a cursor,
// so Poll drops the entries at req.Cursor itself. NextCursor is the last
// returned event's cursor, or the source's Latest when nothing matched,
// or req.Cursor when the source is empty. Truncated means an event after
// req.Cursor is gone, so a reader that saw every removed event isn't told
// to resync.
func (s *LogEventBufferStore) Poll(ctx context.Context, req PollEventsRequest) (PollEventsResponse, error) {
	from, err := toLogCursor(req.Cursor)
	if err != nil {
		return PollEventsResponse{}, err
	}
	resp, err := s.log.Read(ctx, eventkit.ReadRequest{Stream: req.SourceName, From: from, Limit: req.Limit})
	if err != nil {
		return PollEventsResponse{}, err
	}
	entries := resp.Entries
	if from != "" {
		kept := entries[:0]
		for _, e := range entries {
			if e.Cursor != from {
				kept = append(kept, e)
			}
		}
		entries = kept
	}
	truncated := resp.Truncated
	if truncated {
		if truncated, err = s.truncatedAfter(ctx, req.SourceName, from); err != nil {
			return PollEventsResponse{}, err
		}
	}
	out := PollEventsResponse{Events: eventsOf(entries), NextCursor: req.Cursor, Truncated: truncated}
	if n := len(out.Events); n > 0 {
		out.NextCursor = *out.Events[n-1].Cursor
		return out, nil
	}
	latest, err := s.log.Latest(ctx, eventkit.LatestRequest{Stream: req.SourceName})
	if err != nil {
		return PollEventsResponse{}, err
	}
	if latest.Cursor != "" {
		out.NextCursor = fromLogCursor(latest.Cursor)
	}
	return out, nil
}

// truncatedAfter reports whether the Log removed anything past from. The
// Log's own Truncated also counts the entry at from, and the reader has
// already seen that one.
func (s *LogEventBufferStore) truncatedAfter(ctx context.Context, source, from string) (bool, error) {
	n, err := eventkit.DecodeUint64(from)
	if err != nil {
		return false, err
	}
	if n == math.MaxUint64 {
		return false, nil
	}
	resp, err := s.log.Read(ctx, eventkit.ReadRequest{Stream: source, From: eventkit.EncodeUint64(n + 1), Limit: 1})
	return resp.Truncated, err
}

// Latest implements EventBufferStore.
func (s *LogEventBufferStore) Latest(ctx context.Context, req LatestCursorRequest) (LatestCursorResponse, error) {
	resp, err := s.log.Latest(ctx, eventkit.LatestRequest{Stream: req.SourceName})
	return LatestCursorResponse{Cursor: fromLogCursor(resp.Cursor)}, err
}

// Recent implements EventBufferStore.
func (s *LogEventBufferStore) Recent(ctx context.Context, req RecentEventsRequest) (RecentEventsResponse, error) {
	resp, err := s.log.Tail(ctx, eventkit.TailRequest{Stream: req.SourceName, N: req.N})
	return RecentEventsResponse{Events: eventsOf(resp.Entries)}, err
}

// Truncate implements EventBufferStore.
func (s *LogEventBufferStore) Truncate(ctx context.Context, req TruncateEventsRequest) (TruncateEventsResponse, error) {
	through, err := toLogCursor(req.BeforeCursor)
	if err != nil {
		return TruncateEventsResponse{}, err
	}
	resp, err := s.log.Truncate(ctx, eventkit.TruncateRequest{Stream: req.SourceName, Through: through})
	return TruncateEventsResponse{Removed: resp.Removed}, err
}

// toLogCursor turns an mcpkit cursor into the Log's form. "" stays "".
func toLogCursor(c string) (string, error) {
	if c == "" {
		return "", nil
	}
	n, err := strconv.ParseUint(c, 10, 64)
	if err != nil {
		return "", fmt.Errorf("%w: %q is not a base-10 integer", eventkit.ErrBadCursor, c)
	}
	return eventkit.EncodeUint64(n), nil
}

// fromLogCursor reverses toLogCursor. Every cursor in the Log went
// through toLogCursor or was minted with EncodeUint64, so a cursor that
// doesn't decode passes through unchanged.
func fromLogCursor(c string) string {
	n, err := eventkit.DecodeUint64(c)
	if err != nil {
		return c
	}
	return strconv.FormatUint(n, 10)
}

// eventsOf stamps each entry's cursor onto its event, in mcpkit's form. A
// minted cursor exists only on the entry, because the event went in
// without one.
func eventsOf(entries []eventkit.Entry[Event]) []Event {
	if len(entries) == 0 {
		return nil
	}
	out := make([]Event, len(entries))
	for i, e := range entries {
		ev := e.Value
		c := fromLogCursor(e.Cursor)
		ev.Cursor = &c
		out[i] = ev
	}
	return out
}

var (
	_ EventBufferStore     = (*LogEventBufferStore)(nil)
	_ CursorProvidingStore = (*LogEventBufferStore)(nil)
)
