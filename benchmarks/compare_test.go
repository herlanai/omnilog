package benchmarks

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	omni "github.com/herlanai/omnilog"
	"github.com/rs/zerolog"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func zapLogger(w io.Writer, timestamp bool) *zap.Logger {
	cfg := zapcore.EncoderConfig{LevelKey: "level", MessageKey: "message", EncodeLevel: zapcore.LowercaseLevelEncoder}
	if timestamp {
		cfg.TimeKey = "time"
		cfg.EncodeTime = zapcore.TimeEncoderOfLayout(time.RFC3339)
	}
	return zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(cfg), zapcore.AddSync(w), zap.InfoLevel))
}

var request = omni.Access{TraceID: "42424242424242424242424242424242", Method: "GET", Route: "GET /users/{id}", Status: 200, Bytes: 2048, Duration: 234 * time.Microsecond}

type bench struct {
	name string
	run  func(int)
}

func cases(w io.Writer, kind string) []bench {
	timestamp := kind == "Access"
	var opts []omni.Option
	z := zerolog.New(w).Level(zerolog.InfoLevel)
	if timestamp {
		z = z.With().Timestamp().Logger()
	} else {
		opts = append(opts, omni.TimeFormat(""))
	}
	l := omni.New(w, opts...)
	a := zapLogger(w, timestamp)
	switch kind {
	case "Disabled":
		return []bench{
			{"Omni", func(i int) { l.Debug().Int("id", i).Msg("update") }},
			{"Zero", func(i int) { z.Debug().Int("id", i).Msg("update") }},
			{"Zap", func(i int) {
				if ce := a.Check(zap.DebugLevel, "update"); ce != nil {
					ce.Write(zap.Int("id", i))
				}
			}},
		}
	case "Message":
		return []bench{
			{"Omni", func(int) { l.Info().Msg("ready") }},
			{"Zero", func(int) { z.Info().Msg("ready") }},
			{"Zap", func(int) { a.Info("ready") }},
		}
	case "Fields":
		return []bench{
			{"Omni", func(i int) { l.Info().Int("id", i).Str("service", "orders").Bool("ok", true).Msg("update") }},
			{"Zero", func(i int) { z.Info().Int("id", i).Str("service", "orders").Bool("ok", true).Msg("update") }},
			{"Zap", func(i int) { a.Info("update", zap.Int("id", i), zap.String("service", "orders"), zap.Bool("ok", true)) }},
		}
	case "Access":
		r := request
		return []bench{
			{"Omni", func(i int) { v := r; v.Bytes = int64(i); l.Access(v) }},
			{"OmniChain", func(i int) {
				l.Info().Str("trace_id", r.TraceID).Str("method", r.Method).Str("route", r.Route).Int("status", r.Status).Int64("bytes", int64(i)).Int64("duration_ns", int64(r.Duration)).Bool("aborted", r.Aborted).Msg("request")
			}},
			{"Zero", func(i int) {
				z.Info().Str("trace_id", r.TraceID).Str("method", r.Method).Str("route", r.Route).Int("status", r.Status).Int64("bytes", int64(i)).Int64("duration_ns", int64(r.Duration)).Bool("aborted", r.Aborted).Msg("request")
			}},
			{"Zap", func(i int) {
				a.Info("request", zap.String("trace_id", r.TraceID), zap.String("method", r.Method), zap.String("route", r.Route), zap.Int("status", r.Status), zap.Int64("bytes", int64(i)), zap.Int64("duration_ns", int64(r.Duration)), zap.Bool("aborted", r.Aborted))
			}},
		}
	}
	panic(kind)
}

// Ensure the same fields actually reach the destination for every encoder.
func TestEquivalent(t *testing.T) {
	for _, name := range []string{"Disabled", "Message", "Fields", "Access"} {
		var out bytes.Buffer
		var want map[string]any
		for _, tc := range cases(&out, name) {
			out.Reset()
			tc.run(42)
			if name == "Disabled" {
				if out.Len() != 0 {
					t.Fatal(tc.name, out.String())
				}
				continue
			}
			var m map[string]any
			if json.Unmarshal(out.Bytes(), &m) != nil || bytes.Count(out.Bytes(), []byte{'\n'}) != 1 {
				t.Fatal(tc.name, out.String())
			}
			if name == "Access" {
				if _, err := time.Parse(time.RFC3339, m["time"].(string)); err != nil {
					t.Fatal(err)
				}
				delete(m, "time")
			}
			if want == nil {
				want = m
			}
			if !reflect.DeepEqual(want, m) {
				t.Fatal(tc.name, want, m)
			}
		}
	}
}

func BenchmarkLog(b *testing.B) {
	for _, name := range []string{"Disabled", "Message", "Fields", "Access"} {
		for _, tc := range cases(io.Discard, name) {
			b.Run(name+"/"+tc.name, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					tc.run(i)
				}
			})
		}
	}
}

func BenchmarkParallelAccess(b *testing.B) {
	for _, tc := range cases(io.Discard, "Access") {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				i := 0
				for pb.Next() {
					tc.run(i)
					i++
				}
			})
		})
	}
}

func BenchmarkWrite(b *testing.B) {
	file, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatal(err)
	}
	defer file.Close()
	for _, tc := range cases(file, "Access") {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				tc.run(i)
			}
		})
	}
}

func fixed(w io.Writer, msg string) []bench {
	l := omni.New(w, omni.TimeFormat(""))
	p := l.Prepare(omni.InfoLevel, msg)
	z := zerolog.New(w)
	bound := z.With().Str("message", msg).Logger()
	return []bench{
		{"OmniPrepared", func(int) { p.Write() }},
		{"Omni", func(int) { l.Info().Msg(msg) }},
		{"Zero", func(int) { z.Info().Msg(msg) }},
		{"ZeroBound", func(int) { bound.Info().Send() }},
	}
}

func TestFixedSameBytes(t *testing.T) {
	var out bytes.Buffer
	msg := strings.Repeat("0123456789abcdef", 256)
	for _, tc := range fixed(&out, msg) {
		tc.run(0)
		if out.String() != `{"level":"info","message":"`+msg+"\"}\n" {
			t.Fatal(tc.name)
		}
		out.Reset()
	}
}

func BenchmarkFixed(b *testing.B) {
	for _, size := range []int{16, 4096} {
		msg := strings.Repeat("a", size)
		for _, tc := range fixed(io.Discard, msg) {
			b.Run(strconv.Itoa(size)+"/"+tc.name, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					tc.run(i)
				}
			})
		}
	}
}

// All three loggers use the same buffered writer in a single goroutine.
// Include the final flush so every byte is sent to the destination.
func BenchmarkBuffered(b *testing.B) {
	file, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatal(err)
	}
	defer file.Close()
	out := bufio.NewWriterSize(file, 64<<10)
	for _, tc := range cases(out, "Access") {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				tc.run(i)
			}
			if err := out.Flush(); err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkFixedCopy(b *testing.B) {
	out := bytes.NewBuffer(make([]byte, 0, 8192))
	for _, tc := range fixed(out, strings.Repeat("a", 4096)) {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				out.Reset()
				tc.run(i)
			}
		})
	}
}
