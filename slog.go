package omnilog

import (
	"context"
	"log/slog"
)

// With returns an independent child with pre-encoded attributes.
func (l *Logger) With(attrs ...slog.Attr) *Logger {
	child := *l
	e := Event{buf: l.fields[:len(l.fields):len(l.fields)], traceBound: l.traceBound}
	for _, a := range attrs {
		e.attr(a)
	}
	child.fields, child.traceBound = e.buf, e.traceBound
	return &child
}

// Log is the typed-field alternative to the fluent API.
func (l *Logger) Log(ctx context.Context, level Level, msg string, attrs ...slog.Attr) error {
	e := l.At(level)
	if e == nil {
		return nil
	}
	for _, a := range attrs {
		e.attr(a)
	}
	return e.Ctx(ctx).Msg(msg)
}

func (e *Event) attr(a slog.Attr) {
	v := a.Value.Resolve()
	k := a.Key
	switch v.Kind() {
	case slog.KindString:
		e.Str(k, v.String())
	case slog.KindBool:
		e.Bool(k, v.Bool())
	case slog.KindInt64:
		e.Int64(k, v.Int64())
	case slog.KindUint64:
		e.Uint64(k, v.Uint64())
	case slog.KindFloat64:
		e.Float64(k, v.Float64())
	case slog.KindTime:
		e.Time(k, v.Time())
	case slog.KindDuration:
		e.Dur(k, v.Duration())
	case slog.KindGroup:
		before, nested, bound := len(e.buf), e.nested, e.traceBound
		if k != "" {
			if !e.field(k) {
				return
			}
			e.nested = true
		}
		start := len(e.buf)
		for _, sub := range v.Group() {
			e.attr(sub)
		}
		if k != "" {
			e.nested = nested
			if len(e.buf) == start {
				e.buf = e.buf[:before]
				e.traceBound = bound
			} else {
				e.buf[start] = '{'
				e.buf = append(e.buf, '}')
			}
		}
	default:
		if k != "" || v.Any() != nil {
			e.Any(k, v.Any())
		}
	}
}

// Slog returns a standard library logger using this logger's settings.
// No process-wide default is changed.
func (l *Logger) Slog() *slog.Logger { return slog.New(handler{log: l}) }

// prefix contains completed attributes and the start of each nonempty
// group. Pending groups are omitted until they acquire an attribute.
type handler struct {
	log     *Logger
	prefix  []byte
	bound   bool
	opened  int
	pending []string
}

func severity(s slog.Level) Level {
	switch {
	case s >= slog.LevelError:
		return ErrorLevel
	case s >= slog.LevelWarn:
		return WarnLevel
	case s >= slog.LevelInfo:
		return InfoLevel
	case s >= slog.LevelDebug:
		return DebugLevel
	default:
		return TraceLevel
	}
}

func (h handler) Enabled(_ context.Context, s slog.Level) bool { return h.log.Enabled(severity(s)) }

func (h handler) WithGroup(name string) slog.Handler {
	if name != "" {
		n := len(h.pending)
		h.pending = append(h.pending[:n:n], name)
	}
	return h
}

// Each attribute starts with a comma. Replace the first one in a group
// with its opening brace, so empty groups can simply be rolled back.
func (h handler) open(e *Event) int {
	e.nested = h.opened > 0 || len(h.pending) > 0
	for i, k := range h.pending {
		pos := len(e.buf)
		e.buf = key(e.buf, k)
		if i > 0 {
			e.buf[pos] = '{'
		}
	}
	return len(e.buf)
}

// commit keeps only non-empty groups. A group named trace_id at the
// root follows the same first-explicit-value rule as a scalar attribute.
func (h handler) commit(e *Event, before, start int) int {
	if len(e.buf) == start {
		e.buf = e.buf[:before]
		return 0
	}
	if len(h.pending) == 0 {
		return 0
	}
	if h.opened == 0 && h.pending[0] == traceKey {
		if e.traceBound {
			e.buf = e.buf[:before]
			return 0
		}
		e.traceBound = true
	}
	e.buf[start] = '{'
	return len(h.pending)
}

func (h handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	n := len(h.prefix)
	e := Event{buf: h.prefix[:n:n], traceBound: h.bound || h.log.traceBound}
	start := h.open(&e)
	for _, a := range attrs {
		e.attr(a)
	}
	h.opened += h.commit(&e, n, start)
	if len(e.buf) == n {
		return h
	}
	h.prefix, h.bound = e.buf, e.traceBound
	h.pending = nil
	return h
}

func (h handler) Handle(ctx context.Context, r slog.Record) error {
	level := severity(r.Level)
	if !h.log.accept(level) {
		return nil
	}
	e := h.log.start(level)
	if h.log.layout != "" && !r.Time.IsZero() {
		e.timestamp(r.Time)
	}
	e.traceBound = e.traceBound || h.bound
	e.buf = append(e.buf, h.prefix...)
	before := len(e.buf)
	start := h.open(e)
	r.Attrs(func(a slog.Attr) bool { e.attr(a); return true })
	depth := h.opened + h.commit(e, before, start)
	for range depth {
		e.buf = append(e.buf, '}')
	}
	return e.Ctx(ctx).Msg(r.Message)
}
