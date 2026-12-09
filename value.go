package log

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"
)

var defaultTimeFormat atomic.Pointer[string]

func init() {
	SetDefaultTimeFormat(time.RFC3339)
}

// SetDefaultTimeFormat 设置全局默认时间格式（线程安全）。
// 如果传入空字符串，则重置为 time.RFC3339。
func SetDefaultTimeFormat(layout string) {
	if layout == "" {
		layout = time.RFC3339
	}
	defaultTimeFormat.Store(&layout)
}

// DefaultTimeFormat 获取当前全局默认时间格式。
func DefaultTimeFormat() string {
	return *defaultTimeFormat.Load()
}

// Reference: https://github.com/golang/go/blob/master/src/log/slog/value.go

// A Value can represent any Go value, but unlike type any,
// it can represent most small values without an allocation.
// The zero Value corresponds to nil.
type Value struct {
	_ [0]func() // disallow ==
	// num holds the value for Kinds Int64, Uint64, Float64, Bool and Duration,
	// the string length for KindString, and nanoseconds since the epoch for KindTime.
	num uint64
	// If any is of type Kind, then the value is in num as described above.
	// If any is of type *time.Location, then the Kind is Time and time.Time value
	// can be constructed from the Unix nanos in num and the location (monotonic time
	// is not preserved).
	// If any is of type stringptr, then the Kind is String and the string value
	// consists of the length in num and the pointer in any.
	// Otherwise, the Kind is Any and any is the value.
	// (This implies that Attrs cannot store values of type Kind, *time.Location
	// or stringptr.)
	any any
}

type (
	stringptr *byte  // used in Value.any when the Value is a string
	groupptr  *Field // used in Value.any when the Value is a []Attr
)

// Kind is the kind of a [Value].
type Kind int

// KindAny is 0 so that a zero Value represents nil.

const (
	KindAny       Kind = Kind(slog.KindAny)
	KindBool           = Kind(slog.KindBool)
	KindDuration       = Kind(slog.KindDuration)
	KindFloat64        = Kind(slog.KindFloat64)
	KindInt64          = Kind(slog.KindInt64)
	KindString         = Kind(slog.KindString)
	KindTime           = Kind(slog.KindTime)
	KindUint64         = Kind(slog.KindUint64)
	KindGroup          = Kind(slog.KindGroup)
	KindLogValuer      = Kind(slog.KindLogValuer)
)

// 自定义扩展 Kind：从 32 开始，为标准库未来新增枚举预留 10~31 空间

const (
	KindValuer Kind = iota + 32 // 32
	KindCaller
	KindStack
	KindError
)

func (k Kind) String() string {
	switch k {
	case KindAny:
		return "Any"
	case KindBool:
		return "Bool"
	case KindDuration:
		return "Duration"
	case KindFloat64:
		return "Float64"
	case KindInt64:
		return "Int64"
	case KindString:
		return "String"
	case KindTime:
		return "Time"
	case KindUint64:
		return "Uint64"
	case KindGroup:
		return "Group"
	case KindLogValuer:
		return "LogValuer"
	case KindValuer:
		return "Valuer"
	case KindCaller:
		return "Caller"
	case KindStack:
		return "Stack"
	case KindError:
		return "Error"
	default:
		return "<unknown log.Kind>"
	}
}

// Unexported version of Kind, just so we can store Kinds in Values.
// (No user-provided value has this type.)
type kind Kind

// Kind returns v's Kind.
func (v Value) Kind() Kind {
	switch x := v.any.(type) {
	case Kind:
		return x
	case stringptr:
		return KindString
	case *timestamp, timeTime:
		return KindTime
	case groupptr:
		return KindGroup
	case Valuer:
		return KindValuer
	case slog.LogValuer:
		return KindLogValuer
	case error:
		return KindError
	case kind: // a kind is just a wrapper for a Kind
		return KindAny
	default:
		return KindAny
	}
}

//////////////// Constructors

// StringValue returns a new [Value] for a string.
func StringValue(value string) Value {
	return Value{num: uint64(len(value)), any: stringptr(unsafe.StringData(value))}
}

