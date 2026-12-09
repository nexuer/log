package log

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
)

// ErrorHandler is called whenever writing a log record returns an error.
// It must be safe for concurrent use.
var ErrorHandler = func(err error) {
	_, _ = fmt.Fprintf(os.Stderr, "log error: %v\n", err)
}

// DefaultFields returns a fresh slice containing the default timestamp and caller fields.
func DefaultFields() []Field {
	return []Field{
		Timestamp("ts"),
		Caller("caller", 0),
	}
}

var defaultLogger atomic.Pointer[Logger]

func init() {
	SetDefault(New(WithWriter(os.Stderr)).WithFields(DefaultFields()...))
}

// SetDefault sets the package-level default Logger.
func SetDefault(l *Logger) {
	if l == nil {
		return
	}
	defaultLogger.Store(l)
}

// Default returns the package-level default Logger.
func Default() *Logger {
	return defaultLogger.Load()
}

// WithContext binds ctx to the package-level default Logger.
func WithContext(ctx context.Context) ctxView {
	return defaultLogger.Load().WithContext(ctx)
}

// 包级函数直接调用 defaultLogger.Load().log，避免经过 Logger.Info 等再包一层，
// 从而与实例方法保持完全相同的调用栈深度，无需额外补偿 caller skip。
func Debug(args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelDebug, "", args, nil))
}

func Debugf(format string, args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelDebug, format, args, nil))
}

func Debugw(msg string, kvs ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelDebug, msg, nil, kvs))
}

func Info(args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelInfo, "", args, nil))
}

func Infof(format string, args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelInfo, format, args, nil))
}

func Infow(msg string, kvs ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelInfo, msg, nil, kvs))
}

func Warn(args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelWarn, "", args, nil))
}

func Warnf(format string, args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelWarn, format, args, nil))
}

func Warnw(msg string, kvs ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelWarn, msg, nil, kvs))
}

func Error(args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelError, "", args, nil))
}

func Errorf(format string, args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelError, format, args, nil))
}

func Errorw(msg string, kvs ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelError, msg, nil, kvs))
}

func Fatal(args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelFatal, "", args, nil))
	exitFunc(1)
}

func Fatalf(format string, args ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelFatal, format, args, nil))
	exitFunc(1)
}

func Fatalw(msg string, kvs ...any) {
	errorHandler(defaultLogger.Load().log(nil, LevelFatal, msg, nil, kvs))
	exitFunc(1)
}
