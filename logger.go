package log

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
)

var exitFunc = os.Exit

var pcPool = sync.Pool{
	New: func() any {
		s := make([]uintptr, 64)
		return &s
	},
}

type Option func(l *Logger)

func WithLevel(level Level) Option {
	return func(l *Logger) {
		l.SetLevel(level)
	}
}

func WithWriter(writer io.Writer) Option {
	return func(l *Logger) {
		if writer == nil {
			writer = io.Discard
		}
		l.w = writer
	}
}

func WithHandler(handler Handler) Option {
	return func(l *Logger) {
		l.setHandler(handler)
	}
}

// WithCallerSkip increases the number of stack frames skipped when resolving
// [Caller] and [Stack] fields.
func WithCallerSkip(skip int) Option {
	return func(l *Logger) {
		l.callerSkip += skip
	}
}

// Logger is a concrete, high-performance structured logger.
// It avoids interface dispatch on the hot path and delegates formatting and
// output to its underlying [Handler].
type Logger struct {
	w          io.Writer
	level      atomic.Int32
	handler    Handler
	builtin    *commonHandler
	callerSkip int
}

func New(opts ...Option) *Logger {
	l := &Logger{
		w: os.Stderr,
	}
	l.level.Store(int32(LevelInfo))
	l.setHandler(NewTextHandler(nil))
	for _, opt := range opts {
		opt(l)
	}
	return l
}

func (l *Logger) setHandler(h Handler) {
	l.handler = h
	if bh, ok := h.(builtinHandler); ok {
		l.builtin = bh.common()
	} else {
		l.builtin = nil
	}
}

func (l *Logger) Level() Level {
	return Level(l.level.Load())
}

func (l *Logger) SetLevel(level Level) {
	l.level.Store(int32(level))
}

func (l *Logger) Writer() io.Writer {
	return l.w
}

func (l *Logger) clone() *Logger {
	cp := &Logger{
		w:          l.w,
		handler:    l.handler,
		builtin:    l.builtin,
		callerSkip: l.callerSkip,
	}
	cp.level.Store(l.level.Load())
	return cp
}

func (l *Logger) WithGroup(name string) *Logger {
	if name == "" || l.handler == nil {
		return l
	}
	cp := l.clone()
	cp.setHandler(l.handler.WithGroup(name))
	return cp
}

func (l *Logger) WithFields(fields ...Field) *Logger {
	if len(fields) == 0 || l.handler == nil {
		return l
	}
	cp := l.clone()
	cp.setHandler(l.handler.WithFields(fields...))
	return cp
}

func (l *Logger) With(kvs ...any) *Logger {
	if len(kvs) == 0 || l.handler == nil {
		return l
	}
	cp := l.clone()
	cp.setHandler(l.handler.WithFields(argsToFieldSlice(kvs)...))
	return cp
}

// WithCallerSkip returns a derived Logger with its caller skip adjusted by delta.
func (l *Logger) WithCallerSkip(delta int) *Logger {
	if delta == 0 {
		return l
	}
	cp := l.clone()
	cp.callerSkip += delta
	return cp
}

// Log emits a structured record with ctx for dynamic Valuer evaluation.
func (l *Logger) Log(ctx context.Context, level Level, msg string, kvs ...any) error {
	return l.log(ctx, level, msg, nil, kvs)
}

