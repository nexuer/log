package log

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strconv"
)

// FromSlogRecord converts a standard library [slog.Record] into a [Record].
// [slog.Record.Time] is not included automatically; [slog.Record.PC] is
// preserved as the record's callsite PC.
func FromSlogRecord(sr slog.Record) Record {
	r := Record{
		Level:   Level(sr.Level),
		Message: sr.Message,
	}
	r.setPC(sr.PC)
	if n := sr.NumAttrs(); n > len(r.front) {
		r.back = make([]Field, 0, n-len(r.front))
	}
	sr.Attrs(func(a slog.Attr) bool {
		if f := FromSlogAttr(a); !f.Value.isEmptyGroup() {
			if r.nFront < len(r.front) {
				r.front[r.nFront] = f
				r.nFront++
			} else {
				r.back = append(r.back, f)
			}
		}
		return true
	})
	return r
}

// FromSlogAttr converts a [slog.Attr] into a [Field].
func FromSlogAttr(a slog.Attr) Field {
	return Field{
		Key:   a.Key,
		Value: FromSlogValue(a.Value),
	}
}

// FromSlogValue converts a [slog.Value] into a [Value], preserving [slog.LogValuer]
// as [KindLogValuer] so evaluation remains deferred until [Value.Resolve] is called.
func FromSlogValue(sv slog.Value) Value {
	switch sv.Kind() {
	case slog.KindAny:
		return AnyValue(sv.Any())
	case slog.KindBool:
		return BoolValue(sv.Bool())
	case slog.KindDuration:
		return DurationValue(sv.Duration())
	case slog.KindFloat64:
		return Float64Value(sv.Float64())
	case slog.KindInt64:
		return Int64Value(sv.Int64())
	case slog.KindString:
		return StringValue(sv.String())
	case slog.KindTime:
		return TimeValue(sv.Time())
	case slog.KindUint64:
		return Uint64Value(sv.Uint64())
	case slog.KindGroup:
		return slogAttrsToGroupValue(sv.Group())
	case slog.KindLogValuer:
		return logValuerValue(sv.LogValuer())
	default:
		return AnyValue(sv.Any())
	}
}

func slogAttrsToGroupValue(attrs []slog.Attr) Value {
	if len(attrs) == 0 {
		return Value{any: groupptr(nil)}
	}
	fields := make([]Field, 0, len(attrs))
	for _, a := range attrs {
		if f := FromSlogAttr(a); !f.Value.isEmptyGroup() {
			fields = append(fields, f)
		}
	}
	return groupValue(fields)
}

// NewSlogHandler returns a [slog.Handler] backed by a snapshot of logger's
// writer, level, handler, and caller skip. If logger is nil, [Default] is used.
func NewSlogHandler(logger *Logger) slog.Handler {
	if logger == nil {
		logger = Default()
	}
	if logger.builtin != nil {
		return &builtinSlogHandler{
			common:     logger.builtin,
			w:          logger.w,
			level:      logger.Level(),
			callerSkip: logger.callerSkip,
		}
	}
	return &customSlogHandler{
		handler: logger.handler,
		w:       logger.w,
		level:   logger.Level(),
	}
}

type builtinSlogHandler struct {
	common     *commonHandler
	w          io.Writer
	level      Level
	callerSkip int
}

func (h *builtinSlogHandler) Enabled(_ context.Context, level slog.Level) bool {
	return h.level.Enabled(Level(level))
}

//go:noinline
func (h *builtinSlogHandler) Handle(ctx context.Context, sr slog.Record) error {
	if !h.level.Enabled(Level(sr.Level)) {
		return nil
	}

	// 快路径：仅需 skip=0 单帧且无额外 callerSkip 时，直接复用 slog.Record.PC（零额外采栈）；
	// 需要多帧、全栈、或配置了 WithCallerSkip 时，在 Handle 入口按校准深度单次补采。
	need := h.common.callsite
	pc0 := sr.PC
	var pcs []uintptr
	if need.full || need.frames > 1 || (need.frames == 1 && (pc0 == 0 || h.callerSkip != 0)) {
		bufPtr := pcPool.Get().(*[]uintptr)
		defer putPCPool(bufPtr)
		// 跳过层数：capturePooledPCs(1) + runtime.Callers(1) + Handle(1) + slog.Logger.log(1) + slog.Logger.Info(1)，
		// 传给 capturePooledPCs（其内部会 +1）的基准偏移为 4。
		baseSkip := 4 + h.callerSkip
		if baseSkip < 1 {
			baseSkip = 1
		}
		pcs = capturePooledPCs(bufPtr, baseSkip, need)
		if len(pcs) > 0 {
			pc0 = pcs[0]
		}
	}

	return h.common.handleSlogRecord(ctx, h.w, sr, pc0, pcs)
}

func (h *builtinSlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	return &builtinSlogHandler{
		common:     h.common.withFields(slogAttrsToFields(attrs)),
		w:          h.w,
		level:      h.level,
		callerSkip: h.callerSkip,
	}
}

func (h *builtinSlogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &builtinSlogHandler{
		common:     h.common.withGroup(name),
		w:          h.w,
		level:      h.level,
		callerSkip: h.callerSkip,
	}
}

