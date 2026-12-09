package log

import "context"

// WithContext returns a lightweight context-bound view of l.
// Passing nil clears the bound context.
func (l *Logger) WithContext(ctx context.Context) ctxView {
	return ctxView{
		logger: l,
		ctx:    ctx,
	}
}

// ctxView 是绑定了请求上下文的轻量值类型视图：
//   - 值拷贝留在栈上（0 堆分配），不克隆 Handler、不修改原 Logger；
//   - 多次调用 WithContext 直接替换 ctx 而不形成包装链；
//   - 各打印方法直接调 v.logger.log，与 Logger 自身方法保持完全一致的调用栈深度。
type ctxView struct {
	logger *Logger
	ctx    context.Context
}

// WithContext replaces the bound context without chaining wrappers.
func (v ctxView) WithContext(ctx context.Context) ctxView {
	v.ctx = ctx
	return v
}

func (v ctxView) Debug(args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelDebug, "", args, nil))
}

func (v ctxView) Debugf(format string, args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelDebug, format, args, nil))
}

func (v ctxView) Debugw(msg string, kvs ...any) {
	errorHandler(v.logger.log(v.ctx, LevelDebug, msg, nil, kvs))
}

func (v ctxView) Info(args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelInfo, "", args, nil))
}

func (v ctxView) Infof(format string, args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelInfo, format, args, nil))
}

func (v ctxView) Infow(msg string, kvs ...any) {
	errorHandler(v.logger.log(v.ctx, LevelInfo, msg, nil, kvs))
}

func (v ctxView) Warn(args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelWarn, "", args, nil))
}

func (v ctxView) Warnf(format string, args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelWarn, format, args, nil))
}

func (v ctxView) Warnw(msg string, kvs ...any) {
	errorHandler(v.logger.log(v.ctx, LevelWarn, msg, nil, kvs))
}

func (v ctxView) Error(args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelError, "", args, nil))
}

func (v ctxView) Errorf(format string, args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelError, format, args, nil))
}

func (v ctxView) Errorw(msg string, kvs ...any) {
	errorHandler(v.logger.log(v.ctx, LevelError, msg, nil, kvs))
}

func (v ctxView) Fatal(args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelFatal, "", args, nil))
	exitFunc(1)
}

func (v ctxView) Fatalf(format string, args ...any) {
	errorHandler(v.logger.log(v.ctx, LevelFatal, format, args, nil))
	exitFunc(1)
}

func (v ctxView) Fatalw(msg string, kvs ...any) {
	errorHandler(v.logger.log(v.ctx, LevelFatal, msg, nil, kvs))
	exitFunc(1)
}