// Write implements io.Writer by logging p at LevelInfo.
// A single trailing newline (and preceding '\r', if present) is stripped so
// standard library loggers such as log.New(l, "", 0) do not emit escaped
// trailing newlines.
func (l *Logger) Write(p []byte) (int, error) {
	msg := p
	if len(msg) > 0 && msg[len(msg)-1] == '\n' {
		msg = msg[:len(msg)-1]
		if len(msg) > 0 && msg[len(msg)-1] == '\r' {
			msg = msg[:len(msg)-1]
		}
	}
	if err := l.log(nil, LevelInfo, string(msg), nil, nil); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (l *Logger) Debug(args ...any) {
	errorHandler(l.log(nil, LevelDebug, "", args, nil))
}

func (l *Logger) Debugf(format string, args ...any) {
	errorHandler(l.log(nil, LevelDebug, format, args, nil))
}

func (l *Logger) Debugw(msg string, kvs ...any) {
	errorHandler(l.log(nil, LevelDebug, msg, nil, kvs))
}

func (l *Logger) Info(args ...any) {
	errorHandler(l.log(nil, LevelInfo, "", args, nil))
}

func (l *Logger) Infof(format string, args ...any) {
	errorHandler(l.log(nil, LevelInfo, format, args, nil))
}

func (l *Logger) Infow(msg string, kvs ...any) {
	errorHandler(l.log(nil, LevelInfo, msg, nil, kvs))
}

func (l *Logger) Warn(args ...any) {
	errorHandler(l.log(nil, LevelWarn, "", args, nil))
}

func (l *Logger) Warnf(format string, args ...any) {
	errorHandler(l.log(nil, LevelWarn, format, args, nil))
}

func (l *Logger) Warnw(msg string, kvs ...any) {
	errorHandler(l.log(nil, LevelWarn, msg, nil, kvs))
}

func (l *Logger) Error(args ...any) {
	errorHandler(l.log(nil, LevelError, "", args, nil))
}

func (l *Logger) Errorf(format string, args ...any) {
	errorHandler(l.log(nil, LevelError, format, args, nil))
}

func (l *Logger) Errorw(msg string, kvs ...any) {
	errorHandler(l.log(nil, LevelError, msg, nil, kvs))
}

func (l *Logger) Fatal(args ...any) {
	errorHandler(l.log(nil, LevelFatal, "", args, nil))
	exitFunc(1)
}

func (l *Logger) Fatalf(format string, args ...any) {
	errorHandler(l.log(nil, LevelFatal, format, args, nil))
	exitFunc(1)
}

func (l *Logger) Fatalw(msg string, kvs ...any) {
	errorHandler(l.log(nil, LevelFatal, msg, nil, kvs))
	exitFunc(1)
}

// log 是所有日志入口（Logger / WithContext / global / Printer）的唯一私有汇聚点。
// 亮点：
//  1. 配合 //go:noinline 固定自身栈帧，所有公开入口直接调 l.log（不互相嵌套调用），
//     使任意入口到达业务调用点的固定偏移恒为 3，无需通过 context 传递或补偿深度；
//  2. 单次按需采集 PC 窗口：无 Caller/Stack 字段时零开销跳过；单帧 skip=0 走标量 pc0（0 逃逸）；
//     多帧或全栈借用 pcPool 复用 []uintptr，并在返回时丢弃超大容量的异常切片防常驻内存膨胀；
//  3. 内置 Text/JSON Handler 走 l.builtin.handleKVs 直写快路径，跳过中间 Record 构造。
//
//go:noinline
func (l *Logger) log(
	ctx context.Context,
	level Level,
	template string,
	fmtArgs []any,
	kvs []any,
) error {
	if !l.Level().Enabled(level) || l.handler == nil {
		return nil
	}

	// 合并预置字段（WithFields 阶段静态统计）与本次调用 kvs 的调用栈需求。
	var need callsiteNeed
	if l.builtin != nil {
		need = l.builtin.callsite
	}
	if len(kvs) > 0 {
		scanKVsCallsite(kvs, &need)
	}

	var pc0 uintptr
	var pcs []uintptr
	if need.needed() {
		baseSkip := 3 + l.callerSkip
		if baseSkip < 1 {
			baseSkip = 1
		}
		if !need.full && need.frames == 1 {
			var buf [1]uintptr
			if runtime.Callers(baseSkip, buf[:]) > 0 {
				pc0 = buf[0]
			}
		} else {
			bufPtr := pcPool.Get().(*[]uintptr)
			defer putPCPool(bufPtr)
			pcs = capturePooledPCs(bufPtr, baseSkip, need)
			if len(pcs) > 0 {
				pc0 = pcs[0]
			}
		}
	}

	msg := getMessage(template, fmtArgs)
	if l.builtin != nil {
		return l.builtin.handleKVs(ctx, l.w, level, msg, pc0, pcs, kvs)
	}

	r := NewRecord(level, msg)
	if len(pcs) > 0 {
		r.setPCs(pcs)
	} else if pc0 != 0 {
		r.setPC(pc0)
	}
	if len(kvs) > 0 {
		r.Add(kvs...)
	}
	return l.handler.Handle(ctx, l.w, r)
}

func putPCPool(bufPtr *[]uintptr) {
	const maxPooledPCs = 256
	if cap(*bufPtr) <= maxPooledPCs {
		pcPool.Put(bufPtr)
	}
}

func capturePooledPCs(bufPtr *[]uintptr, skip int, need callsiteNeed) []uintptr {
	buf := *bufPtr
	if !need.full {
		if len(buf) < need.frames {
			buf = make([]uintptr, need.frames)
			*bufPtr = buf
		}
		n := runtime.Callers(skip+1, buf[:need.frames])
		return buf[:n]
	}
	for {
		n := runtime.Callers(skip+1, buf)
		if n < len(buf) {
			return buf[:n]
		}
		buf = make([]uintptr, len(buf)*2)
		*bufPtr = buf
	}
}

// scanKVsCallsite 扫描单条日志 kvs 中可能包含的 Caller/Stack 字段需求。
// 由于 callerValue/stackValue 已收敛为未导出，调用栈字段只能以 Field（或 Group Field）
// 形式传入，因此普通 "key", val 键值对直接 i += 2 跳过即可。
func scanKVsCallsite(kvs []any, need *callsiteNeed) {
	for i := 0; i < len(kvs); {
		switch x := kvs[i].(type) {
		case string:
			i += 2
		case Field:
			need.addField(x)
			i++
		default:
			i++
		}
	}
}

// getMessage formats with Sprint, Sprintf, or returns template directly.
func getMessage(template string, fmtArgs []any) string {
	if len(fmtArgs) == 0 {
		return template
	}
	if template != "" {
		return fmt.Sprintf(template, fmtArgs...)
	}
	if len(fmtArgs) == 1 {
		if str, ok := fmtArgs[0].(string); ok {
			return str
		}
	}
	return fmt.Sprint(fmtArgs...)
}

func errorHandler(err error) {
	if err != nil && ErrorHandler != nil {
		ErrorHandler(err)
	}
}