// IntValue returns a [Value] for an int.
func IntValue(v int) Value {
	return Int64Value(int64(v))
}

// Int64Value returns a [Value] for an int64.
func Int64Value(v int64) Value {
	return Value{num: uint64(v), any: KindInt64}
}

// Uint64Value returns a [Value] for a uint64.
func Uint64Value(v uint64) Value {
	return Value{num: v, any: KindUint64}
}

// Float64Value returns a [Value] for a floating-point number.
func Float64Value(v float64) Value {
	return Value{num: math.Float64bits(v), any: KindFloat64}
}

// BoolValue returns a [Value] for a bool.
func BoolValue(v bool) Value {
	u := uint64(0)
	if v {
		u = 1
	}
	return Value{num: u, any: KindBool}
}

// ErrorValue returns a [Value] for an error, preserving [KindError] even when err is nil.
func ErrorValue(err error) Value {
	if err == nil {
		return Value{any: KindError}
	}
	return Value{any: err}
}

type (
	// use point for zero
	timestamp struct {
		layout   string
		location *time.Location
	}

	// timeTime is for zero times with custom layout or times where UnixNano is undefined.
	timeTime struct {
		t      time.Time
		layout string
	}
)

var (
	// 全局单例：0 次堆分配
	localTimestamp = &timestamp{location: time.Local}
	utcTimestamp   = &timestamp{location: time.UTC}
)

// TimeValue returns a [Value] for a [time.Time] using the handler's default time format.
// It discards the monotonic portion.
func TimeValue(v time.Time) Value {
	return timeValue(v, "")
}

// FormatTimeValue returns a [Value] for a [time.Time] formatted with the given layout.
// It discards the monotonic portion.
func FormatTimeValue(v time.Time, layout string) Value {
	return timeValue(v, layout)
}

func timeValue(v time.Time, layout string) Value {
	if v.IsZero() {
		if layout == "" {
			// UnixNano on the zero time is undefined, so represent the zero time
			// with a typed nil *timestamp instead (0 alloc).
			return Value{any: (*timestamp)(nil)}
		}
		return Value{any: timeTime{layout: layout}}
	}
	nsec := v.UnixNano()
	t := time.Unix(0, nsec)
	if v.Equal(t) {
		return Value{
			num: uint64(nsec),
			any: getTimestamp(v.Location(), layout),
		}
	}
	// Fall back to the general form.
	// Strip the monotonic portion to match the other representation.
	return Value{any: timeTime{t: v.Round(0), layout: layout}}
}

func getTimestamp(loc *time.Location, layout string) *timestamp {
	if layout == "" {
		switch loc {
		case time.Local:
			return localTimestamp
		case time.UTC:
			return utcTimestamp
		}
	}
	// 慢路径：自定义 layout 或冷门时区
	return &timestamp{
		layout:   layout,
		location: loc,
	}
}

// DurationValue returns a [Value] for a [time.Duration].
func DurationValue(v time.Duration) Value {
	return Value{num: uint64(v.Nanoseconds()), any: KindDuration}
}

// GroupValue returns a new [Value] for a list of Fields.
// The caller must not subsequently mutate the argument slice.
func GroupValue(as ...Field) Value {
	//Remove empty groups.
	//It is simpler overall to do this at construction than
	//to check each Group recursively for emptiness.
	if n := countEmptyGroups(as); n > 0 {
		as2 := make([]Field, 0, len(as)-n)
		for _, a := range as {
			if !a.Value.isEmptyGroup() {
				as2 = append(as2, a)
			}
		}
		as = as2
	}
	return groupValue(as)
}

func groupValue(as []Field) Value {
	return Value{num: uint64(len(as)), any: groupptr(unsafe.SliceData(as))}
}

// countEmptyGroups returns the number of empty group values in its argument.
func countEmptyGroups(as []Field) int {
	n := 0
	for _, a := range as {
		if a.Value.isEmptyGroup() {
			n++
		}
	}
	return n
}

