package log

import (
	"context"
	"time"
)

// 字段保留与丢弃规则：
//
//  1. 显式零值一律保留：
//     带有有效 Key 的零值字段（如 ""、0、false、nil）均完整保留，不作静默过滤。
//  2. 空分组（Empty Group）静默丢弃：
//     不含任何有效子字段的分组（如 Group("g") 或嵌套空组），在写入 Record 及
//     Valuer 延迟求值后均静默丢弃；同理，WithGroup 在没有实际输出字段时不产生空对象。
//  3. 匿名分组内联展开：
//     Key 为空的非空分组（Group("", fields...)）不会被丢弃，其子字段会直接平铺到当前层级。
//  4. 弱类型非法参数兜底转换：
//     变长参数中缺失配对值或非字符串 Key 不会静默丢失，统一转换为 "!BADKEY" 字段保留。

// Keys for "built-in" attributes.
const (
	// LevelKey is the key used by the built-in handlers for the level
	// of the log call.
	LevelKey = "level"
	// MessageKey is the key used by the built-in handlers for the
	// message of the log call. The associated value is a string.
	MessageKey = "msg"
	// NameKey is the key used by the built-in handlers for the logger name.
	NameKey = "logger"
	// ErrKey is the key used by the built-in handlers for the error message.
	ErrKey = "error"

	badKey = "!BADKEY"
)

// Reference: https://github.com/golang/go/blob/master/src/log/slog/attr.go

type Field struct {
	Key   string
	Value Value
}

// String returns an Field for a string value.
func String(key, value string) Field {
	return Field{key, StringValue(value)}
}

// Int64 returns an Field for an int64.
func Int64(key string, value int64) Field {
	return Field{key, Int64Value(value)}
}

// Int converts an int to an int64 and returns
// an Field with that value.
func Int(key string, value int) Field {
	return Int64(key, int64(value))
}

// Uint64 returns an Attr for a uint64.
func Uint64(key string, v uint64) Field {
	return Field{key, Uint64Value(v)}
}

// Float64 returns an Attr for a floating-point number.
func Float64(key string, v float64) Field {
	return Field{key, Float64Value(v)}
}

// Bool returns an Attr for a bool.
func Bool(key string, v bool) Field {
	return Field{key, BoolValue(v)}
}

// Time returns an Attr for a [time.Time].
// It discards the monotonic portion.
func Time(key string, v time.Time) Field {
	return Field{key, TimeValue(v)}
}

func FormatTime(key string, v time.Time, layout string) Field {
	return Field{key, FormatTimeValue(v, layout)}
}

// Timestamp returns a lazy [Field] that evaluates to the current local time
// for each log record, formatted with layout (or [DefaultTimeFormat] when omitted/empty).
func Timestamp(key string, layout ...string) Field {
	var l string
	if len(layout) > 0 {
		l = layout[0]
	}
	return Field{Key: key, Value: ValuerValue(timestampValuer(l))}
}

// Duration returns an Attr for a [time.Duration].
func Duration(key string, v time.Duration) Field {
	return Field{key, DurationValue(v)}
}

func Caller(key string, skip int) Field {
	return Field{key, callerValue(skip)}
}

func FullCaller(key string, skip int) Field {
	return Field{key, fullCallerValue(skip)}
}

// Stack returns a [Field] capturing the full call stack after skipping skip frames.
func Stack(key string, skip int) Field {
	return Field{Key: key, Value: stackValue(skip, 0)}
}

// StackN returns a [Field] capturing up to nFrames stack frames after skipping skip frames.
// If nFrames <= 0, the entire call stack is captured.
func StackN(key string, skip, nFrames int) Field {
	return Field{Key: key, Value: stackValue(skip, nFrames)}
}

// Group returns an Attr for a Group [Value].
// The first argument is the key; the remaining arguments
// are converted to Attrs as in [Logger.Log].
//
// Use Group to collect several key-value pairs under a single
// key on a log line, or as the result of LogValue
// in order to log a single value as multiple Attrs.
func Group(key string, args ...any) Field {
	return Field{key, GroupValue(argsToFieldSlice(args)...)}
}

func argsToFieldSlice(args []any) []Field {
	var (
		field  Field
		fields []Field
	)
	for len(args) > 0 {
		field, args = argsToField(args)
		fields = append(fields, field)
	}
	return fields
}

// GroupFields returns an Attr for a Group [Value]
// consisting of the given Attrs.
//
// GroupFields is a more efficient version of [Group]
// that accepts only [Attr] values.
func GroupFields(key string, fields ...Field) Field {
	return Field{key, GroupValue(fields...)}
}

// Err returns a Field for an error using the standard error key.
func Err(err error) Field {
	return NamedErr(ErrKey, err)
}

func NamedErr(key string, err error) Field {
	return Field{
		Key:   key,
		Value: ErrorValue(err),
	}
}

// Lazy returns a [Field] whose value is evaluated on each log record.
// For types implementing [Valuer], [Any] or [Logger.With] already evaluates them lazily.
func Lazy(key string, fn func(context.Context) Value) Field {
	if fn == nil {
		return Field{Key: key}
	}
	return Field{Key: key, Value: ValuerValue(ValuerFunc(fn))}
}

// Any returns an Attr for the supplied value.
// See [AnyValue] for how values are treated.
func Any(key string, value any) Field {
	return Field{key, AnyValue(value)}
}

// Fields converts alternating key-value pairs, [Field] values, and [slog.Attr]
// values into a slice of [Field] using the same rules as [Logger.With].
func Fields(kvs ...any) []Field {
	return argsToFieldSlice(kvs)
}

// Equal reports whether a and b have equal keys and values.
func (f Field) Equal(b Field) bool {
	return f.Key == b.Key && f.Value.Equal(b.Value)
}

func (f Field) String() string {
	return f.Key + "=" + f.Value.String()
}

// isEmpty reports whether a has an empty key and a nil value.
// That can be written as Attr{} or Any("", nil).
func (f Field) isEmpty() bool {
	return f.Key == "" && f.Value.num == 0 && f.Value.any == nil
}
