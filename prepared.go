package omnilog

import (
	"log/slog"
	"sync/atomic"
	"time"
)

// Prepared is a reusable fixed record. It is safe for concurrent use.
// Construct once with Prepare and call Write for each occurrence.
type Prepared struct {
	log   *Logger
	level Level
	tail  []byte
	line  atomic.Pointer[stamp]
}

// Prepare snapshots fields and message but keeps level checks, sampling,
// timestamps and output live. Useful for repeated status and lifecycle logs.
func (l *Logger) Prepare(level Level, msg string, attrs ...slog.Attr) *Prepared {
	p := &Prepared{log: l.With(attrs...), level: level}
	if uint32(level) >= uint32(Off) {
		return p
	}
	if l.layout == "" {
		p.tail = append([]byte(headers[level]), p.log.fields...)
	}
	p.tail = finish(p.tail, msg)
	return p
}

// Write submits one record. With the default layout the immutable JSON
// line is shared across calls in the same UTC second.
func (p *Prepared) Write() error {
	l := p.log
	if !l.accept(p.level) {
		return nil
	}
	if l.layout == "" {
		return l.write(p.tail)
	}
	t := time.Now()
	if l.layout == time.RFC3339 {
		s := p.line.Load()
		if s == nil || s.second != t.Unix() {
			e := Event{log: l, buf: append([]byte(headers[p.level]), l.fields...)}
			e.timestamp(t)
			s = &stamp{t.Unix(), append(e.buf, p.tail...)}
			p.line.Store(s)
		}
		return l.write(s.field)
	}
	e := l.start(p.level)
	e.timestamp(t)
	e.buf = append(e.buf, p.tail...)
	err := l.write(e.buf)
	e.Discard()
	return err
}
