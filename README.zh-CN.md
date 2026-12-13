# OmniLog

[English](README.md) · 简体中文

Go 结构化日志库，输出一行一条 JSON。核心包支持 Go 1.23 及以上版本，只依赖标准库。接口主要参考 [zerolog](https://github.com/rs/zerolog) 的链式写法，借鉴 [zap](https://github.com/uber-go/zap) 的动态级别、强类型字段和写入前检查。

## 快速开始

在当前仓库可以直接运行 `go test -run ExampleNew`。在其他项目试用本地源码时，可以先用 `go mod edit -replace=github.com/herlanai/omnilog=../omnilog` 指向本地目录，再执行 `go get github.com/herlanai/omnilog`。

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
    log.Info().Ctx(ctx).Int("order_id", 42).Msg("订单已创建")
}
```

```json
{"level":"info","service":"orders","time":"2026-12-13T06:00:00Z","order_id":42,"trace_id":"demo-42","message":"订单已创建"}
```

默认从 Info 开始记录，时间为 UTC RFC3339，精确到秒。可在 `New` 中传入 `omnilog.TimeFormat(time.RFC3339Nano)` 提高精度，或 `omnilog.TimeFormat("")` 关闭时间戳。传入 nil 输出时使用 stderr。

## 选择写法

```go
log.Error().Ctx(ctx).Err(err).Dur("elapsed_ns", elapsed).Msg("提交失败")
log.Log(ctx, omnilog.InfoLevel, "已支付", slog.Int64("amount", 100))
log.Slog().WithGroup("order").InfoContext(ctx, "已支付", "id", 42)
```

- 高频路径优先用 `Str`、`Int`、`Int64`、`Uint64`、`Bool`、`Float64`、`Time` 和 `Dur`。时长单位为纳秒。非有限浮点数编码为字符串。
- `Any` 支持结构体、切片和 map，使用标准库 JSON 编码，编码失败时输出以 `!ERROR` 开头的字符串。`Err(nil)` 跳过该字段。
- `Logger` 可在多个 goroutine 中复用。事件只属于当前调用者，必须用 `Msg`、`Msgf`、`Send` 或 `Discard` 结束一次，之后不能再用。`Send` 省略消息。
- `With` 在创建子 logger 时编码一次字段。顶层的 `trace_id` 只写一次，优先使用已绑定值、首个显式字段，最后才采用上下文。其他键不去重，请避免与 `level`、`message`、`time` 和已有字段重名。

## 上下文与 OmniFlux

`WithTraceID` 设置关联 ID，`TraceID` 可以从派生的 Go context 读取它。对实现了 `TraceID() string` 的框架上下文，直接用 `log.Info().Ctx(ctx)`。同一请求有多条日志时可以预绑定 ID。

```go
requestLog := log.Bind(ctx)
ctx = omnilog.WithLogger(ctx, requestLog)
omnilog.FromContext(ctx).Info().Msg("开始处理")
```

`Bind` 只保存 ID，不持有请求对象。不要跨请求复用绑定过 ID 的子 logger。`FromContext` 缺少 logger 时返回 nil，链式写入会静默跳过。

OmniFlux 负责解析请求头、生成 ID 和传递上下文。配置 `TraceSource` 后，即使标准 context 包装了框架私有的追踪信息，仍然可以通过 `flux.TraceID` 获取它。以下代码中 `flux` 指 `github.com/herlanai/omniflux`。

```go
log := omnilog.New(os.Stderr, omnilog.TraceSource(flux.TraceID))
slog.SetDefault(log.Slog()) // 可选，让 c.Logger() 和 slog.InfoContext 也走同一输出
access := flux.Observe(func(_ context.Context, a flux.Access) {
    log.Access(omnilog.Access(a))
})
handler := flux.Around(app, access, flux.Recover)
```

访问日志包含方法、路由模板、状态、响应字节数、耗时、是否中断和追踪 ID。4xx 为 Warn，5xx 或中断为 Error。请只传路由模板，避免记录原始 URL、查询参数及认证头。[可运行的接入示例](examples/omniflux) 支持按路径跳过健康检查，示例模块默认使用同级目录的 OmniFlux 源码。

## 控制开销与错误

```go
log := omnilog.New(os.Stderr,
    omnilog.BufferSize(64<<10),
    omnilog.SampleEvery(10),
    omnilog.OnError(func(err error) { fmt.Fprintln(os.Stderr, err) }),
)
defer log.Flush()
log.SetLevel(omnilog.DebugLevel)
if e := log.Debug(); e.Enabled() {
    e.Any("snapshot", expensiveSnapshot()).Msg("状态")
}
```

级别从低到高依次为 Trace、Debug、Info、Warn、Error，另有 Off。所有派生 logger 共享级别和采样计数。`SampleEvery(10)` 在每个低于 Warn 的级别保留第 1、11、21… 条，Warn 和 Error 不采样。默认保留全部。昂贵参数应在 `e.Enabled()` 之后计算。

默认同步写入，调用方可直接检查 `Msg` 等方法返回的错误。`slog` 不向调用方返回写入错误，可用 `OnError` 处理。缓冲模式没有后台线程，写满时同步提交，低流量服务应定期 `Flush`，退出前检查其错误。`Flush` 不关闭文件，也不执行 fsync。多个 goroutine 写同一目标时请共享一个 logger 或其子 logger。

对于内容完全固定的心跳，可复用整条记录。每次 `Write` 仍检查级别与采样，并提交一条完整记录。默认时间精度下每秒更新缓存，关闭时间戳后可始终复用相同字节。

```go
heartbeat := log.Prepare(omnilog.InfoLevel, "alive", slog.String("worker", "billing"))
// 每次心跳
err := heartbeat.Write()
```

## 验证

```sh
go test -race ./...
go vet ./...
go test -fuzz=FuzzJSON -fuzztime=10s
(cd benchmarks && go test -bench=. -benchmem -benchtime=300ms -count=5)
(cd examples/omniflux && go test -race ./... && go test -bench=. -benchmem -cpu=1,12 -benchtime=300ms -count=5)
```

基准与框架示例使用独立 Go 模块，核心库不会引入 zerolog、zap 或 OmniFlux。详见[基准方法、实测结果与局限](benchmarks/README.zh-CN.md)。
