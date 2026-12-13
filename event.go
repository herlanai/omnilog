package omnilog

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// Event belongs to one goroutine until Msg, Msgf, Send or Discard.
// Never reuse a finished Event. Filtered events are nil.
type Event struct {
	buf        []byte
	log        *Logger
	trace      string
	traceBound bool
	nested     bool
}

var events = sync.Pool{New: func() any { return &Event{buf: make([]byte, 0, 512)} }}

func (e *Event) Enabled() bool { return e != nil }

// Ctx extracts a trace ID immediately. Explicit fields take precedence.
func (e *Event) Ctx(ctx context.Context) *Event {
	if e != nil && !e.traceBound {
		e.trace = e.log.traceID(ctx)
	}
	return e
}

// field reserves trace_id once, even if supplied via a generic API.
func (e *Event) field(k string) bool {
	if k == traceKey && !e.nested {
		if e.traceBound {
			return false
		}
		e.traceBound = true
	}
	e.buf = key(e.buf, k)
	return true
}

func (e *Event) Str(k, v string) *Event {
	if e != nil && e.field(k) {
		e.buf = quoted(e.buf, v)
	}
	return e
}

func (e *Event) Int(k string, v int) *Event { return e.Int64(k, int64(v)) }

func (e *Event) Int64(k string, v int64) *Event {
	if e != nil && e.field(k) {
		e.buf = strconv.AppendInt(e.buf, v, 10)
	}
	return e
}

func (e *Event) Uint64(k string, v uint64) *Event {
	if e != nil && e.field(k) {
		e.buf = strconv.AppendUint(e.buf, v, 10)
	}
	return e
}

func (e *Event) Float64(k string, v float64) *Event {
	if e != nil && e.field(k) {
		e.buf = float(e.buf, v)
	}
	return e
}

func (e *Event) Bool(k string, v bool) *Event {
	if e != nil && e.field(k) {
		e.buf = strconv.AppendBool(e.buf, v)
	}
	return e
}

// Dur writes integer nanoseconds.
func (e *Event) Dur(k string, v time.Duration) *Event { return e.Int64(k, int64(v)) }

func (e *Event) Time(k string, v time.Time) *Event {
	if e != nil && e.field(k) {
		e.buf = v.UTC().AppendFormat(append(e.buf, '"'), time.RFC3339Nano)
		e.buf = append(e.buf, '"')
	}
	return e
}

// Err omits nil errors.
func (e *Event) Err(err error) *Event {
	if e != nil && err != nil {
		e.Str("error", err.Error())
	}
	return e
}

// Any writes arbitrary JSON values. Errors become strings and unsupported
// values become an explanatory string, keeping the rest of the record valid.
func (e *Event) Any(k string, v any) *Event {
	if e != nil && e.field(k) {
		if err, ok := v.(error); ok {
			e.buf = quoted(e.buf, err.Error())
			return e
		}
		b, err := json.Marshal(v)
		if err != nil {
			e.buf = quoted(e.buf, "!ERROR: "+err.Error())
		} else {
			e.buf = append(e.buf, b...)
		}
	}
	return e
}

// Discard releases the event without writing.
func (e *Event) Discard() {
	if e != nil && cap(e.buf) <= 64<<10 {
		e.nested = false
		e.log = nil
		e.trace = ""
		events.Put(e)
	}
}

// Send writes the record without a message.
func (e *Event) Send() error { return e.Msg("") }

// Msgf formats only enabled messages.
func (e *Event) Msgf(format string, args ...any) error {
	if e == nil {
		return nil
	}
	return e.Msg(fmt.Sprintf(format, args...))
}

func finish(b []byte, msg string) []byte {
	if msg != "" {
		b = quoted(append(b, `,"message":`...), msg)
	}
	return append(b, '}', '\n')
}

// Msg submits a complete JSON line. An empty message is omitted.
func (e *Event) Msg(msg string) error {
	if e == nil {
		return nil
	}
	if !e.traceBound && e.trace != "" {
		e.buf = quoted(append(e.buf, `,"trace_id":`...), e.trace)
	}
	e.buf = finish(e.buf, msg)
	err := e.log.write(e.buf)
	e.Discard()
	return err
}