func AnyValue(v any) Value {
	switch v := v.(type) {
	case string:
		return StringValue(v)
	case int:
		return Int64Value(int64(v))
	case uint:
		return Uint64Value(uint64(v))
	case int64:
		return Int64Value(v)
	case uint64:
		return Uint64Value(v)
	case bool:
		return BoolValue(v)
	case time.Duration:
		return DurationValue(v)
	case time.Time:
		return TimeValue(v)
	case uint8:
		return Uint64Value(uint64(v))
	case uint16:
		return Uint64Value(uint64(v))
	case uint32:
		return Uint64Value(uint64(v))
	case uintptr:
		return Uint64Value(uint64(v))
	case int8:
		return Int64Value(int64(v))
	case int16:
		return Int64Value(int64(v))
	case int32:
		return Int64Value(int64(v))
	case float64:
		return Float64Value(v)
	case float32:
		return Float64Value(float64(v))
	case error:
		return ErrorValue(v)
	case []Field:
		return GroupValue(v...)
	case Value:
		return v
	case []slog.Attr:
		return slogAttrsToGroupValue(v)
	case slog.Attr:
		return GroupValue(FromSlogAttr(v))
	case slog.Value:
		return FromSlogValue(v)
	case Kind:
		return Value{any: kind(v)}
	default:
		return Value{any: v}
	}
}

//////////////// Accessors

// Any returns v's value as an any.

// Any returns v's value as an any.
func (v Value) Any() any {
	switch v.Kind() {
	case KindAny:
		if k, ok := v.any.(kind); ok {
			return Kind(k)
		}
		return v.any
	case KindLogValuer, KindValuer:
		return v.any
	case KindError:
		return v.error()
	case KindGroup:
		return v.group()
	case KindInt64:
		return int64(v.num)
	case KindUint64:
		return v.num
	case KindFloat64:
		return v.float()
	case KindString:
		return v.str()
	case KindBool:
		return v.bool()
	case KindDuration:
		return v.duration()
	case KindTime:
		return v.time()
	case KindCaller:
		return v.Caller(0)
	case KindStack:
		return v.Stack()
	default:
		panic(fmt.Sprintf("bad kind: %s", v.Kind()))
	}
}

// String returns Value's value as a string, formatted like [fmt.Sprint]. Unlike
// the methods Int64, Float64, and so on, which panic if v is of the
// wrong kind, String never panics.
func (v Value) String() string {
	if sp, ok := v.any.(stringptr); ok {
		return unsafe.String(sp, v.num)
	}
	var buf []byte
	return string(v.append(buf))
}

func (v Value) str() string {
	return unsafe.String(v.any.(stringptr), v.num)
}

// Int64 returns v's value as an int64. It panics
// if v is not a signed integer.
func (v Value) Int64() int64 {
	if g, w := v.Kind(), KindInt64; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}
	return int64(v.num)
}

// Uint64 returns v's value as a uint64. It panics
// if v is not an unsigned integer.
func (v Value) Uint64() uint64 {
	if g, w := v.Kind(), KindUint64; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}
	return v.num
}

// Bool returns v's value as a bool. It panics
// if v is not a bool.
func (v Value) Bool() bool {
	if g, w := v.Kind(), KindBool; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}
	return v.bool()
}

func (v Value) bool() bool {
	return v.num == 1
}

// Duration returns v's value as a [time.Duration]. It panics
// if v is not a time.Duration.
func (v Value) Duration() time.Duration {
	if g, w := v.Kind(), KindDuration; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}

	return v.duration()
}

func (v Value) duration() time.Duration {
	return time.Duration(int64(v.num))
}

// Float64 returns v's value as a float64. It panics
// if v is not a float64.
func (v Value) Float64() float64 {
	if g, w := v.Kind(), KindFloat64; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}

	return v.float()
}

func (v Value) float() float64 {
	return math.Float64frombits(v.num)
}

// Time returns v's value as a [time.Time]. It panics
// if v is not a time.Time.
func (v Value) Time() time.Time {
	if g, w := v.Kind(), KindTime; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}
	return v.time()
}

// FormatTime returns v's value as a [time.Time] and its associated layout string.
// It panics if v is not a time.Time.
func (v Value) FormatTime() (time.Time, string) {
	if g, w := v.Kind(), KindTime; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}
	return v.timestamp()
}

