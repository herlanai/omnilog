# Benchmarks

English · [简体中文](README.zh-CN.md)

The logging benchmarks ran on an Apple M2 Max with macOS arm64, Go 1.24.3, zerolog v1.35.1, and zap v1.28.0. Each cell reports the median of five runs with a 300 ms benchmark duration per run. Lower ns/op is better. Speedup is zerolog time divided by OmniLog time. Parallel results measure aggregate throughput and cannot predict individual request latency.

[Benchmark code](compare_test.go) · [Raw results](results.txt) · [OmniFlux results](http.txt)

## Dynamic records

| Scenario | OmniLog ns/op | zerolog ns/op | zap ns/op | Speedup over zerolog |
| --- | ---: | ---: | ---: | ---: |
| Disabled Debug | 4.28 | 4.30 | 4.00 | 1.01× |
| Short message | 27.56 | 47.24 | 152.1 | 1.71× |
| Integer, string, and boolean | 73.0 | 87.19 | 263.7 | 1.19× |
| Access log, fluent API | 174.7 | 228.5 | 495.6 | 1.31× |
| Access log, dedicated Access method | 121.0 | 228.5 | 495.6 | 1.89× |
| Access, 12 parallel workers | 20.17 | 37.25 | 222.0 | 1.85× |
| Access, one write to /dev/null per record | 1328 | 1434 | 1751 | 1.08× |
| Access, 64 KiB buffer writing to /dev/null | 134.2 | 235.0 | 534.7 | 1.75× |

- The first six rows use `io.Discard` to measure encoding and writer calls. The last two include system calls but exclude disk persistence. The buffered benchmark runs serially with the same `bufio.Writer` configuration for each library and includes the final flush.
- Access records include an RFC3339 timestamp with second precision and the fields `trace_id`, `method`, `route`, `status`, `bytes`, `duration_ns`, and `aborted`. The byte count changes on each iteration. Other scenarios omit timestamps. Sampling is off for all three libraries. Tests decode and compare the records and check timestamp formatting separately.
- OmniLog measured 0 B/op and 0 allocs/op in every row above. These results do not cover arbitrary objects passed to `Any`, formatted strings, child logger creation, or every timestamp layout. The differences for disabled logging are too small to establish a consistent advantage.

## Fixed messages and the 100× target

Dynamic logging fell short of the 100× target. This separate benchmark measures how much work pre-encoding can save when the entire message stays constant. Timestamps are off, and preparation happens outside the timed loop. Each iteration calls the writer once. A separate test verifies that all four approaches produce identical bytes.

| Message and destination | OmniLog Msg | OmniLog Prepare | zerolog Msg | zerolog with message bound |
| --- | ---: | ---: | ---: | ---: |
| 16 B, io.Discard | 25.87 | 5.504 | 51.59 | 38.85 |
| 4 KiB, io.Discard | 595.6 | 5.491 | 1448 | 84.33 |
| 4 KiB, copy into a reused bytes.Buffer | 685 | 63.80 | 1493 | 138.3 |

For the fixed 4 KiB message, OmniLog's `Prepare` achieved **264×** the throughput of calling zerolog's `Msg` on each iteration with `io.Discard`. That writer ignores the bytes, and pre-encoding avoids scanning and assembling the message on each call. The speedup drops to **15.4×** when zerolog also binds the message in advance and to **2.17×** when the destination copies the bytes. These ratios do not apply when fields, request IDs, or messages change between records.

## OmniFlux routing

[BenchmarkHTTP](../examples/omniflux/access_test.go) ran with the local OmniFlux checkout and Go 1.27.5. It reuses the request and response writer, serves `GET /users/42`, and returns HTTP 204. The benchmark includes routing, tracing, and access logging to `io.Discard`. It excludes network traffic. The baseline uses `fluxlog.Access` and `fluxlog.New` from the same checkout.

| GOMAXPROCS | OmniLog ns/op | fluxlog + zerolog ns/op | Relative throughput | Allocations per request (OmniLog vs. baseline) |
| --- | ---: | ---: | ---: | ---: |
| 1 | 470.6 | 669.7 | 1.42× | 4 vs. 5 |
| 12 | 215.3 | 247.7 | 1.15× | 4 vs. 5 |

## Reproduce the results

Run these commands from the repository root. The second command requires an OmniFlux checkout at `../omniflux`. Its version and local changes can affect the results.

```sh
(cd benchmarks && go test -bench=. -benchmem -benchtime=300ms -count=5)
(cd examples/omniflux && go test -bench=. -benchmem -cpu=1,12 -benchtime=300ms -count=5)
```
