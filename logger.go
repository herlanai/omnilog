// Package omnilog writes structured, newline-delimited JSON logs.
package omnilog

import (
	"bufio"
	"context"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Level is a minimum logging severity. Off disables all output.
type Level int32

const (
	TraceLevel Level = iota
	DebugLevel
	InfoLevel
	WarnLevel
	ErrorLevel
	Off
)

var headers = [...]string{
	`{"level":"trace"`, `{"level":"debug"`, `{"level":"info"`,
	`{"level":"warn"`, `{"level":"error"`,
}

// Logger and its children share a sink, level and sampling counters.
// Use New to construct one. The zero value is silent.
type Logger struct {
	*core
	fields     []byte
	traceBound bool
}

type core struct {
	min      atomic.Int32
	out      io.Writer
	mu       sync.Mutex
	lock     bool
	layout   string
	source   func(context.Context) string
	onError  func(error)
	every    uint64
	counters [WarnLevel]atomic.Uint64
}

// Option configures New.
type Option func(*core)

// MinLevel sets the initial threshold (default InfoLevel).
func MinLevel(level Level) Option { return func(c *core) { c.min.Store(int32(level)) } }

// TimeFormat sets a Go time layout. An empty layout disables timestamps.
func TimeFormat(layout string) Option { return func(c *core) { c.layout = layout } }

// TraceSource supplies a fallback for frameworks with private context keys.
// The function must be safe for concurrent use.
func TraceSource(f func(context.Context) string) Option { return func(c *core) { c.source = f } }

// OnError receives write and flush failures outside the writer lock.
// The callback may run concurrently and should not log to the same sink.
func OnError(f func(error)) Option { return func(c *core) { c.onError = f } }

// SampleEvery keeps the first and then every nth record per level below
// Warn. Values 0 and 1 keep everything. Children share these counters.
func SampleEvery(n uint64) Option { return func(c *core) { c.every = n } }

// BufferSize batches writes synchronously. Call Flush periodically and at
// shutdown. A slow writer applies backpressure, without dropping records.
func BufferSize(n int) Option {
	return func(c *core) {
		if n <= 0 {
			panic("omnilog: non-positive buffer size")
		}
		c.out = bufio.NewWriterSize(c.out, n)
	}
}

// New creates a concurrent logger. A nil writer selects stderr.
// Timestamps default to UTC RFC3339, with second precision.
func New(out io.Writer, opts ...Option) *Logger {
	if out == nil {
		out = os.Stderr
	}
	c := &core{out: out, layout: time.RFC3339}
	c.min.Store(int32(InfoLevel))
	for _, opt := range opts {
		opt(c)
	}
	_, file := c.out.(*os.File)
	c.lock = !file && c.out != io.Discard
	return &Logger{core: c}
}

// SetLevel changes the threshold for all loggers derived from this logger.
func (l *Logger) SetLevel(level Level) { l.min.Store(int32(level)) }

// Enabled checks severity only. It does not consume a sample.
func (l *Logger) Enabled(level Level) bool {
	return l != nil && l.core != nil && uint32(level) < uint32(Off) && int32(level) >= l.min.Load()
}

func (l *Logger) accept(level Level) bool {
	return l.Enabled(level) && (l.every < 2 || level >= WarnLevel || (l.counters[level].Add(1)-1)%l.every == 0)
}

func (l *Logger) Trace() *Event { return l.At(TraceLevel) }
func (l *Logger) Debug() *Event { return l.At(DebugLevel) }
func (l *Logger) Info() *Event  { return l.At(InfoLevel) }
func (l *Logger) Warn() *Event  { return l.At(WarnLevel) }
func (l *Logger) Error() *Event { return l.At(ErrorLevel) }

// At starts a record. All Event methods accept nil for filtered records.
func (l *Logger) At(level Level) *Event {
	if !l.accept(level) {
		return nil
	}
	e := l.start(level)
	if l.layout != "" {
		e.timestamp(time.Now())
	}
	return e
}

func (l *Logger) start(level Level) *Event {
	e := events.Get().(*Event)
	e.log = l
	e.traceBound = l.traceBound
	e.buf = append(e.buf[:0], headers[level]...)
	e.buf = append(e.buf, l.fields...)
	return e
}

func (c *core) write(p []byte) error {
	if c.lock {
		c.mu.Lock()
	}
	n, err := c.out.Write(p)
	if c.lock {
		c.mu.Unlock()
	}
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil && c.onError != nil {
		c.onError(err)
	}
	return err
}

// Flush drains buffered data. It does not close or fsync the destination.
func (l *Logger) Flush() error {
	f, ok := l.out.(interface{ Flush() error })
	if !ok {
		return nil
	}
	l.mu.Lock()
	err := f.Flush()
	l.mu.Unlock()
	if err != nil && l.onError != nil {
		l.onError(err)
	}
	return err
}