func (v Value) time() time.Time {
	t, _ := v.timestamp()
	return t
}

// See TimeValue to understand how times are represented.
func (v Value) timestamp() (time.Time, string) {
	var t time.Time
	var layout string
	switch a := v.any.(type) {
	case *timestamp:
		if a != nil {
			t = time.Unix(0, int64(v.num)).In(a.location)
			layout = a.layout
		}
	case timeTime:
		t = a.t
		layout = a.layout
	default:
		panic(fmt.Sprintf("bad time type %T", v.any))
	}
	if layout == "" {
		layout = DefaultTimeFormat()
	}
	return t, layout
}

// LogValuer returns v's value as a LogValuer. It panics
// if v is not a LogValuer.
func (v Value) LogValuer() slog.LogValuer {
	return v.any.(slog.LogValuer)
}

// Valuer returns v's value as a Valuer. It panics
// if v is not a Valuer.
func (v Value) Valuer() Valuer {
	return v.any.(Valuer)
}

// Group returns v's value as a []Field.
// It panics if v's [Kind] is not [KindGroup].
func (v Value) Group() []Field {
	if sp, ok := v.any.(groupptr); ok {
		return unsafe.Slice((*Field)(sp), v.num)
	}
	panic("Group: bad kind")
}

func (v Value) group() []Field {
	return unsafe.Slice((*Field)(v.any.(groupptr)), v.num)
}

// Error returns v's value as an error. It panics if v is not an error.
func (v Value) Error() error {
	if g, w := v.Kind(), KindError; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}
	return v.error()
}

func (v Value) error() error {
	err, _ := v.any.(error)
	return err
}

//////////////// Other

// Equal reports whether v and w represent the same Go value.
func (v Value) Equal(w Value) bool {
	k1 := v.Kind()
	k2 := w.Kind()
	if k1 != k2 {
		return false
	}
	switch k1 {
	case KindInt64, KindUint64, KindBool, KindDuration, KindCaller, KindStack:
		return v.num == w.num
	case KindString:
		return v.str() == w.str()
	case KindFloat64:
		return v.float() == w.float()
	case KindTime:
		return v.time().Equal(w.time())
	case KindAny, KindLogValuer, KindValuer:
		return v.any == w.any // may panic if non-comparable
	case KindError:
		return v.error() == w.error()
	case KindGroup:
		return slices.EqualFunc(v.group(), w.group(), Field.Equal)
	default:
		panic(fmt.Sprintf("bad kind: %s", k1))
	}
}

// isEmptyGroup reports whether v is a group that has no attributes.
func (v Value) isEmptyGroup() bool {
	if v.Kind() != KindGroup {
		return false
	}
	// We do not need to recursively examine the group's Attrs for emptiness,
	// because GroupValue removed them when the group was constructed, and
	// groups are immutable.
	return len(v.group()) == 0
}

func (v Value) appendTime(dst []byte) []byte {
	t, layout := v.timestamp()
	return t.AppendFormat(dst, layout)
}

// append appends a text representation of v to dst.
// v is formatted as with fmt.Sprint.
func (v Value) append(dst []byte) []byte {
	switch v.Kind() {
	case KindString:
		return append(dst, v.str()...)
	case KindInt64:
		return strconv.AppendInt(dst, int64(v.num), 10)
	case KindUint64:
		return strconv.AppendUint(dst, v.num, 10)
	case KindFloat64:
		return strconv.AppendFloat(dst, v.float(), 'g', -1, 64)
	case KindBool:
		return strconv.AppendBool(dst, v.bool())
	case KindDuration:
		return append(dst, v.duration().String()...)
	case KindTime:
		return v.appendTime(dst)
	case KindGroup:
		return fmt.Append(dst, v.group())
	case KindAny, KindLogValuer, KindValuer:
		return fmt.Append(dst, v.any)
	case KindError:
		e := v.error()
		if e != nil {
			return append(dst, v.error().Error()...)
		}
		return append(dst, "<nil>"...)
	case KindCaller:
		return v.appendCaller(dst, 0)
	case KindStack:
		skip, nFrames := v.stackConfig()
		return appendStack(dst, skip+1, nFrames)
	default:
		panic(fmt.Sprintf("bad kind: %s", v.Kind()))
	}
}

