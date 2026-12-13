package fluxlog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	flux "github.com/herlanai/omniflux"
	old "github.com/herlanai/omniflux/fluxlog"
	"github.com/herlanai/omnilog"
	"github.com/herlanai/omnilog/examples/omniflux"
)

func TestTrace(t *testing.T) {
	var out bytes.Buffer
	log := fluxlog.New(&out).With(slog.String("service", "orders"))
	previous := slog.Default()
	slog.SetDefault(log.Slog())
	defer slog.SetDefault(previous)
	app := flux.Around(flux.Compile(flux.GET("/users/{id}", func(c flux.Context) flux.Reply {
		log.Info().Ctx(c).Msg("native")
		ctx, cancel := context.WithCancel(c.Context)
		defer cancel()
		slog.InfoContext(ctx, "derived")
		c.Logger().InfoContext(c, "bound")
		if omnilog.TraceID(c) != c.TraceID() {
			t.Error("missing native ID")
		}
		return flux.Empty(204)
	})), fluxlog.Access(log, "/health"), flux.Recover)
	for _, path := range []string{"/health?token=secret", "/users/private?token=secret", "/missing"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "secret")
		req.Header.Set("X-Trace-ID", "demo-42")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if path != "/health?token=secret" && w.Header().Get(flux.TraceHeader) != "demo-42" {
			t.Fatal(w.Header())
		}
	}
	if strings.Contains(out.String(), "secret") || strings.Contains(out.String(), "private") || strings.Contains(out.String(), "/missing") {
		t.Fatal(out.String())
	}
	lines := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte{'\n'})
	if len(lines) != 5 {
		t.Fatal(out.String())
	}
	for i, line := range lines {
		var m map[string]any
		if json.Unmarshal(line, &m) != nil || m["trace_id"] != "demo-42" || bytes.Count(line, []byte(`"trace_id":`)) != 1 || m["service"] != "orders" {
			t.Fatal(string(line))
		}
		if i == 3 && (m["route"] != "GET /users/{id}" || m["status"] != float64(204)) {
			t.Fatal(m)
		}
		if i == 4 && m["level"] != "warn" {
			t.Fatal(m)
		}
	}
}

type sink struct {
	header http.Header
	status int
}

func (s *sink) Header() http.Header         { return s.header }
func (s *sink) WriteHeader(status int)      { s.status = status }
func (s *sink) Write(b []byte) (int, error) { return len(b), nil }

func BenchmarkHTTP(b *testing.B) {
	app := flux.Compile(flux.GET("/users/{id}", func(flux.Context) flux.Reply { return flux.Empty(204) }))
	for _, tc := range []struct {
		name  string
		layer flux.Layer
	}{
		{"Omni", fluxlog.Access(fluxlog.New(io.Discard))},
		{"Zero", old.Access(old.New(io.Discard))},
	} {
		h := tc.layer(app)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				w := &sink{header: make(http.Header)}
				r := httptest.NewRequest("GET", "/users/42", nil)
				for pb.Next() {
					w.status = 0
					h.ServeHTTP(w, r)
					if w.status != 204 {
						b.Error(w.status)
						return
					}
				}
			})
		})
	}
}

func TestAborted(t *testing.T) {
	var out bytes.Buffer
	log := fluxlog.New(&out)
	h := fluxlog.Access(log)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "part")
		panic(http.ErrAbortHandler)
	}))
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Fatal("abort was swallowed")
		}
		var m map[string]any
		if json.Unmarshal(out.Bytes(), &m) != nil || m["level"] != "error" || m["aborted"] != true || m["bytes"] != float64(4) || m["status"] != float64(200) || m["trace_id"] == nil {
			t.Fatal(out.String())
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}
