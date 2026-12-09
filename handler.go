package log

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nexuer/log/internal/buffer"
)

type Replacer func(ctx context.Context, groups []string, a Field) Field

type HandlerOptions struct {
	// LoggerName identifies the logger. JSON handlers emit it as the built-in
	// logger field; text handlers render it as a [name] prefix.
	LoggerName string

	// Replacer transforms or removes user fields (including those added via
	// WithFields) and the built-in level, msg, and logger fields.
	Replacer Replacer
}

type Handler interface {
	WithFields(fields ...Field) Handler

	WithGroup(name string) Handler

	// Handle formats and writes the log record to w.
	Handle(ctx context.Context, w io.Writer, r Record) error
}

// builtinHandler is an unexported fast-path interface implemented by the
// built-in text and JSON handlers.
type builtinHandler interface {
	common() *commonHandler
}

// callsiteNeed tracks the maximum callsite frames required by fields.
type callsiteNeed struct {
	frames int  // minimum number of PCs needed (0 = none, 1 = pc0 only, >1 = pcs slice)
	full   bool // true if a full stack capture is required
}

func (c callsiteNeed) needed() bool {
	return c.full || c.frames > 0
}

func (c *callsiteNeed) need(n int) {
	if n > c.frames {
		c.frames = n
	}
}

func (c *callsiteNeed) addField(f Field) {
	switch f.Value.Kind() {
	case KindCaller:
		skip, _ := f.Value.caller()
		c.need(skip + 1)
	case KindStack:
		skip, nFrames := f.Value.stackConfig()
		if nFrames <= 0 {
			c.full = true
		} else {
			c.need(skip + nFrames)
		}
	case KindGroup:
		for _, child := range f.Value.group() {
			c.addField(child)
		}
	}
}

// preformattedAttr 表示 WithFields 预编码后的一个片段：
//   - 纯静态字段（含与标准 slog 一致在 WithFields 阶段预编码的 slog.LogValuer）：仅使用 bytes；
//   - KindCaller / KindStack：key 已预编码进 bytes，field.Value 保存配置值，发射时直接追加值；
//   - KindValuer：不提前写 key，把原始 field（及 Text 模式分组前缀）留到发射时走
//     appendFieldValue，确保延迟求值返回空分组时静默丢弃、匿名分组时内联展开。
type preformattedAttr struct {
	bytes  []byte
	field  Field
	prefix string
}

type commonHandler struct {
	// appendJSONMarshal is non-nil if and only if this is a JSONHandler.
	// Using a function pointer set only in NewJSONHandler (rather than a bool)
	// lets the linker dead-code eliminate encoding/json when JSONHandler is unused.
	appendJSONMarshal func(*buffer.Buffer, any) error

	preformattedAttrs []preformattedAttr
	callsite          callsiteNeed
	opts              HandlerOptions
	groupPrefix       string
	groups            []string // all groups started from WithGroup
	nOpenGroups       int
	mu                *sync.Mutex
}

func newCommonHandler(opts *HandlerOptions, jsonMarshal func(*buffer.Buffer, any) error) *commonHandler {
	var o HandlerOptions
	if opts != nil {
		o = *opts
	}
	return &commonHandler{
		appendJSONMarshal: jsonMarshal,
		opts:              o,
		mu:                &sync.Mutex{},
	}
}

func (h *commonHandler) json() bool {
	return h.appendJSONMarshal != nil
}

func (h *commonHandler) clone() *commonHandler {
	return &commonHandler{
		appendJSONMarshal: h.appendJSONMarshal,
		opts:              h.opts,
		preformattedAttrs: slices.Clip(h.preformattedAttrs),
		callsite:          h.callsite,
		groupPrefix:       h.groupPrefix,
		groups:            slices.Clip(h.groups),
		nOpenGroups:       h.nOpenGroups,
		mu:                h.mu, // mutex shared among all clones of this handler
	}
}

func (h *commonHandler) lastPreformattedByte() byte {
	for i := len(h.preformattedAttrs) - 1; i >= 0; i-- {
		bs := h.preformattedAttrs[i].bytes
		if len(bs) > 0 {
			return bs[len(bs)-1]
		}
	}
	return 0
}

func (h *commonHandler) withFields(as []Field) *commonHandler {
	if countEmptyGroups(as) == len(as) {
		return h
	}
	h2 := h.clone()
	var buf buffer.Buffer
	state := h2.newHandleState(&buf, false, h.attrSep())
	defer state.free()
	if !h2.json() {
		_, _ = state.prefix.WriteString(h.groupPrefix)
	}
	if len(h2.preformattedAttrs) > 0 {
		state.sep = h.attrSep()
		if h2.json() && h2.lastPreformattedByte() == '{' {
			state.sep = ""
		}
	}
	state.openGroups()
	if state.appendFields(nil, as, true, false) {
		if !h2.json() {
			h2.groupPrefix = state.prefix.String()
		}
		h2.nOpenGroups = len(h2.groups)
	}
	return h2
}

