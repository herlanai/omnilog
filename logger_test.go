package omnilog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/slogtest"
	"time"
	"unicode/utf8"

	log "github.com/herlanai/omnilog"
)

func ExampleNew() {
	l := log.New(os.Stdout, log.TimeFormat("")).With(slog.String("service", "orders"))
	ctx := log.WithTraceID(context.Background(), "abc")
	l.Info().Ctx(ctx).Int("id", 42).Msg("created")
	// Output:
	// {"level":"info","service":"orders","id":42,"trace_id":"abc","message":"created"}
}

func records(t *testing.T, b *bytes.Buffer) []map[string]any {
	t.Helper()
	var rows []map[string]any
	for b.Len() > 0 {
		line, err := b.ReadBytes('\n')
		var m map[string]any
		if err != nil || !utf8.Valid(line) || json.Unmarshal(line, &m) != nil {
			t.Fatalf("bad log line %q", line)
		}
		rows = append(rows, m)
	}
	return rows
}

func TestFields(t *testing.T) {
	var b bytes.Buffer
	l := log.New(&b, log.MinLevel(log.TraceLevel))
	now := time.Now()
	l.Trace().Str("key\n", "收到\xff").Int64("i", math.MinInt64).Uint64("u", math.MaxUint64).
		Float64("nan", math.NaN()).Float64("pos", math.Inf(1)).Float64("neg", math.Inf(-1)).
		Float64("n", 1.5).Dur("dt", time.Hour).Time("start", now).Bool("ok", true).Err(errors.New("oops")).
		Any("bad", make(chan int)).Any("items", []int{1, 2}).Msgf("line %d", 1)
	l.Error().Err(nil).Send()
	l.Warn().Discard()
	rows := records(t, &b)
	if len(rows) != 2 || len(rows[1]) != 2 {
		t.Fatal(rows)
	}
	m := rows[0]
	for k, v := range map[string]any{"level": "trace", "key\n": "收到�", "i": float64(math.MinInt64), "u": float64(math.MaxUint64), "nan": "NaN", "pos": "+Inf", "neg": "-Inf", "n": 1.5, "ok": true, "dt": float64(time.Hour), "start": now.UTC().Format(time.RFC3339Nano), "message": "line 1", "error": "oops"} {
		if m[k] != v {
			t.Errorf("%q got %v want %v", k, m[k], v)
		}
	}
	if !strings.HasPrefix(m["bad"].(string), "!ERROR") || len(m["items"].([]any)) != 2 {
		t.Fatal(m)
	}
	if _, err := time.Parse(time.RFC3339, m["time"].(string)); err != nil {
		t.Error(err)
	}
}

func TestTrace(t *testing.T) {
	var b bytes.Buffer
	l := log.New(&b, log.TraceSource(func(context.Context) string { return "framework" }))
	base := context.Background()
	ctx, cancel := context.WithCancel(log.WithTraceID(base, "native"))
	defer cancel()
	child := l.Bind(ctx)
	log.FromContext(log.WithLogger(ctx, child)).Info().Ctx(base).Str("trace_id", "ignored").Send()
	log.FromContext(base).Error().Msg("silent")
	l.Info().Ctx(ctx).Str("trace_id", "explicit").Any("trace_id", "ignored").Send()
	l.Log(ctx, log.InfoLevel, "typed", slog.Int("port", 80))
	l.Slog().With("trace_id", "slog").InfoContext(ctx, "bound", "trace_id", "ignored")
	l.Slog().InfoContext(base, "fallback")
	l.Slog().WithGroup("outer").With("trace_id", "inside").WithGroup("empty").InfoContext(ctx, "nested")
	l.Info().Ctx(nil).Send()
	if strings.Count(b.String(), `"trace_id":`) != 7 {
		t.Fatal(b.String())
	}
	rows := records(t, &b)
	for i, want := range []any{"native", "explicit", "native", "slog", "framework", "native", nil} {
		if rows[i]["trace_id"] != want {
			t.Fatal(rows[i])
		}
	}
	if rows[5]["outer"].(map[string]any)["trace_id"] != "inside" {
		t.Fatal(rows)
	}
}

