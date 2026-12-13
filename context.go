package omnilog

import (
	"context"
	"strconv"
	"time"
)

const traceKey = "trace_id"

type traceIDKey struct{}
type loggerKey struct{}

// WithTraceID associates a correlation ID with ctx and its descendants.
func WithTraceID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, traceIDKey{}, id)
}

// TraceID recognizes native IDs and framework contexts such as omniflux.Context.
func TraceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, ok := ctx.Value(traceIDKey{}).(string); ok {
		return id
	}
	if t, ok := ctx.(interface{ TraceID() string }); ok {
		return t.TraceID()
	}
	return ""
}

func (l *Logger) traceID(ctx context.Context) string {
	id := TraceID(ctx)
	if id == "" && ctx != nil && l.source != nil {
		return l.source(ctx)
	}
	return id
}

// Bind pre-encodes the current trace once for repeated logs. The child
// retains no reference to ctx and keeps the same ID for its lifetime.
func (l *Logger) Bind(ctx context.Context) *Logger {
	if l.traceBound {
		return l
	}
	id := l.traceID(ctx)
	if id == "" {
		return l
	}
	child := *l
	child.fields = quoted(append(l.fields[:len(l.fields):len(l.fields)], `,"trace_id":`...), id)
	child.traceBound = true
	return &child
}

// WithLogger stores a logger in ctx without changing its fields.
func WithLogger(ctx context.Context, l *Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, l)
}

// FromContext returns the stored logger or nil (silent). Use Ctx on the
// event for the current trace, or store an already bound logger.
func FromContext(ctx context.Context) *Logger {
	if ctx == nil {
		return nil
	}
	l, _ := ctx.Value(loggerKey{}).(*Logger)
	return l
}

// Access matches the fields of omniflux.Access. Route should be the matched
// template, never the raw request target or query string.
type Access struct {
	Method, Route string
	TraceID       string
	Status        int
	Bytes         int64
	Duration      time.Duration
	Aborted       bool
}

// Access writes one request summary, including aborted responses.
func (l *Logger) Access(a Access) error {
	level := InfoLevel
	if a.Aborted || a.Status >= 500 {
		level = ErrorLevel
	} else if a.Status >= 400 {
		level = WarnLevel
	}
	e := l.At(level)
	if e == nil {
		return nil
	}
	b := e.buf
	if a.TraceID != "" && !e.traceBound {
		b = quoted(append(b, `,"trace_id":`...), a.TraceID)
	}
	b = quoted(append(b, `,"method":`...), a.Method)
	b = quoted(append(b, `,"route":`...), a.Route)
	b = strconv.AppendInt(append(b, `,"status":`...), int64(a.Status), 10)
	b = strconv.AppendInt(append(b, `,"bytes":`...), a.Bytes, 10)
	b = strconv.AppendInt(append(b, `,"duration_ns":`...), int64(a.Duration), 10)
	e.buf = strconv.AppendBool(append(b, `,"aborted":`...), a.Aborted)
	return e.Msg("request")
}
