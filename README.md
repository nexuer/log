# nexuer/log

[![Go Reference](https://pkg.go.dev/badge/github.com/nexuer/log.svg)](https://pkg.go.dev/github.com/nexuer/log)
[![Go Version](https://img.shields.io/badge/Go-1.21+-00ADD8?logo=go)](https://go.dev/)
[![Zero Dependencies](https://img.shields.io/badge/dependencies-0-brightgreen)](#)
[![License](https://img.shields.io/badge/license-MIT-blue)](./LICENSE)

[English](./README.md) · [简体中文](./README.zh-CN.md) · [logmgr](./logmgr/README.md) · [Benchmarks](./benchmarks/README.md)

Fast, structured, zero-dependency logging in Go.

## Installation

```sh
go get -u github.com/nexuer/log
```

Requires Go 1.21 or later. Zero external dependencies.

## Quick Start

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

Output:

```text
[api] INFO ts=2026-04-10T12:00:00+08:00 caller=main.go:16 msg="server started"
[api] INFO ts=2026-04-10T12:00:00+08:00 caller=main.go:17 msg="listening on :8080"
[api] INFO ts=2026-04-10T12:00:00+08:00 caller=main.go:18 msg="request ok" status=200 path=/orders
```

Replace `NewTextHandler` with `NewJSONHandler` for JSON output:

```json
{"logger":"api","level":"INFO","ts":"2026-04-10T12:00:00+08:00","caller":"main.go:18","msg":"request ok","status":200,"path":"/orders"}
```

## Usage

### Levels & Logging Styles

Each level (`Debug`, `Info`, `Warn`, `Error`, `Fatal`) provides plain, formatted, and structured methods:

```go
logger.Info("hello", "world")         // plain
logger.Infof("user %s logged in", id) // printf-style
logger.Infow("order paid", "id", 42)  // structured (kvs, Field, or slog.Attr)
```

Global helpers (`log.Info`, `log.Infow`, `log.WithContext`, `log.SetDefault`) are also available. `*Logger` implements `io.Writer` for `stdlog.New(logger, "", 0)` and `http.Server.ErrorLog`.

### Context & Dynamic Fields

Pass a request context via `WithContext(ctx)` and extract fields on demand with `Lazy`:

```go
type ctxKey string

reqID := log.Lazy("req_id", func(ctx context.Context) log.Value {
	if ctx != nil {
		if id, ok := ctx.Value(ctxKey("req_id")).(string); ok {
			return log.StringValue(id)
		}
	}
	return log.Value{} // omitted when empty
})

logger := log.New(
	log.WithWriter(os.Stdout),
	log.WithHandler(log.NewJSONHandler(nil)),
).WithFields(log.Timestamp("ts", time.RFC3339), reqID)

ctx := context.WithValue(context.Background(), ctxKey("req_id"), "req-42")
logger.WithContext(ctx).Infow("handled", "ms", 12)
```

### Groups, Caller, Stack & Replacer

```go
// Nested groups
orderLog := logger.WithGroup("order").With("service", "checkout")
orderLog.Infow("created", "id", 1024)

// Caller & Stack fields
logger.Infow("failed", log.Err(err), log.Caller("caller", 0), log.StackN("stack", 0, 8))

// Rename or redact fields (including NameKey, LevelKey, MessageKey)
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

### File Rotation (`FileWriter`)

```go
fw := &log.FileWriter{
	Filename:         "logs/app.log",
	MaxSize:          100 << 20,      // rotate at 100 MiB
	MaxBackups:       10,             // max rotated files
	MaxAge:           7,              // max days to keep backups
	RotationInterval: 24 * time.Hour, // rotate every 24h
	Compress:         true,           // gzip rotated files
}
defer fw.Close()

logger := log.New(log.WithWriter(fw), log.WithHandler(log.NewJSONHandler(nil)))
```

### `log/slog` Handler

```go
slogger := slog.New(log.NewSlogHandler(logger))
slogger.Info("served", "status", 200, "ids", []int{1, 2, 3})
```

### Application Manager (`logmgr`)

For multi-module scopes, runtime hot-reloading, and CLI flags (`--log-level`, `--log-set`), see [`logmgr/README.md`](./logmgr/README.md).

## Performance

As measured by our [benchmarking suite](./benchmarks/README.md), `nexuer/log` achieves zero allocations across common JSON, Text, and `log/slog` hot paths.

Log a message at a disabled level:

| Package | Time | Objects Allocated |
| :--- | ---: | ---: |
| **nexuer/log** | **4.36 ns/op** | **0 allocs/op** |
| phuslu/log | 2.97 ns/op | 0 allocs/op |
| zerolog | 3.36 ns/op | 0 allocs/op |
| stdlib slog | 5.60 ns/op | 0 allocs/op |
| logrus | 12.86 ns/op | 1 allocs/op |
| zap (sugared) | 30.54 ns/op | 0 allocs/op |
| zap | 36.35 ns/op | 0 allocs/op |

Log a message with a logger that already has 10 fields of context (JSON):

| Package | Time | Objects Allocated |
| :--- | ---: | ---: |
| **nexuer/log** | **214.9 ns/op** | **0 allocs/op** |
| phuslu/log | 98.73 ns/op | 0 allocs/op |
| zerolog | 170.2 ns/op | 0 allocs/op |
| zap | 308.6 ns/op | 0 allocs/op |
| zap (sugared) | 332.4 ns/op | 0 allocs/op |
| stdlib slog | 498.6 ns/op | 0 allocs/op |
| logrus | 7686 ns/op | 53 allocs/op |

Log a message and 3 fields (`request_id`, `status`, `ok`) to an `io.Writer` (JSON):

| Package | Time | Objects Allocated |
| :--- | ---: | ---: |
| **nexuer/log** | **327.1 ns/op** | **0 allocs/op** |
| phuslu/log | 107.0 ns/op | 0 allocs/op |
| zerolog | 203.9 ns/op | 0 allocs/op |
| zap | 484.8 ns/op | 1 allocs/op |
| stdlib slog | 613.2 ns/op | 0 allocs/op |
| zap (sugared) | 624.2 ns/op | 1 allocs/op |
| logrus | 2168 ns/op | 30 allocs/op |

Log a message and 3 fields in native Text / Console format:

| Package | Time | Objects Allocated |
| :--- | ---: | ---: |
| **nexuer/log** | **559.4 ns/op** | **0 allocs/op** |
| phuslu/log | 523.1 ns/op | 2 allocs/op |
| zap | 542.2 ns/op | 2 allocs/op |
| stdlib slog | 957.3 ns/op | 0 allocs/op |
| zerolog | 4853 ns/op | 61 allocs/op |
| logrus | 10929 ns/op | 80 allocs/op |

Drop-in `log/slog` handler (`slog.New(log.NewSlogHandler(...))` vs stdlib `log/slog`):

| Workload | stdlib `slog` | **nexuer/log** | Objects Allocated (stdlib vs nexuer) |
| :--- | ---: | ---: | :--- |
| JSON · static message | 410.4 ns/op | **398.7 ns/op** | 0 vs **0** |
| JSON · 5 fields | 680.7 ns/op | **636.1 ns/op** | 0 vs **0** |
| JSON · `[]int` slice | 758.7 ns/op | **560.8 ns/op** | 1 vs **0** |
| Text · static message | 695.6 ns/op | **642.2 ns/op** | 0 vs **0** |
| Text · 5 fields | 1253 ns/op | **931.5 ns/op** | 0 vs **0** |
| Text · `[]int` slice | 1526 ns/op | **986.6 ns/op** | 11 vs **0** |

## License

Released under the [MIT License](./LICENSE).