func (h *commonHandler) handleSlogRecord(ctx context.Context, w io.Writer, sr slog.Record, pc0 uintptr, pcs []uintptr) error {
	state := h.newRecordState(ctx, Level(sr.Level), sr.Message, pc0, pcs)
	defer state.free()

	nOpenGroups := h.nOpenGroups
	state.appendPreformattedAttrs(ctx)
	messageAppended := !h.json() || h.nOpenGroups == 0
	if messageAppended {
		state.appendMessage(ctx)
	}

	if sr.NumAttrs() > 0 {
		if state.prefix != nil {
			_, _ = state.prefix.WriteString(h.groupPrefix)
		}
		pos := state.buf.Len()
		state.openGroups()
		nOpenGroups = len(h.groups)
		nonEmpty := false
		sr.Attrs(func(attr slog.Attr) bool {
			if state.appendSlogAttr(ctx, attr) {
				nonEmpty = true
			}
			return true
		})
		if !nonEmpty {
			state.buf.SetLen(pos)
			nOpenGroups = h.nOpenGroups
		}
	}

	state.finishGroups(ctx, nOpenGroups, messageAppended)
	return h.writeRecord(w, &state)
}

type customSlogHandler struct {
	handler Handler
	w       io.Writer
	level   Level
}

func (h *customSlogHandler) Enabled(_ context.Context, level slog.Level) bool {
	return h.level.Enabled(Level(level))
}

func (h *customSlogHandler) Handle(ctx context.Context, sr slog.Record) error {
	if h.handler == nil || !h.level.Enabled(Level(sr.Level)) {
		return nil
	}
	return h.handler.Handle(ctx, h.w, FromSlogRecord(sr))
}

func (h *customSlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 || h.handler == nil {
		return h
	}
	return &customSlogHandler{
		handler: h.handler.WithFields(slogAttrsToFields(attrs)...),
		w:       h.w,
		level:   h.level,
	}
}

func (h *customSlogHandler) WithGroup(name string) slog.Handler {
	if name == "" || h.handler == nil {
		return h
	}
	return &customSlogHandler{
		handler: h.handler.WithGroup(name),
		w:       h.w,
		level:   h.level,
	}
}

func slogAttrsToFields(attrs []slog.Attr) []Field {
	fields := make([]Field, 0, len(attrs))
	for _, a := range attrs {
		if f := FromSlogAttr(a); !f.isEmpty() {
			fields = append(fields, f)
		}
	}
	return fields
}

func (s *handleState) appendSlogAttr(ctx context.Context, attr slog.Attr) bool {
	attr.Value = attr.Value.Resolve()
	if attr.Equal(slog.Attr{}) {
		return false
	}
	if s.h.opts.Replacer != nil && attr.Value.Kind() != slog.KindGroup {
		return s.appendField(ctx, FromSlogAttr(attr), false)
	}

	if attr.Value.Kind() == slog.KindGroup {
		attrs := attr.Value.Group()
		if len(attrs) == 0 {
			return false
		}
		pos := s.buf.Len()
		sep := s.sep
		prefixLen := 0
		if s.prefix != nil {
			prefixLen = len(*s.prefix)
		}
		groupLen := 0
		if s.groups != nil {
			groupLen = len(*s.groups)
		}
		if attr.Key != "" {
			s.openGroup(attr.Key)
		}
		nonEmpty := false
		for _, child := range attrs {
			if s.appendSlogAttr(ctx, child) {
				nonEmpty = true
			}
		}
		if !nonEmpty {
			s.buf.SetLen(pos)
			s.sep = sep
			if s.prefix != nil {
				*s.prefix = (*s.prefix)[:prefixLen]
			}
			if s.groups != nil {
				*s.groups = (*s.groups)[:groupLen]
			}
			return false
		}
		if attr.Key != "" {
			s.closeGroup(attr.Key)
		}
		return true
	}

	s.appendKey(attr.Key)
	s.appendSlogValue(attr.Value)
	return true
}

func (s *handleState) appendSlogValue(value slog.Value) {
	switch value.Kind() {
	case slog.KindString:
		s.appendString(value.String())
	case slog.KindInt64:
		*s.buf = strconv.AppendInt(*s.buf, value.Int64(), 10)
	case slog.KindUint64:
		*s.buf = strconv.AppendUint(*s.buf, value.Uint64(), 10)
	case slog.KindFloat64:
		s.appendValue(Float64Value(value.Float64()), KindFloat64)
	case slog.KindBool:
		*s.buf = strconv.AppendBool(*s.buf, value.Bool())
	case slog.KindDuration:
		if s.h.json() {
			*s.buf = strconv.AppendInt(*s.buf, int64(value.Duration()), 10)
		} else {
			*s.buf = append(*s.buf, value.Duration().String()...)
		}
	case slog.KindTime:
		s.appendTime(TimeValue(value.Time()))
	case slog.KindAny:
		v := AnyValue(value.Any())
		s.appendValue(v, v.Kind())
	default:
		s.appendError(fmt.Errorf("bad slog kind: %s", value.Kind()))
	}
}
