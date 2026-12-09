# nexuer/log

[![Go Reference](https://pkg.go.dev/badge/github.com/nexuer/log.svg)](https://pkg.go.dev/github.com/nexuer/log)
[![Go Version](https://img.shields.io/badge/Go-1.21+-00ADD8?logo=go)](https://go.dev/)
[![Zero Dependencies](https://img.shields.io/badge/dependencies-0-brightgreen)](#)
[![License](https://img.shields.io/badge/license-MIT-blue)](./LICENSE)

[English](./README.md) · [简体中文](./README.zh-CN.md) · [logmgr](./logmgr/README.zh-CN.md) · [性能测试](./benchmarks/README.md)

高性能、零外部依赖的 Go 结构化日志库。

## 安装

```sh
go get -u github.com/nexuer/log
```

需要 Go 1.21 或更高版本，零外部依赖。

## 快速开始

```go
package main

import (
	"os"

	"github.com/nexuer/log"
)

func main() {
	logger := log.New(
		log.WithWriter(os.Stdout),
		log.WithHandler(log.NewTextHandler(&log.HandlerOptions{LoggerName: "api"})),
	).WithFields(log.DefaultFields()...) // ts + caller

	logger.Info("server started")
	logger.Infof("listening on %s", ":8080")
	logger.Infow("request ok", "status", 200, "path", "/orders")
}
```

输出：

```text
[api] INFO ts=2026-04-10T12:00:00+08:00 caller=main.go:16 msg="server started"
[api] INFO ts=2026-04-10T12:00:00+08:00 caller=main.go:17 msg="listening on :8080"
[api] INFO ts=2026-04-10T12:00:00+08:00 caller=main.go:18 msg="request ok" status=200 path=/orders
```

将 `NewTextHandler` 替换为 `NewJSONHandler` 即可输出 JSON：

```json
{"logger":"api","level":"INFO","ts":"2026-04-10T12:00:00+08:00","caller":"main.go:18","msg":"request ok","status":200,"path":"/orders"}
```

## 使用指南

### 日志级别与打印方式

每个级别（`Debug`、`Info`、`Warn`、`Error`、`Fatal`）均支持普通、格式化、结构化三种写法：

```go
logger.Info("hello", "world")         // 普通拼接
logger.Infof("user %s logged in", id) // 格式化
logger.Infow("order paid", "id", 42)  // 结构化（键值对 / Field / slog.Attr）
```

同时提供包级全局入口（`log.Info`、`log.Infow`、`log.WithContext`、`log.SetDefault`）。`*Logger` 实现了 `io.Writer`，可直接传给 `stdlog.New(logger, "", 0)` 或 `http.Server.ErrorLog`。

### 上下文与动态字段

通过 `WithContext(ctx)` 传入请求上下文，配合 `Lazy` 在日志输出时提取字段：

```go
type ctxKey string

reqID := log.Lazy("req_id", func(ctx context.Context) log.Value {
	if ctx != nil {
		if id, ok := ctx.Value(ctxKey("req_id")).(string); ok {
			return log.StringValue(id)
		}
	}
	return log.Value{} // 空值自动忽略
})

logger := log.New(
	log.WithWriter(os.Stdout),
	log.WithHandler(log.NewJSONHandler(nil)),
).WithFields(log.Timestamp("ts", time.RFC3339), reqID)

ctx := context.WithValue(context.Background(), ctxKey("req_id"), "req-42")
logger.WithContext(ctx).Infow("handled", "ms", 12)
```

### 分组、Caller、堆栈与字段替换

```go
// 嵌套分组
orderLog := logger.WithGroup("order").With("service", "checkout")
orderLog.Infow("created", "id", 1024)

// Caller 与堆栈
logger.Infow("failed", log.Err(err), log.Caller("caller", 0), log.StackN("stack", 0, 8))

// 字段改名或脱敏（含内置 NameKey / LevelKey / MessageKey）
h := log.NewJSONHandler(&log.HandlerOptions{
	LoggerName: "billing",
	Replacer: func(_ context.Context, groups []string, f log.Field) log.Field {
		if len(groups) == 0 && f.Key == log.NameKey {
			f.Key = "service"
		}
		if f.Key == "password" {
			return log.String(f.Key, "***")
		}
		return f
	},
})
```

### 日志文件轮转（`FileWriter`）

```go
fw := &log.FileWriter{
	Filename:         "logs/app.log",
	MaxSize:          100 << 20,      // 超过 100 MiB 轮转
	MaxBackups:       10,             // 最多保留 10 个旧备份
	MaxAge:           7,              // 最多保留 7 天
	RotationInterval: 24 * time.Hour, // 每 24 小时轮转
	Compress:         true,           // gzip 压缩旧备份
}
defer fw.Close()

logger := log.New(log.WithWriter(fw), log.WithHandler(log.NewJSONHandler(nil)))
```

### 适配 `log/slog`

```go
slogger := slog.New(log.NewSlogHandler(logger))
slogger.Info("served", "status", 200, "ids", []int{1, 2, 3})
```

### 应用级管理（`logmgr`）

需要多模块统一配置、运行时热更新、命令行参数覆盖（`--log-level`、`--log-set`），请查看 [`logmgr/README.zh-CN.md`](./logmgr/README.zh-CN.md)。

## 性能对比

根据[基准测试套件](./benchmarks/README.md)的实测结果，`nexuer/log` 在常规 JSON、Text 及 `log/slog` 路径下均保持零分配。

记录一条被过滤掉（禁用级别）的日志：

| 日志库 | 耗时 | 内存分配 |
| :--- | ---: | ---: |
| **nexuer/log** | **4.36 ns/op** | **0 allocs/op** |
| phuslu/log | 2.97 ns/op | 0 allocs/op |
| zerolog | 3.36 ns/op | 0 allocs/op |
| 标准库 slog | 5.60 ns/op | 0 allocs/op |
| logrus | 12.86 ns/op | 1 allocs/op |
| zap (sugared) | 30.54 ns/op | 0 allocs/op |
| zap | 36.35 ns/op | 0 allocs/op |

使用已预置 10 个公共字段的 Logger 记录一条消息（JSON）：

| 日志库 | 耗时 | 内存分配 |
| :--- | ---: | ---: |
| **nexuer/log** | **214.9 ns/op** | **0 allocs/op** |
| phuslu/log | 98.73 ns/op | 0 allocs/op |
| zerolog | 170.2 ns/op | 0 allocs/op |
| zap | 308.6 ns/op | 0 allocs/op |
| zap (sugared) | 332.4 ns/op | 0 allocs/op |
| 标准库 slog | 498.6 ns/op | 0 allocs/op |
| logrus | 7686 ns/op | 53 allocs/op |

记录一条消息及 3 个字段（`request_id`、`status`、`ok`）并写入 `io.Writer`（JSON）：

| 日志库 | 耗时 | 内存分配 |
| :--- | ---: | ---: |
| **nexuer/log** | **327.1 ns/op** | **0 allocs/op** |
| phuslu/log | 107.0 ns/op | 0 allocs/op |
| zerolog | 203.9 ns/op | 0 allocs/op |
| zap | 484.8 ns/op | 1 allocs/op |
| 标准库 slog | 613.2 ns/op | 0 allocs/op |
| zap (sugared) | 624.2 ns/op | 1 allocs/op |
| logrus | 2168 ns/op | 30 allocs/op |

记录一条消息及 3 个字段（原生 Text / Console 格式）：

| 日志库 | 耗时 | 内存分配 |
| :--- | ---: | ---: |
| **nexuer/log** | **559.4 ns/op** | **0 allocs/op** |
| phuslu/log | 523.1 ns/op | 2 allocs/op |
| zap | 542.2 ns/op | 2 allocs/op |
| 标准库 slog | 957.3 ns/op | 0 allocs/op |
| zerolog | 4853 ns/op | 61 allocs/op |
| logrus | 10929 ns/op | 80 allocs/op |

作为 `log/slog` 底层 Handler（`slog.New(log.NewSlogHandler(...))` vs 标准库 `log/slog`）：

| 场景 | 标准库 `slog` | **nexuer/log** | 内存分配（标准库 vs nexuer） |
| :--- | ---: | ---: | :--- |
| JSON · 静态消息 | 410.4 ns/op | **398.7 ns/op** | 0 vs **0** |
| JSON · 5 个字段 | 680.7 ns/op | **636.1 ns/op** | 0 vs **0** |
| JSON · `[]int` 切片 | 758.7 ns/op | **560.8 ns/op** | 1 vs **0** |
| Text · 静态消息 | 695.6 ns/op | **642.2 ns/op** | 0 vs **0** |
| Text · 5 个字段 | 1253 ns/op | **931.5 ns/op** | 0 vs **0** |
| Text · `[]int` 切片 | 1526 ns/op | **986.6 ns/op** | 11 vs **0** |

## License

基于 [MIT License](./LICENSE) 开源。