func (h *commonHandler) withGroup(name string) *commonHandler {
	if name == "" {
		return h
	}
	h2 := h.clone()
	h2.groups = append(h2.groups, name)
	return h2
}

// attrSep returns the separator between attributes.
func (h *commonHandler) attrSep() string {
	if h.json() {
		return ","
	}
	return " "
}

// handleState holds state for a single call to commonHandler.handle.
type handleState struct {
	h       *commonHandler
	buf     *buffer.Buffer
	freeBuf bool           // should buf be freed?
	sep     string         // separator to write before next key
	prefix  *buffer.Buffer // for text: key prefix
	groups  *[]string      // pool-allocated slice of active groups, for Replacer
	message Field          // replaced built-in message, emitted after accumulated fields
	pc0     uintptr        // single-frame fast path (skip == 0)
	pcs     []uintptr      // multi-frame PC window (pcs[0] is skip == 0)
}

var groupPool = sync.Pool{New: func() any {
	s := make([]string, 0, 10)
	return &s
}}

func (h *commonHandler) newHandleState(buf *buffer.Buffer, freeBuf bool, sep string) handleState {
	s := handleState{
		h:       h,
		buf:     buf,
		freeBuf: freeBuf,
		sep:     sep,
	}
	// prefix 仅用于 Text 模式的分组键拼接（如 "req.id="），JSON 模式不借用，省掉每次日志的池操作。
	if !h.json() {
		s.prefix = buffer.New()
	}
	if h.opts.Replacer != nil {
		s.groups = groupPool.Get().(*[]string)
		*s.groups = append(*s.groups, h.groups[:h.nOpenGroups]...)
	}
	return s
}

func (s *handleState) free() {
	if s.freeBuf {
		s.buf.Free()
	}
	if gs := s.groups; gs != nil {
		*gs = (*gs)[:0]
		groupPool.Put(gs)
	}
	if s.prefix != nil {
		s.prefix.Free()
	}
}

func (s *handleState) callerPC(skip int) uintptr {
	if len(s.pcs) > 0 {
		if skip >= 0 && skip < len(s.pcs) {
			return s.pcs[skip]
		}
		return 0
	}
	if skip == 0 {
		return s.pc0
	}
	return 0
}

func (s *handleState) openGroups() {
	for _, name := range s.h.groups[s.h.nOpenGroups:] {
		s.openGroup(name)
	}
}

// Separator for group names and keys.
const keyComponentSep = '.'

func (s *handleState) openGroup(name string) {
	if s.h.json() {
		s.appendKey(name)
		_ = s.buf.WriteByte('{')
		s.sep = ""
	} else {
		_, _ = s.prefix.WriteString(name)
		_ = s.prefix.WriteByte(keyComponentSep)
	}
	if s.groups != nil {
		*s.groups = append(*s.groups, name)
	}
}

func (s *handleState) closeGroup(name string) {
	if s.h.json() {
		_ = s.buf.WriteByte('}')
	} else {
		(*s.prefix) = (*s.prefix)[:len(*s.prefix)-len(name)-1 /* for keyComponentSep */]
	}
	s.sep = s.h.attrSep()
	if s.groups != nil {
		*s.groups = (*s.groups)[:len(*s.groups)-1]
	}
}

func (s *handleState) appendFields(ctx context.Context, fields []Field, isPreformat bool, isGroup bool) bool {
	nonEmpty := false
	for _, field := range fields {
		if s.appendField(ctx, field, isPreformat) {
			nonEmpty = true
		}
	}
	if isPreformat && !isGroup && nonEmpty && s.buf.Len() > 0 {
		s.h.preformattedAttrs = append(s.h.preformattedAttrs, preformattedAttr{
			bytes: *s.buf,
		})
	}
	return nonEmpty
}

func (s *handleState) appendField(ctx context.Context, field Field, isPreformat bool) bool {
	if rep := s.h.opts.Replacer; rep != nil && field.Value.Kind() != KindGroup {
		var gs []string
		if s.groups != nil {
			gs = *s.groups
		}
		field = rep(ctx, gs, field)
	}
	return s.appendFieldValue(ctx, field, isPreformat)
}

