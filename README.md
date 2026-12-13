# OmniLog

English · [简体中文](README.zh-CN.md)

OmniLog is a structured Go logger that writes one JSON object per line. It supports Go 1.23 and later and depends only on the standard library. The fluent API draws on [zerolog](https://github.com/rs/zerolog). Dynamic log levels, typed fields, and checks before building a record draw on [zap](https://github.com/uber-go/zap).

## Quick start

Run `go test -run ExampleNew` in this repository to try the built-in example. To use a local checkout from a neighboring Go module, run these commands in that module.

```sh
go mod edit -replace=github.com/herlanai/omnilog=../omnilog
go get github.com/herlanai/omnilog
```

```go
package main

import (
    "context"
    "log/slog"
    "os"

    "github.com/herlanai/omnilog"
)

func main() {
    log := omnilog.New(os.Stdout).With(slog.String("service", "orders"))
    ctx := omnilog.WithTraceID(context.Background(), "demo-42")
    log.Info().Ctx(ctx).Int("order_id", 42).Msg("Order created")
}
```

Example output

```json
{"level":"info","service":"orders","time":"2026-12-13T06:00:00Z","order_id":42,"trace_id":"demo-42","message":"Order created"}
```

By default, OmniLog logs at Info and above and uses UTC timestamps in RFC3339 format with second precision. Pass `omnilog.TimeFormat(time.RFC3339Nano)` to `New` for finer precision or `omnilog.TimeFormat("")` to omit timestamps. A nil writer selects stderr.

## Choose a logging API

```go
log.Error().Ctx(ctx).Err(err).Dur("elapsed_ns", elapsed).Msg("Submission failed")
log.Log(ctx, omnilog.InfoLevel, "Payment received", slog.Int64("amount", 100))
log.Slog().WithGroup("order").InfoContext(ctx, "Payment received", "id", 42)
```

- On hot paths, use `Str`, `Int`, `Int64`, `Uint64`, `Bool`, `Float64`, `Time`, and `Dur`. OmniLog writes durations as integer nanoseconds and nonfinite floats as strings.
- `Any` uses the standard JSON encoder for structs, slices, and maps. If encoding fails, the field contains a string starting with `!ERROR`. `Err(nil)` omits the field.
- Share a `Logger` across goroutines. Keep each event in one goroutine and finish it exactly once with `Msg`, `Msgf`, `Send`, or `Discard`. Never reuse a finished event. `Send` omits the message.
- `With` encodes fields once when creating a child logger. OmniLog writes the top-level `trace_id` once. A bound ID takes precedence over the first explicit field, which takes precedence over the context. Other keys can repeat, so avoid collisions with `level`, `message`, `time`, and existing fields.

## Context and OmniFlux

Use `WithTraceID` to associate an ID with a Go context and `TraceID` to read it from derived contexts. If your framework context implements `TraceID() string`, pass it directly to `log.Info().Ctx(ctx)`. For multiple logs within one request, bind the ID once.

```go
requestLog := log.Bind(ctx)
ctx = omnilog.WithLogger(ctx, requestLog)
omnilog.FromContext(ctx).Info().Msg("Processing started")
```

`Bind` retains only the ID. Keep the bound logger scoped to the request. When no logger is present, `FromContext` returns nil and fluent calls silently skip the record.

OmniFlux parses request headers, generates IDs, and propagates context. Configure `TraceSource` so that `flux.TraceID` can retrieve the ID even after a standard Go context wraps the framework context. The example imports `github.com/herlanai/omniflux` as `flux`.

```go
log := omnilog.New(os.Stderr, omnilog.TraceSource(flux.TraceID))
slog.SetDefault(log.Slog()) // Optional. Routes c.Logger() and slog.InfoContext to the same writer.
access := flux.Observe(func(_ context.Context, a flux.Access) {
    log.Access(omnilog.Access(a))
})
handler := flux.Around(app, access, flux.Recover)
```

Access logs include the HTTP method, route template, status, response bytes, duration, abort flag, and trace ID. A 4xx response logs at Warn. A 5xx response or an aborted request logs at Error. Pass only the route template to avoid logging raw URLs, query parameters, or authorization headers. The [runnable adapter](examples/omniflux) can skip health checks by path and uses a neighboring OmniFlux checkout.

## Control overhead and handle errors

```go
log := omnilog.New(os.Stderr,
    omnilog.BufferSize(64<<10),
    omnilog.SampleEvery(10),
    omnilog.OnError(func(err error) { fmt.Fprintln(os.Stderr, err) }),
)
defer log.Flush()
log.SetLevel(omnilog.DebugLevel)
if e := log.Debug(); e.Enabled() {
    e.Any("snapshot", expensiveSnapshot()).Msg("Current state")
}
```

Levels in ascending order are Trace, Debug, Info, Warn, and Error. Off disables logging. Child loggers share the level and sampling counters. By default, OmniLog keeps all enabled events. `SampleEvery(10)` keeps events 1, 11, 21, and so on for each level below Warn. Warn and Error bypass sampling. Check `e.Enabled()` before computing expensive arguments.

Writes are synchronous by default. Methods such as `Msg` return write errors. Use `OnError` to handle failures when calling through `slog`, which does not return write errors to the caller.

Buffering uses no background worker. A full buffer flushes synchronously. For low-volume services, call `Flush` periodically and check its return value at shutdown. `Flush` leaves the file open and does not call fsync. If multiple goroutines write to the same destination, share one logger or its children.

For recurring messages with fixed content, prepare the record once. Each `Write` still checks the level and sampling policy before submitting a complete record. With default timestamps, the cached line refreshes once per second. With timestamps disabled, every write can reuse the same bytes.

```go
heartbeat := log.Prepare(omnilog.InfoLevel, "alive", slog.String("worker", "billing"))
// On each heartbeat
err := heartbeat.Write()
```

## Tests and benchmarks

```sh
go test -race ./...
go vet ./...
go test -fuzz=FuzzJSON -fuzztime=10s
(cd benchmarks && go test -bench=. -benchmem -benchtime=300ms -count=5)
(cd examples/omniflux && go test -race ./... && go test -bench=. -benchmem -cpu=1,12 -benchtime=300ms -count=5)
```

The benchmarks and framework example use separate Go modules to keep zerolog, zap, and OmniFlux out of the core dependency tree. See the [benchmark methodology, results, and limitations](benchmarks/README.md).
