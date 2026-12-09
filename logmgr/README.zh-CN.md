# logmgr

[English](./README.md) · [简体中文](./README.zh-CN.md) · [核心 `log` 包](../README.zh-CN.md)

基于 [`github.com/nexuer/log`](../README.zh-CN.md) 的应用级日志管理包，提供分作用域配置、命令行参数覆盖、运行时热更新与文件输出生命周期管理。

---

## 快速开始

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

	// 注册业务作用域（自动继承 Init 配置）
	db := logmgr.Register("db", logmgr.WithLevel(log.LevelWarn))

	// 按名称获取日志对象
	orderLog := logmgr.Logger("order") // 名称："app.order"
	dbLog := db.Logger("mysql")        // 名称："db.mysql"

	orderLog.Info("service ready")
	orderLog.WithContext(context.Background()).Infof("order %d created", 42)
	dbLog.Warn("slow query")

	// 运行时热更新（已获取的所有日志对象立即生效）
	logmgr.Get().Apply(logmgr.WithLevel(log.LevelDebug))
}
```

## 常用配置

```go
logmgr.Init("app",
	logmgr.WithLevel(log.LevelInfo),
	logmgr.WithFormat(logmgr.JSONFormat),          // TextFormat | JSONFormat
	logmgr.WithOutput(logmgr.FileOutput),          // StderrOutput | StdoutOutput | FileOutput
	logmgr.WithFileDir("logs"),                    // 输出路径：<dir>/<name>.log
	logmgr.WithFileSize(100),                      // 单位 MB（默认 512）
	logmgr.WithFileBackups(10),                    // 最多保留旧备份数
	logmgr.WithFileAge(7),                         // 最多保留天数
	logmgr.WithFileRotation(24*time.Hour), // 按时间轮转
	logmgr.WithFileCompress(true),                 // gzip 压缩旧备份
	logmgr.WithFileMode(0o644),                    // 文件权限
	logmgr.WithFields(log.Timestamp("ts")),        // 另有 AppendFields / WithKeyValues / AppendKeyValues
	logmgr.WithReplacer(replacer),
)
```

- `WithWriter(w)` 可指定自定义 `io.Writer`（如单测中的 `bytes.Buffer`、`io.Discard` 或 `io.MultiWriter`）。设置非 `nil` 自定义 writer 后，**`WithOutput` 及所有 `WithFile*` 参数均不生效**（`WithLevel`、`WithFormat`、`WithFields`、`WithReplacer` 仍然生效）；传入 `WithWriter(nil)`、调用 `WithOutput(...)` 或通过 `--log-output` 可切回内置输出。
- 使用 `logmgr.Get(name...)` / `logmgr.Lookup(name)` / `logmgr.Scopes()` 获取或查询已注册的作用域。
- 使用 `logmgr.Remove(scope, loggers...)` 移除指定日志对象或作用域并关闭其文件句柄；进程退出前调用 `logmgr.Close()`。

### 输出重定向提示

涉及文件输出时，`logmgr` 会输出一条一次性 `INFO` 提示（`log output redirected to <target>`），不受当前 `WithLevel` 过滤影响：

- 首次初始化即为 `FileOutput` → 提示输出到 `stderr`。
- 从 `stderr` / `stdout` / 自定义 writer 切换到 `FileOutput` → 提示输出到切换前的 writer。
- 文件路径发生变化（如修改 `WithFileDir`）→ 提示输出到旧文件末尾。
- 从 `FileOutput` 切回 `stderr` 或 `stdout` → 提示输出到旧文件末尾。
- `stderr` 与 `stdout` 之间互切、仅调整文件轮转参数（路径未变）、或切换到自定义 `WithWriter` 时不输出提示。

## 命令行参数

在 `Init` 之前调用 `logmgr.AddFlags(fs)` 并解析：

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

### 参数优先级

配置按从低到高顺序覆盖：

```text
默认值 < Init < Register / Scope.Apply < 全局 Flag（--log-*） < --log-set 全局 < --log-set 作用域
```

- `Register` 注册的作用域会自动继承 `Init` 配置，仅覆盖自身显式传入的选项。
- 命令行参数始终拥有最高优先级：即使运行时调用 `Scope.Apply(...)`，命令行中已显式指定的配置项仍会保持命令行值，未指定的配置项则按 `Apply` 更新。
- `--log-output` 会覆盖代码中的 `WithWriter`（清除自定义 writer 并切回内置输出）。

## 性能测试

```sh
go test -bench=. -benchmem -run='^$' ./logmgr
```

记录一条带时间戳与从 `ctx` 提取 `req_id` 的日志：

| 场景 | 耗时 | 内存分配 |
| :--- | ---: | ---: |
| 禁用级别快速返回（`p.Debug(...)`） | 5.44 ns/op | **0 allocs/op** |
| 获取已缓存的日志对象（`Scope.Logger`） | 15.13 ns/op | **0 allocs/op** |
| Text · `p.Info(...)` | 429.8 ns/op | **0 allocs/op** |
| Text · `p.WithContext(ctx).Info(...)` | 476.6 ns/op | **0 allocs/op** |
| Text · 并发 `bound.Info(...)` | 107.8 ns/op | **0 allocs/op** |
| JSON · `p.Info(...)` | 392.0 ns/op | **0 allocs/op** |
| JSON · `p.WithContext(ctx).Info(...)` | 403.8 ns/op | **0 allocs/op** |
| JSON · 并发 `bound.Info(...)` | 77.99 ns/op | **0 allocs/op** |