// appendFieldValue appends a field after any replacement has been applied.
func (s *handleState) appendFieldValue(ctx context.Context, field Field, isPreformat bool) bool {
	if field.isEmpty() {
		return false
	}

	if isPreformat {
		switch field.Value.Kind() {
		case KindCaller, KindStack:
			// Caller/Stack 必然产出非空标量值，可安全预编码 key 并统计调用栈需求。
			s.h.callsite.addField(field)
			s.appendKey(field.Key)
			s.h.preformattedAttrs = append(s.h.preformattedAttrs, preformattedAttr{
				bytes: *s.buf,
				field: Field{Value: field.Value},
			})
			*s.buf = nil
			return true
		case KindValuer:
			// Valuer 求值结果可能是空分组或匿名分组，不能提前写入 key；
			// 将前置静态字节与字段本身一起延后到打印时由 appendFieldValue 统一处理。
			// （注：slog.LogValuer 不带 ctx，与标准库 log/slog 一致在 WithFields 阶段直接预编码。）
			var prefix string
			if s.prefix != nil {
				prefix = s.prefix.String()
			}
			s.h.preformattedAttrs = append(s.h.preformattedAttrs, preformattedAttr{
				bytes:  *s.buf,
				field:  field,
				prefix: prefix,
			})
			*s.buf = nil
			s.sep = s.h.attrSep()
			return true
		}
	}

	v := field.Value.Resolve(ctx)
	k := v.Kind()

	if k == KindGroup {
		fs := v.group()
		if len(fs) == 0 {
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

		// Inline a group with an empty key.
		if field.Key != "" {
			s.openGroup(field.Key)
		}

		if !s.appendFields(ctx, fs, isPreformat, true) {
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

		if field.Key != "" {
			s.closeGroup(field.Key)
		}
	} else {
		s.appendKey(field.Key)
		s.appendValue(v, k)
	}

	return true
}

func (s *handleState) appendKey(key string) {
	_, _ = s.buf.WriteString(s.sep)
	if s.prefix != nil && len(*s.prefix) > 0 {
		s.appendTwoStrings(bytesToString(*s.prefix), key)
	} else {
		s.appendString(key)
	}
	if s.h.json() {
		_ = s.buf.WriteByte(':')
	} else {
		_ = s.buf.WriteByte('=')
	}
	s.sep = s.h.attrSep()
}

func (s *handleState) appendString(str string) {
	if s.h.json() {
		_ = s.buf.WriteByte('"')
		*s.buf = appendEscapedJSONString(*s.buf, str)
		_ = s.buf.WriteByte('"')
	} else {
		if needsQuoting(str) {
			*s.buf = strconv.AppendQuote(*s.buf, str)
		} else {
			_, _ = s.buf.WriteString(str)
		}
	}
}

func needsQuoting(s string) bool {
	if len(s) == 0 {
		return true
	}
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if b != '\\' && (b == ' ' || b == '=' || !safeSet[b]) {
				return true
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError || unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return true
		}
		i += size
	}
	return false
}

func (s *handleState) appendTime(v Value) {
	t, layout := v.timestamp()
	if layout == time.RFC3339 || layout == time.RFC3339Nano {
		if s.h.json() {
			_ = s.buf.WriteByte('"')
			*s.buf = t.AppendFormat(*s.buf, layout)
			_ = s.buf.WriteByte('"')
		} else {
			*s.buf = t.AppendFormat(*s.buf, layout)
		}
		return
	}
	var tmp [64]byte
	s.appendString(bytesToString(t.AppendFormat(tmp[:0], layout)))
}

func (s *handleState) appendCaller(v Value) {
	skip, _ := v.caller()
	pc := s.callerPC(skip)
	if s.h.json() {
		_ = s.buf.WriteByte('"')
		*s.buf = v.appendCaller(*s.buf, pc)
		_ = s.buf.WriteByte('"')
	} else {
		*s.buf = v.appendCaller(*s.buf, pc)
	}
}

func (s *handleState) appendStack(v Value) {
	skip, nFrames := v.stackConfig()
	if !s.h.json() {
		// Text 模式下不加双引号、不转义，直接换行原样输出，便于终端阅读与 IDE 跳转。
		_ = s.buf.WriteByte('\n')
		if len(s.pcs) > 0 {
			*s.buf = appendStackFromPCs(*s.buf, s.pcs, skip, nFrames)
		} else {
			*s.buf = appendStack(*s.buf, skip+1, nFrames)
		}
		return
	}
	tmp := buffer.New()
	defer tmp.Free()
	if len(s.pcs) > 0 {
		*tmp = appendStackFromPCs(*tmp, s.pcs, skip, nFrames)
	} else {
		*tmp = appendStack(*tmp, skip+1, nFrames)
	}
	s.appendString(bytesToString(*tmp))
}

func (s *handleState) appendTwoStrings(x, y string) {
	buf := *s.buf
	switch {
	case s.h.json():
		_ = buf.WriteByte('"')
		buf = appendEscapedJSONString(buf, x)
		buf = appendEscapedJSONString(buf, y)
		_ = buf.WriteByte('"')
	case !needsQuoting(x) && !needsQuoting(y):
		_, _ = buf.WriteString(x)
		_, _ = buf.WriteString(y)
	default:
		buf = strconv.AppendQuote(buf, x+y)
	}
	*s.buf = buf
}

// appendValue 仅对可能触发用户代码 panic 的 KindAny/KindError 启用 recover 保护，
// 避免在 String/Int/Bool/Time 等纯标量热路径上重复注册 defer。
func (s *handleState) appendValue(v Value, k Kind) {
	if k == KindAny || k == KindError {
		s.appendUserValue(v, k)
		return
	}
	var err error
	if s.h.json() {
		err = appendJSONValue(s, v, k)
	} else {
		err = appendTextValue(s, v, k)
	}
	if err != nil {
		s.appendError(err)
	}
}

func (s *handleState) appendUserValue(v Value, k Kind) {
	defer func() {
		if r := recover(); r != nil {
			if rv := reflect.ValueOf(v.any); rv.Kind() == reflect.Pointer && rv.IsNil() {
				s.appendString("<nil>")
				return
			}
			s.appendString(fmt.Sprintf("!PANIC: %v", r))
		}
	}()

	var err error
	if s.h.json() {
		err = appendJSONValue(s, v, k)
	} else {
		err = appendTextValue(s, v, k)
	}
	if err != nil {
		s.appendError(err)
	}
}

func (s *handleState) appendError(err error) {
	s.appendString(fmt.Sprintf("!ERROR:%v", err))
}

func (s *handleState) appendPreformattedAttrs(ctx context.Context) {
	if len(s.h.preformattedAttrs) == 0 {
		return
	}
	for _, attr := range s.h.preformattedAttrs {
		if len(attr.bytes) > 0 {
			bs := attr.bytes
			// 若前一个延迟 Valuer 求值为空分组被静默丢弃，当前静态段开头可能残留多余分隔符：
			// JSON 在 '{' 后跳过前导 ','，Text 在 ' ' 后跳过重复空格。
			if s.buf.Len() > 0 {
				last := (*s.buf)[s.buf.Len()-1]
				if s.h.json() && last == '{' && bs[0] == ',' {
					bs = bs[1:]
				} else if !s.h.json() && last == ' ' && bs[0] == ' ' {
					bs = bs[1:]
				}
			}
			_, _ = s.buf.Write(bs)
			if s.h.json() && len(bs) > 0 && bs[len(bs)-1] == '{' {
				s.sep = ""
			} else {
				s.sep = s.h.attrSep()
			}
		}
		if attr.field.Value.any != nil {
			k := attr.field.Value.Kind()
			if k == KindCaller || k == KindStack {
				s.appendValue(attr.field.Value, k)
				s.sep = s.h.attrSep()
			} else if attr.prefix != "" {
				origLen := s.prefix.Len()
				_, _ = s.prefix.WriteString(attr.prefix)
				s.appendFieldValue(ctx, attr.field, false)
				s.prefix.SetLen(origLen)
			} else {
				s.appendFieldValue(ctx, attr.field, false)
			}
		}
	}
	if s.h.json() && s.buf.Len() > 0 && (*s.buf)[s.buf.Len()-1] == '{' {
		s.sep = ""
	} else {
		s.sep = s.h.attrSep()
	}
}

func (s *handleState) appendMessage(ctx context.Context) {
	if s.message.isEmpty() {
		return
	}
	groups := s.groups
	s.groups = nil
	s.appendFieldValue(ctx, s.message, false)
	s.groups = groups
	s.message = Field{}
}

func (h *commonHandler) replaceBuiltIn(ctx context.Context, field Field) Field {
	if h.opts.Replacer == nil {
		return field
	}
	return h.opts.Replacer(ctx, nil, field)
}

func (h *commonHandler) newRecordState(ctx context.Context, level Level, msg string, pc0 uintptr, pcs []uintptr) handleState {
	state := h.newHandleState(buffer.New(), true, "")
	state.pc0 = pc0
	state.pcs = pcs

	if h.json() {
		_ = state.buf.WriteByte('{')
	}

	stateGroups := state.groups
	state.groups = nil // Built-in fields are always outside user groups.

	// LoggerName
	if h.opts.LoggerName != "" {
		nameField := h.replaceBuiltIn(ctx, String(NameKey, h.opts.LoggerName))
		if !h.json() && nameField.Key == NameKey && nameField.Value.Kind() == KindString {
			_, _ = state.buf.WriteString("[")
			_, _ = state.buf.WriteString(nameField.Value.str())
			_, _ = state.buf.WriteString("] ")
		} else if !nameField.isEmpty() {
			state.appendFieldValue(ctx, nameField, false)
		}
	}

	// Level
	if h.opts.Replacer == nil {
		if h.json() {
			state.appendKey(LevelKey)
			_ = state.buf.WriteByte('"')
			*state.buf = level.appendTo(*state.buf)
			_ = state.buf.WriteByte('"')
		} else {
			_, _ = state.buf.WriteString(state.sep)
			*state.buf = level.appendTo(*state.buf)
			state.sep = h.attrSep()
		}
	} else {
		levelField := h.replaceBuiltIn(ctx, String(LevelKey, level.String()))
		if !levelField.isEmpty() {
			if !h.json() && levelField.Key == LevelKey {
				_, _ = state.buf.WriteString(state.sep)
				v := levelField.Value.Resolve(ctx)
				state.appendValue(v, v.Kind())
				state.sep = h.attrSep()
			} else {
				state.appendFieldValue(ctx, levelField, false)
			}
		}
	}

	// Message (emitted after preformatted fields)
	if msg != "" {
		state.message = h.replaceBuiltIn(ctx, String(MessageKey, msg))
	}

	state.groups = stateGroups
	return state
}

func (s *handleState) finishGroups(ctx context.Context, nOpenGroups int, messageAppended bool) {
	if s.h.json() {
		for range s.h.groups[:nOpenGroups] {
			_ = s.buf.WriteByte('}')
		}
		if !messageAppended {
			s.appendMessage(ctx)
		}
		_ = s.buf.WriteByte('}')
	}
}

func (h *commonHandler) writeRecord(w io.Writer, state *handleState) error {
	_ = state.buf.WriteByte('\n')

	if w == nil || w == io.Discard {
		return nil
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	n, err := w.Write(*state.buf)
	if err == nil && n != len(*state.buf) {
		return io.ErrShortWrite
	}
	return err
}

func (h *commonHandler) handle(ctx context.Context, w io.Writer, r Record) error {
	state := h.newRecordState(ctx, r.Level, r.Message, r.pc0, r.pcs)
	defer state.free()

	nOpenGroups := h.nOpenGroups
	state.appendPreformattedAttrs(ctx)
	messageAppended := !h.json() || h.nOpenGroups == 0
	if messageAppended {
		state.appendMessage(ctx)
	}

	if r.NumFields() > 0 {
		if state.prefix != nil {
			_, _ = state.prefix.WriteString(h.groupPrefix)
		}
		pos := state.buf.Len()
		state.openGroups()
		nOpenGroups = len(h.groups)

		nonEmpty := false
		r.Fields(func(f Field) bool {
			if state.appendField(ctx, f, false) {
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

// handleKVs is the built-in fast path that encodes kvs directly without
// constructing an intermediate Record.
func (h *commonHandler) handleKVs(ctx context.Context, w io.Writer, level Level, msg string, pc0 uintptr, pcs []uintptr, kvs []any) error {
	state := h.newRecordState(ctx, level, msg, pc0, pcs)
	defer state.free()

	nOpenGroups := h.nOpenGroups
	state.appendPreformattedAttrs(ctx)
	messageAppended := !h.json() || h.nOpenGroups == 0
	if messageAppended {
		state.appendMessage(ctx)
	}

	if len(kvs) > 0 {
		if state.prefix != nil {
			_, _ = state.prefix.WriteString(h.groupPrefix)
		}
		pos := state.buf.Len()
		state.openGroups()
		nOpenGroups = len(h.groups)

		nonEmpty := false
		var f Field
		for len(kvs) > 0 {
			if attr, ok := kvs[0].(slog.Attr); ok {
				kvs = kvs[1:]
				if state.appendSlogAttr(ctx, attr) {
					nonEmpty = true
				}
				continue
			}
			f, kvs = argsToField(kvs)
			if state.appendField(ctx, f, false) {
				nonEmpty = true
			}
		}
		if !nonEmpty {
			state.buf.SetLen(pos)
			nOpenGroups = h.nOpenGroups
		}
	}

	state.finishGroups(ctx, nOpenGroups, messageAppended)
	return h.writeRecord(w, &state)
}
