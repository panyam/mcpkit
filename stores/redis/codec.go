// codec.go — wire-format encoder/decoder for Redis pubsub payloads.
//
// Codec is parameterized over the payload type so each consumer fixes
// its own shape: the events SDK Bus uses Codec[events.Event]. Both
// names alias eventkit's (issue 1817), so a codec written for one works
// with eventkit's Redis Log and Bus too.
package redisstore

import "github.com/panyam/eventkit"

// Codec is the seam between a typed value of T and the bytes carried
// over Redis pubsub. Implementations MUST be symmetric:
// Decode(Encode(v)) reconstructs a T semantically equivalent to v.
//
// Encode errors abort the publish (the caller returns the error).
// Decode errors are logged and the message dropped — a corrupt wire
// body SHOULD NOT take the subscriber goroutine down.
type Codec[T any] = eventkit.Codec[T]

// JSONCodec is the default Codec, using encoding/json. It works for any
// T whose JSON shape only grows across versions.
type JSONCodec[T any] = eventkit.JSONCodec[T]
