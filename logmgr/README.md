# logmgr

[English](./README.md) · [简体中文](./README.zh-CN.md) · [Core `log`](../README.md)

Application-level logger management for [`github.com/nexuer/log`](../README.md): scoped configuration, CLI flags, runtime hot-reloading, and file lifecycle management.

---

## Quick Start

```go
package main

import (
	"context"
	"flag"

	"github.com/nexuer/log"
	"github.com/nexuer/log/logmgr"
)

func main() {
	logmgr.AddFlags(flag.CommandLine)
	flag.Parse()

	logmgr.Init("app",
		logmgr.WithLevel(log.LevelInfo),
		logmgr.WithFormat(logmgr.TextFormat),
		logmgr.WithFields(log.DefaultFields()...),
	)
	defer logmgr.Close()

	// Register a domain scope (inherits Init options)
	db := logmgr.Register("db", logmgr.WithLevel(log.LevelWarn))

	// Get loggers by name
	orderLog := logmgr.Logger("order") // name: "app.order"
	dbLog := db.Logger("mysql")        // name: "db.mysql"

	orderLog.Info("service ready")
	orderLog.WithContext(context.Background()).Infof("order %d created", 42)
	dbLog.Warn("slow query")

	// Update scope config at runtime (all existing loggers update immediately)
	logmgr.Get().Apply(logmgr.WithLevel(log.LevelDebug))
}
```

## Configuration

```go
logmgr.Init("app",
	logmgr.WithLevel(log.LevelInfo),
	logmgr.WithFormat(logmgr.JSONFormat),          // TextFormat | JSONFormat
	logmgr.WithOutput(logmgr.FileOutput),          // StderrOutput | StdoutOutput | FileOutput
	logmgr.WithFileDir("logs"),                    // writes to <dir>/<name>.log
	logmgr.WithFileSize(100),                      // MB (default 512)
	logmgr.WithFileBackups(10),                    // max rotated files
	logmgr.WithFileAge(7),                         // max retention days
	logmgr.WithFileRotation(24*time.Hour), // time-based rotation
	logmgr.WithFileCompress(true),                 // gzip rotated files
	logmgr.WithFileMode(0o644),                    // file permission mode
	logmgr.WithFields(log.Timestamp("ts")),        // or AppendFields / WithKeyValues / AppendKeyValues
	logmgr.WithReplacer(replacer),
)
```

- `WithWriter(w)` writes directly to a custom `io.Writer` (e.g., `bytes.Buffer`, `io.Discard`, or `io.MultiWriter`). While a non-nil custom writer is active, `WithOutput` and all `WithFile*` options do not take effect (level, format, fields, and replacer still apply). Clear it with `WithWriter(nil)`, `WithOutput(...)`, or `--log-output`.
- Use `logmgr.Get(name...)` / `logmgr.Lookup(name)` / `logmgr.Scopes()` to inspect or update registered scopes.
- Use `logmgr.Remove(scope, loggers...)` to remove loggers or scopes and close their file outputs; call `logmgr.Close()` on shutdown.

### Output Redirect Notice

When file output is involved, `logmgr` emits a one-time `INFO` notice (`log output redirected to <target>`) regardless of the configured log level:

- Initialized directly with `FileOutput` → written to `stderr`.
- Switched from `stderr` / `stdout` / custom writer to `FileOutput` → written to the previous writer.
- Switched from one log file path to another (e.g. changing `WithFileDir`) → written to the previous file.
- Switched from `FileOutput` back to `stderr` or `stdout` → written to the previous file.
- Switching between `stderr` and `stdout`, changing only file rotation options without changing the path, or switching to a custom `WithWriter` does not emit a notice.

## CLI Flags

Register flags with `logmgr.AddFlags(fs)` and parse before `Init`:

```sh
./app \
  --log-level=info \
  --log-format=json \
  --log-output=file \
  --log-file-dir=/var/log/app \
  --log-file-size=100 \
  --log-file-backups=10 \
  --log-file-age=7 \
  --log-file-rotation=24h \
  --log-file-compress \
  --log-set=db.level=debug \
  --log-set=db.format=text
```

### Precedence

Configuration options are resolved from lowest to highest priority:

```text
Defaults < Init < Register / Scope.Apply < Global Flags (--log-*) < --log-set (global) < --log-set (scope)
```

- Every `Register` inherits `Init` options and overrides only the fields it specifies.
- CLI flags always have the highest priority: even when calling `Scope.Apply(...)` at runtime, any option explicitly set via CLI flags stays pinned to the flag value, while unset options are updated by `Apply`.
- `--log-output` overrides `WithWriter` (clearing the custom writer).

## Performance

```sh
go test -bench=. -benchmem -run='^$' ./logmgr
```

Log a message with a timestamp and a context-extracted `req_id` field:

| Scenario | Time | Objects Allocated |
| :--- | ---: | ---: |
| Disabled level (`p.Debug(...)`) | 5.44 ns/op | **0 allocs/op** |
| Look up a cached logger (`Scope.Logger`) | 15.13 ns/op | **0 allocs/op** |
| Text · `p.Info(...)` | 429.8 ns/op | **0 allocs/op** |
| Text · `p.WithContext(ctx).Info(...)` | 476.6 ns/op | **0 allocs/op** |
| Text · concurrent `bound.Info(...)` | 107.8 ns/op | **0 allocs/op** |
| JSON · `p.Info(...)` | 392.0 ns/op | **0 allocs/op** |
| JSON · `p.WithContext(ctx).Info(...)` | 403.8 ns/op | **0 allocs/op** |
| JSON · concurrent `bound.Info(...)` | 77.99 ns/op | **0 allocs/op** |
