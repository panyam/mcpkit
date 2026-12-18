package core

import "context"

// LogLevel represents MCP log severity levels (syslog-based, ascending severity).
// Used with logging/setLevel to control the minimum level of log notifications
// sent to the client, and with EmitLog to specify the severity of a message.
//
// Deprecated: per SEP-2577. Retained in 0.4; removal deferred to a future release (~2027 at the earliest, issue 850). See docs/SEP_2577_DEPRECATIONS.md.
type LogLevel int

// MCP log severity levels.
//
// Deprecated: per SEP-2577. Retained in 0.4; removal deferred to a future release (~2027 at the earliest, issue 850). See docs/SEP_2577_DEPRECATIONS.md.
const (
	LogDebug     LogLevel = iota // debug: detailed debugging information
	LogInfo                      // info: general informational messages
	LogNotice                    // notice: normal but significant events
	LogWarning                   // warning: warning conditions
	LogError                     // error: error conditions
	LogCritical                  // critical: critical conditions
	LogAlert                     // alert: action must be taken immediately
	LogEmergency                 // emergency: system is unusable
)

var logLevelNames = map[string]LogLevel{
	"debug":     LogDebug,
	"info":      LogInfo,
	"notice":    LogNotice,
	"warning":   LogWarning,
	"error":     LogError,
	"critical":  LogCritical,
	"alert":     LogAlert,
	"emergency": LogEmergency,
}

var logLevelStrings = [...]string{
	"debug", "info", "notice", "warning", "error", "critical", "alert", "emergency",
}

// String returns the MCP wire name for the log level.
func (l LogLevel) String() string {
	if l >= LogDebug && int(l) < len(logLevelStrings) {
		return logLevelStrings[l]
	}
	return "debug"
}

// ParseLogLevel converts a string to a LogLevel.
// Returns the level and true on success, or (LogDebug, false) for unknown strings.
//
// Deprecated: per SEP-2577. Retained in 0.4; removal deferred to a future release (~2027 at the earliest, issue 850). See docs/SEP_2577_DEPRECATIONS.md.
func ParseLogLevel(s string) (LogLevel, bool) {
	l, ok := logLevelNames[s]
	return l, ok
}

// LogMessage is the params payload for a notifications/message notification.
//
// Deprecated: per SEP-2577. Retained in 0.4; removal deferred to a future release (~2027 at the earliest, issue 850). See docs/SEP_2577_DEPRECATIONS.md.
type LogMessage struct {
	Level  string `json:"level"`
	Logger string `json:"logger,omitempty"`
	Data   any    `json:"data"`
}

// EmitLog sends a notifications/message to the client if the log level allows
// it. The level comes from logging/setLevel on the session wire, and from the
// request's _meta logLevel on the stateless wire. Safe to call with no session
// or request context (no-op).
//
// level is the severity of the message. logger is an optional logger name
// (typically the tool or subsystem name). data is the log payload (string, map, etc.).
//
// Usage in a tool handler:
//
//	func myHandler(ctx core.ToolContext, req core.ToolRequest) (core.ToolResponse, error) {
//	    core.EmitLog(ctx, core.LogInfo, "my-tool", "processing started")
//	    // ... do work ...
//	    return core.TextResult("done"), nil
//	}
//
// Deprecated: per SEP-2577. Retained in 0.4; removal deferred to a future release (~2027 at the earliest, issue 850). See docs/SEP_2577_DEPRECATIONS.md.
func EmitLog(ctx context.Context, level LogLevel, logger string, data any) {
	emitLog(ctx, sessionFromContext(ctx), level, logger, data)
}

// emitLog backs both EmitLog forms. On the session wire, logging/setLevel
// sets the level, and the session's notify func sends the message. On the
// stateless wire, the request's own _meta logLevel sets it, and the message
// goes down that request's response stream (#1799). With no level, nothing
// is sent, on either wire.
func emitLog(ctx context.Context, sc *sessionCtx, level LogLevel, logger string, data any) {
	msg := LogMessage{Level: level.String(), Logger: logger, Data: data}
	if sc != nil && sc.notify != nil {
		if sc.logLevel == nil {
			return
		}
		if minLevel := sc.logLevel.Load(); minLevel != nil && level >= *minLevel {
			sc.notify("notifications/message", msg)
		}
		return
	}
	if ctx == nil {
		return
	}
	notify := statelessNotifyFuncFromContext(ctx)
	meta := RequestMetaFromContext(ctx)
	if notify == nil || meta == nil || meta.LogLevel == "" {
		return
	}
	if minLevel, ok := ParseLogLevel(meta.LogLevel); ok && level >= minLevel {
		notify("notifications/message", msg)
	}
}
