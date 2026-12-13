# 性能基准

[English](README.md) · 简体中文

Apple M2 Max，macOS arm64，Go 1.24.3，zerolog v1.35.1，zap v1.28.0。每组运行五次，每次至少 300 ms。下表为中位数，单位 ns/op，越低越好。倍数为 zerolog 耗时除以 OmniLog 耗时。并行结果体现吞吐量，不能当作单条延迟。

[基准代码](compare_test.go) · [原始结果](results.txt) · [OmniFlux 结果](http.txt)

## 动态日志

| 场景 | OmniLog | zerolog | zap | 相对 zerolog |
| --- | ---: | ---: | ---: | ---: |
| 关闭的 Debug | 4.28 | 4.30 | 4.00 | 1.01× |
| 短消息 | 27.56 | 47.24 | 152.1 | 1.71× |
| 整数、字符串、布尔值 | 73.0 | 87.19 | 263.7 | 1.19× |
| 访问日志，链式 API | 174.7 | 228.5 | 495.6 | 1.31× |
| 访问日志，专用 Access | 121.0 | 228.5 | 495.6 | 1.89× |
| Access，12 路并行 | 20.17 | 37.25 | 222.0 | 1.85× |
| Access，每条写 /dev/null | 1328 | 1434 | 1751 | 1.08× |
| Access，64 KiB 缓冲后写 /dev/null | 134.2 | 235.0 | 534.7 | 1.75× |

- 前六行写入 `io.Discard`，保留编码和调用 writer 的成本。最后两行包含系统调用，没有测量持久化到磁盘的成本。缓冲组共用相同配置的 `bufio.Writer`，单线程运行，计入最后一次 Flush。
- 访问日志开启 RFC3339 秒级时间戳，字段为 trace_id、method、route、status、bytes、duration_ns 和 aborted，其中 bytes 随迭代变化。其他行不带时间戳。三种库都未开启采样。测试先解码并比较输出，时间戳单独检查格式。
- 本表 OmniLog 的路径均测得 0 B/op、0 allocs/op。该结论不涵盖任意对象的 `Any`、格式化字符串、子 logger 构造或所有时间格式。禁用日志的微小差异不宜解读为稳定优势。

## 固定消息与 100 倍目标

普通动态日志没有达到 100 倍。下面单独测试固定内容，展示避免重复编码的收益。关闭时间戳，预先准备好完全相同的消息，准备成本不计入循环。每次均调用一次 Write，测试另行验证四种方式生成相同的字节。

| 消息和输出 | OmniLog Msg | OmniLog Prepare | zerolog Msg | zerolog 预绑定 message |
| --- | ---: | ---: | ---: | ---: |
| 16 B，io.Discard | 25.87 | 5.504 | 51.59 | 38.85 |
| 4 KiB，io.Discard | 595.6 | 5.491 | 1448 | 84.33 |
| 4 KiB，复制到复用的 bytes.Buffer | 685 | 63.80 | 1493 | 138.3 |

4 KiB 固定消息使用 `Prepare` 对比 zerolog 每次执行 `Msg`，写入 `io.Discard` 时为 **264×**。这里目标 writer 不读取数据，预编码省掉了每次扫描和组装。对比同样预绑定的 zerolog，差距缩小到 **15.4×**，再计入目标缓冲区拷贝为 **2.17×**。这些数字不适用于每次改变字段、请求 ID 或消息的日志。

## OmniFlux 路由实测

使用本地 OmniFlux 工作区和 Go 1.27.5。[BenchmarkHTTP](../examples/omniflux/access_test.go) 复用请求及响应接收器，每轮处理 `GET /users/42` 并返回 204，包含框架路由、追踪和访问日志，写入 `io.Discard`，不含网络。基线为该工作区的 `fluxlog.Access` 与 `fluxlog.New`。

| GOMAXPROCS | OmniLog ns/op | fluxlog + zerolog ns/op | 相对吞吐量 | 每次请求分配次数 |
| --- | ---: | ---: | ---: | ---: |
| 1 | 470.6 | 669.7 | 1.42× | 4 对 5 |
| 12 | 215.3 | 247.7 | 1.15× | 4 对 5 |

## 复现

从仓库根目录执行。第二组依赖相邻目录 `../omniflux`，框架版本和工作区改动都会影响结果。

```sh
(cd benchmarks && go test -bench=. -benchmem -benchtime=300ms -count=5)
(cd examples/omniflux && go test -bench=. -benchmem -cpu=1,12 -benchtime=300ms -count=5)
```