func stackValue(skip, nFrames int) Value {
	skip = max(skip, 0)
	nFrames = max(nFrames, 0)
	packed := (uint64(uint32(nFrames)) << 32) | uint64(uint32(skip))
	return Value{num: packed, any: KindStack}
}

const fullFilenameMask = uint64(1) << 63

func callerValue(skip int) Value {
	if skip < 0 {
		skip = 0
	}
	packed := uint64(skip)
	return Value{
		num: packed,
		any: KindCaller,
	}
}

func fullCallerValue(skip int) Value {
	if skip < 0 {
		skip = 0
	}
	packed := uint64(skip)
	packed |= fullFilenameMask
	return Value{
		num: packed,
		any: KindCaller,
	}
}

func timestampValuer(layout string) Valuer {
	ts := getTimestamp(time.Local, layout)
	return ValuerFunc(func(context.Context) Value {
		return Value{
			num: uint64(time.Now().UnixNano()),
			any: ts,
		}
	})
}

func (v Value) Caller(pc uintptr) slog.Source {
	if g, w := v.Kind(), KindCaller; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}
	frame, ok := v.resolveCaller(pc, 1)
	if !ok {
		return slog.Source{File: "???", Line: 0}
	}
	return slog.Source{
		Function: frame.Function,
		File:     frame.File,
		Line:     frame.Line,
	}
}

// caller 从 v.num 的位打包整数中解出配置参数：
//   - skip：用户希望额外跳过的业务封装层数（低 63 位）
//   - fullFilename：是否保留完整文件路径，false 则仅保留短文件名（最高位）
func (v Value) caller() (skip int, fullFilename bool) {
	fullFilename = (v.num & fullFilenameMask) != 0
	skip = int(v.num &^ fullFilenameMask)
	return
}

func (v Value) appendCaller(dst []byte, pc uintptr) []byte {
	frame, ok := v.resolveCaller(pc, 1)
	if !ok {
		return append(dst, "???:0"...)
	}
	dst = append(dst, frame.File...)
	dst = append(dst, ':')
	return strconv.AppendInt(dst, int64(frame.Line), 10)
}

// resolveCaller resolves the target stack frame from a pre-captured pc (when pc != 0)
// or by walking the current call stack (when pc == 0).
func (v Value) resolveCaller(pc uintptr, extraSkip int) (runtime.Frame, bool) {
	skip, full := v.caller()

	var pcs [1]uintptr
	if pc != 0 {
		pcs[0] = pc
	} else {
		if runtime.Callers(skip+extraSkip+2, pcs[:]) == 0 {
			return runtime.Frame{}, false
		}
	}

	frame, _ := runtime.CallersFrames(pcs[:]).Next()
	if frame.File == "" && frame.Line == 0 && frame.Function == "" {
		return runtime.Frame{}, false
	}
	if !full {
		if idx := strings.LastIndexByte(frame.File, '/'); idx >= 0 {
			frame.File = frame.File[idx+1:]
		}
	}
	return frame, true
}

// Stack captures and formats the call stack according to the skip and max frame settings in v.
// It panics if v's Kind is not [KindStack].
func (v Value) Stack() []runtime.Frame {
	if g, w := v.Kind(), KindStack; g != w {
		panic(fmt.Sprintf("Value kind is %s, not %s", g, w))
	}

	skip, nFrames := v.stackConfig()
	return stackFrames(skip+1, nFrames)
}

func (v Value) stackConfig() (skip, nFrames int) {
	skip = int(uint32(v.num))
	nFrames = int(uint32(v.num >> 32))
	return skip, nFrames
}

// A Valuer is any Go value that can convert itself into a Value for logging.
//
// This mechanism may be used to defer expensive operations until they are
// needed, or to expand a single value into a sequence of components.
type Valuer interface {
	LogValue(ctx context.Context) Value
}

type ValuerFunc func(ctx context.Context) Value

