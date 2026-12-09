package logmgr

import (
	"context"
	"sync/atomic"

	"github.com/nexuer/log"
)

// managedLogger holds an atomically swappable *log.Logger already calibrated
// with WithCallerSkip(1) for the Printer / contextView wrapper frame.
type managedLogger struct {
	ptr atomic.Pointer[log.Logger]
}

func (m *managedLogger) load() *log.Logger {
	if m == nil {
		return nil
	}
	return m.ptr.Load()
}

func (m *managedLogger) store(l *log.Logger) {
	m.ptr.Store(l)
}

// Printer is a restricted, value-type logging handle for application code.
// It emits plain and formatted messages and derives a single-use context view
// via [Printer.WithContext], without exposing structured fields, Fatal, or
// configuration mutation.
type Printer struct {
	shared *managedLogger
}

// NewPrinter wraps logger as a [Printer]. If logger is nil, [log.Default] is used.
func NewPrinter(logger *log.Logger) Printer {
	if logger == nil {
		logger = log.Default()
	}
	ml := &managedLogger{}
	ml.store(logger.WithCallerSkip(1))
	return Printer{shared: ml}
}

// IsZero reports whether p is an uninitialized zero-value Printer.
func (p Printer) IsZero() bool {
	return p.shared == nil
}

// WithContext returns a lightweight context-bound view of p.
// The returned view does not expose WithContext, preventing chained derivations,
// while still observing [Scope.Apply] configuration updates.
func (p Printer) WithContext(ctx context.Context) contextView {
	return contextView{shared: p.shared, ctx: ctx}
}

func (p Printer) Debug(args ...any) {
	if l := p.shared.load(); l != nil {
		l.Debug(args...)
	}
}

func (p Printer) Debugf(format string, args ...any) {
	if l := p.shared.load(); l != nil {
		l.Debugf(format, args...)
	}
}

func (p Printer) Info(args ...any) {
	if l := p.shared.load(); l != nil {
		l.Info(args...)
	}
}

func (p Printer) Infof(format string, args ...any) {
	if l := p.shared.load(); l != nil {
		l.Infof(format, args...)
	}
}

func (p Printer) Warn(args ...any) {
	if l := p.shared.load(); l != nil {
		l.Warn(args...)
	}
}

func (p Printer) Warnf(format string, args ...any) {
	if l := p.shared.load(); l != nil {
		l.Warnf(format, args...)
	}
}

func (p Printer) Error(args ...any) {
	if l := p.shared.load(); l != nil {
		l.Error(args...)
	}
}

func (p Printer) Errorf(format string, args ...any) {
	if l := p.shared.load(); l != nil {
		l.Errorf(format, args...)
	}
}

// contextView is a lightweight, stack-allocated view bound to a single request ctx.
// It intentionally omits WithContext so callers derive from the root Printer.
type contextView struct {
	shared *managedLogger
	ctx    context.Context
}

func (v contextView) Debug(args ...any) {
	if l := v.shared.load(); l != nil {
		l.WithContext(v.ctx).Debug(args...)
	}
}

func (v contextView) Debugf(format string, args ...any) {
	if l := v.shared.load(); l != nil {
		l.WithContext(v.ctx).Debugf(format, args...)
	}
}

func (v contextView) Info(args ...any) {
	if l := v.shared.load(); l != nil {
		l.WithContext(v.ctx).Info(args...)
	}
}

func (v contextView) Infof(format string, args ...any) {
	if l := v.shared.load(); l != nil {
		l.WithContext(v.ctx).Infof(format, args...)
	}
}

func (v contextView) Warn(args ...any) {
	if l := v.shared.load(); l != nil {
		l.WithContext(v.ctx).Warn(args...)
	}
}

func (v contextView) Warnf(format string, args ...any) {
	if l := v.shared.load(); l != nil {
		l.WithContext(v.ctx).Warnf(format, args...)
	}
}

func (v contextView) Error(args ...any) {
	if l := v.shared.load(); l != nil {
		l.WithContext(v.ctx).Error(args...)
	}
}

func (v contextView) Errorf(format string, args ...any) {
	if l := v.shared.load(); l != nil {
		l.WithContext(v.ctx).Errorf(format, args...)
	}
}
