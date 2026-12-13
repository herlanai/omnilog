package omnilog

import (
	"encoding/binary"
	"math"
	"strconv"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

var plain = func() (ok [256]bool) {
	for b := 0x20; b < utf8.RuneSelf; b++ {
		ok[b] = b != '"' && b != '\\'
	}
	return
}()

// Check eight ASCII bytes at once. Subtracting a byte threshold sets a
// high bit on underflow. XOR turns quotes and backslashes into zero bytes.
// A borrow can only cause an extra slow-path check, never a missed escape.
func quoted(dst []byte, s string) []byte {
	dst = append(dst, '"')
	i := 0
	const ones = 0x0101010101010101
	for ; i+8 <= len(s); i += 8 {
		x := binary.LittleEndian.Uint64([]byte(s[i : i+8]))
		flags := x | (x - 0x20*ones) | ((x ^ ('"' * ones)) - ones) | ((x ^ ('\\' * ones)) - ones)
		if flags&(0x80*ones) != 0 {
			return escape(dst, s, i)
		}
	}
	for ; i < len(s); i++ {
		if !plain[s[i]] {
			return escape(dst, s, i)
		}
	}
	return append(append(dst, s...), '"')
}

func escape(dst []byte, s string, i int) []byte {
	const hex = "0123456789abcdef"
	start := 0
	for i < len(s) {
		b := s[i]
		if b >= utf8.RuneSelf {
			_, n := utf8.DecodeRuneInString(s[i:])
			if n == 1 {
				dst = append(dst, s[start:i]...)
				dst = append(dst, "\ufffd"...)
				start = i + 1
			}
			i += n
			continue
		}
		if b < 0x20 || b == '"' || b == '\\' {
			dst = append(dst, s[start:i]...)
			if b < 0x20 {
				dst = append(dst, '\\', 'u', '0', '0', hex[b>>4], hex[b&15])
			} else {
				dst = append(dst, '\\', b)
			}
			start = i + 1
		}
		i++
	}
	return append(append(dst, s[start:]...), '"')
}

func key(dst []byte, s string) []byte {
	return append(quoted(append(dst, ','), s), ':')
}

// The default representation is constant throughout a UTC second. Check
// equality, not ordering, so clock corrections never reuse the wrong time.
type stamp struct {
	second int64
	field  []byte
}

var cached atomic.Pointer[stamp]

func (e *Event) timestamp(t time.Time) {
	if e.log.layout != time.RFC3339 {
		e.buf = quoted(append(e.buf, `,"time":`...), t.UTC().Format(e.log.layout))
		return
	}
	sec := t.Unix()
	s := cached.Load()
	if s == nil || s.second != sec {
		b := t.UTC().AppendFormat([]byte(`,"time":"`), time.RFC3339)
		s = &stamp{sec, append(b, '"')}
		cached.Store(s)
	}
	e.buf = append(e.buf, s.field...)
}

func float(dst []byte, v float64) []byte {
	switch {
	case math.IsNaN(v):
		return append(dst, `"NaN"`...)
	case math.IsInf(v, 1):
		return append(dst, `"+Inf"`...)
	case math.IsInf(v, -1):
		return append(dst, `"-Inf"`...)
	}
	return strconv.AppendFloat(dst, v, 'g', -1, 64)
}