func (f ValuerFunc) LogValue(ctx context.Context) Value {
	return f(ctx)
}

func ValuerValue(v Valuer) Value {
	if v == nil {
		return Value{} // KindAny (nil)
	}
	return Value{any: v}
}

func logValuerValue(v slog.LogValuer) Value {
	if v == nil {
		return Value{}
	}
	return Value{any: v}
}

const maxLogValues = 100

// Resolve repeatedly calls LogValue on v while it is [KindValuer] or [KindLogValuer].
// Fast path avoids defer/recover overhead for all non-valuer kinds and allows inlining.
func (v Value) Resolve(ctx context.Context) Value {
	k := v.Kind()
	if k != KindValuer && k != KindLogValuer {
		return v
	}
	return v.resolve(ctx)
}

func (v Value) resolve(ctx context.Context) (rv Value) {
	orig := v
	defer func() {
		if r := recover(); r != nil {
			rv = AnyValue(fmt.Errorf("LogValue panicked\n%s", appendStack(nil, 3, 5)))
		}
	}()

	for i := 0; i < maxLogValues; i++ {
		switch v.Kind() {
		case KindValuer:
			valuer := v.Valuer()
			if valuer == nil {
				return Value{}
			}
			v = valuer.LogValue(ctx)
		case KindLogValuer:
			lv := v.LogValuer()
			if lv == nil {
				return Value{}
			}
			v = FromSlogValue(lv.LogValue())
		default:
			return v
		}
	}
	return AnyValue(fmt.Errorf("LogValue called too many times on Value of type %T", orig.Any()))
}

// capturePCs 是底层唯一的 runtime.Callers 入口：
// nFrames > 0 时精确采集最多 nFrames 个 PC；nFrames <= 0 时起始 32 帧自动翻倍抓全。
func capturePCs(skip, nFrames int) []uintptr {
	if nFrames > 0 {
		pcs := make([]uintptr, nFrames)
		n := runtime.Callers(skip+2, pcs)
		return pcs[:n]
	}
	pcs := make([]uintptr, 32)
	for {
		n := runtime.Callers(skip+2, pcs)
		if n < len(pcs) {
			return pcs[:n]
		}
		pcs = make([]uintptr, len(pcs)*2)
	}
}

// stackFrames 复用 capturePCs 解析出 []runtime.Frame（供 Value.Stack 使用）
func stackFrames(skip, nFrames int) []runtime.Frame {
	pcs := capturePCs(skip+1, nFrames)
	if len(pcs) == 0 {
		return nil
	}
	frames := runtime.CallersFrames(pcs)
	out := make([]runtime.Frame, 0, len(pcs))
	for {
		frame, more := frames.Next()
		out = append(out, frame)
		if !more {
			break
		}
	}
	return out
}

// appendStack 复用 capturePCs 直接将堆栈文本追加到 dst（供 Value.append 和 Resolve panic 恢复共用）
func appendStack(dst []byte, skip, nFrames int) []byte {
	pcs := capturePCs(skip+1, nFrames)
	return appendStackPCs(dst, pcs, 0)
}

// appendStackFromPCs formats a pre-captured PC slice starting at skip (up to nFrames; <=0 means all).
func appendStackFromPCs(dst []byte, pcs []uintptr, skip, nFrames int) []byte {
	if skip >= len(pcs) {
		return append(dst, "(no stack)"...)
	}
	return appendStackPCs(dst, pcs[skip:], nFrames)
}

func appendStackPCs(dst []byte, pcs []uintptr, nFrames int) []byte {
	if len(pcs) == 0 {
		return append(dst, "(no stack)"...)
	}
	frames := runtime.CallersFrames(pcs)
	for i := 0; ; i++ {
		frame, more := frames.Next()
		if i > 0 {
			dst = append(dst, '\n')
		}
		dst = append(dst, frame.Function...)
		dst = append(dst, "\n\t"...)
		dst = append(dst, frame.File...)
		dst = append(dst, ':')
		dst = strconv.AppendInt(dst, int64(frame.Line), 10)
		if !more || (nFrames > 0 && i+1 >= nFrames) {
			break
		}
	}
	return dst
}