func TestSlog(t *testing.T) {
	var b bytes.Buffer
	h := log.New(&b).Slog().Handler()
	err := slogtest.TestHandler(h, func() []map[string]any {
		rows := records(t, &b)
		for _, m := range rows {
			m[slog.MessageKey] = m["message"]
		}
		return rows
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, sec := range []int64{42, 99, 42} {
		ts := time.Unix(sec, 0).UTC()
		if err := h.Handle(context.Background(), slog.NewRecord(ts, slog.LevelInfo, "clock", 0)); err != nil {
			t.Fatal(err)
		}
		if records(t, &b)[0]["time"] != ts.Format(time.RFC3339) {
			t.Fatal(ts)
		}
	}
}

func TestFilterAndSample(t *testing.T) {
	var b bytes.Buffer
	l := log.New(&b, log.SampleEvery(3))
	child := l.With(slog.String("service", "test"))
	if l.Debug().Enabled() || l.At(-1).Enabled() || l.At(log.Off).Enabled() {
		t.Fatal("invalid threshold")
	}
	l.Debug().Ctx(nil).Str("a", "b").Err(nil).Any("k", nil).Msgf("ignored")
	for range 2 {
		l.Info().Msg("first")
		child.Info().Msg("second")
		l.Slog().Info("third")
		l.Warn().Msg("warn")
		l.Error().Msg("error")
	}
	l.SetLevel(log.Off)
	child.Error().Msg("silent")
	if rows := records(t, &b); len(rows) != 6 || rows[0]["message"] != "first" || rows[3]["message"] != "first" {
		t.Fatal(rows)
	}
}

func TestPrepared(t *testing.T) {
	for _, layout := range []string{"", time.RFC3339, time.RFC3339Nano, `"2006"`} {
		var b bytes.Buffer
		l := log.New(&b, log.TimeFormat(layout))
		p := l.Prepare(log.DebugLevel, "ready", slog.String("app", "demo"))
		p.Write()
		if b.Len() != 0 {
			t.Fatal(b.String())
		}
		l.SetLevel(log.DebugLevel)
		p.Write()
		p.Write()
		rows := records(t, &b)
		if len(rows) != 2 {
			t.Fatal(rows)
		}
		for _, m := range rows {
			if m["app"] != "demo" || m["message"] != "ready" || (m["time"] == nil) != (layout == "") {
				t.Fatal(m)
			}
		}
	}
}

func TestAccess(t *testing.T) {
	var b bytes.Buffer
	l := log.New(&b)
	for _, status := range []int{200, 400, 503, 0} {
		l.Access(log.Access{Method: "GET", Route: "/users/{id}", TraceID: "test", Status: status, Bytes: 42, Duration: time.Millisecond, Aborted: status == 0})
	}
	rows := records(t, &b)
	for i, want := range []string{"info", "warn", "error", "error"} {
		m := rows[i]
		if m["level"] != want || m["duration_ns"] != 1e6 || m["trace_id"] != "test" || m["bytes"] != 42.0 || m["aborted"] != (i == 3) {
			t.Fatal(m)
		}
	}
}

type short struct{}

func (short) Write(b []byte) (int, error) { return len(b) - 1, nil }

func TestErrors(t *testing.T) {
	var got error
	opt := log.OnError(func(err error) { got = err })
	if log.New(short{}, opt).Info().Msg("short") != io.ErrShortWrite || got != io.ErrShortWrite {
		t.Fatal(got)
	}
	got = nil
	l := log.New(short{}, opt, log.BufferSize(4096))
	if err := l.Info().Msg("buffered"); err != nil || got != nil {
		t.Fatal(err, got)
	}
	if l.Flush() != io.ErrShortWrite || got != io.ErrShortWrite {
		t.Fatal(got)
	}
}

func TestConcurrent(t *testing.T) {
	for _, opts := range [][]log.Option{nil, {log.BufferSize(1024)}} {
		var b bytes.Buffer
		l := log.New(&b, opts...).With(slog.String("service", "demo"))
		p := l.Prepare(log.InfoLevel, "alive")
		var wg sync.WaitGroup
		for i := range 32 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				child := l.With(slog.Int("worker", i))
				for j := range 50 {
					child.Info().Int("i", j).Send()
					child.Slog().WithGroup("group").Info("write", "n", j)
					p.Write()
					child.SetLevel(log.InfoLevel)
					if err := l.Flush(); err != nil {
						t.Error(err)
					}
				}
			}()
		}
		wg.Wait()
		if rows := records(t, &b); len(rows) != 32*50*3 {
			t.Fatal(len(rows))
		}
	}
}

func FuzzJSON(f *testing.F) {
	for _, s := range []string{"", "01234567", "中文\n\x00\x1f", "\xff\x80", "1234567\"\\", "abcdefghij\n\r"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var b bytes.Buffer
		l := log.New(&b, log.TimeFormat(""))
		l.Info().Str("k"+s, s).Msg(s)
		rows := records(t, &b)
		var normalized string
		enc, _ := json.Marshal(s)
		json.Unmarshal(enc, &normalized)
		if rows[0]["k"+normalized] != normalized || (s != "" && rows[0]["message"] != normalized) {
			t.Fatalf("round trip failed for %q", s)
		}
	})
}

func TestTraceGroup(t *testing.T) {
	var b bytes.Buffer
	l := log.New(&b).Slog()
	ctx := log.WithTraceID(context.Background(), "ctx")
	l.WithGroup("trace_id").InfoContext(ctx, "empty")
	l.WithGroup("trace_id").With("k", 1).InfoContext(ctx, "group")
	l.With("trace_id", "bound").WithGroup("trace_id").InfoContext(ctx, "collision", "k", 1)
	if strings.Count(b.String(), `"trace_id":`) != 3 {
		t.Fatal(b.String())
	}
	rows := records(t, &b)
	if rows[0]["trace_id"] != "ctx" || rows[1]["trace_id"].(map[string]any)["k"] != 1.0 || rows[2]["trace_id"] != "bound" {
		t.Fatal(rows)
	}
}
