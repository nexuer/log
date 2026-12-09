package log

import (
	"context"
	"encoding"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"time"
	"unsafe"

	"github.com/nexuer/log/internal/buffer"
)

type textHandler struct {
	handler *commonHandler
}

// NewTextHandler returns a [Handler] that writes human-readable text records.
func NewTextHandler(opts *HandlerOptions) Handler {
	return &textHandler{
		handler: newCommonHandler(opts, nil),
	}
}

func (h *textHandler) common() *commonHandler {
	return h.handler
}

func (h *textHandler) WithFields(fields ...Field) Handler {
	return &textHandler{
		handler: h.handler.withFields(fields),
	}
}

func (h *textHandler) WithGroup(name string) Handler {
	return &textHandler{
		handler: h.handler.withGroup(name),
	}
}

func (h *textHandler) Handle(ctx context.Context, w io.Writer, r Record) error {
	return h.handler.handle(ctx, w, r)
}

// byteSlice returns its argument as a []byte if the argument's
// underlying type is []byte, along with a second return value of true.
// Otherwise it returns nil, false.
func byteSlice(a any) ([]byte, bool) {
	if bs, ok := a.([]byte); ok {
		return bs, true
	}
	t := reflect.TypeOf(a)
	if t != nil && t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
		return reflect.ValueOf(a).Bytes(), true
	}
	return nil, false
}

func bytesToString(data []byte) string {
	return unsafe.String(unsafe.SliceData(data), len(data))
}

func appendTextValue(s *handleState, v Value, k Kind) error {
	switch k {
	case KindString:
		s.appendString(v.str())
	case KindTime:
		s.appendTime(v)
	case KindCaller:
		s.appendCaller(v)
	case KindStack:
		s.appendStack(v)
	case KindError:
		if err := v.error(); err != nil {
			s.appendString(err.Error())
		} else {
			_, _ = s.buf.WriteString("<nil>")
		}
	case KindAny:
		if v.any == nil {
			_, _ = s.buf.WriteString("<nil>")
			return nil
		}
		// 使用结构化匿名接口兼容 Go 1.21，同时自动命中 Go 1.24+ 的 encoding.TextAppender。
		if ta, ok := v.any.(interface{ AppendText([]byte) ([]byte, error) }); ok {
			buf := buffer.New()
			defer buf.Free()
			var err error
			*buf, err = ta.AppendText(*buf)
			if err != nil {
				return err
			}
			s.appendString(bytesToString(buf.Bytes()))
			return nil
		}
		if tm, ok := v.any.(encoding.TextMarshaler); ok {
			data, err := tm.MarshalText()
			if err != nil {
				return err
			}
			s.appendString(bytesToString(data))
			return nil
		}
		if bs, ok := byteSlice(v.any); ok {
			*s.buf = strconv.AppendQuote(*s.buf, bytesToString(bs))
			return nil
		}
		if !appendTextSlice(s, v.any) {
			appendTextAny(s, v.Any())
		}
	default:
		*s.buf = v.append(*s.buf)
	}
	return nil
}

func appendTextAny(s *handleState, value any) {
	formatted := buffer.New()
	defer formatted.Free()
	*formatted = fmt.Appendf(*formatted, "%+v", value)
	s.appendString(bytesToString(*formatted))
}

func appendTextSlice(s *handleState, value any) bool {
	switch value.(type) {
	case []int, []int64, []uint64, []float64, []bool, []string, []time.Time:
	default:
		return false
	}

	formatted := buffer.New()
	defer formatted.Free()
	*formatted = append(*formatted, '[')

	switch values := value.(type) {
	case []int:
		for i, val := range values {
			if i > 0 {
				*formatted = append(*formatted, ' ')
			}
			*formatted = strconv.AppendInt(*formatted, int64(val), 10)
		}
	case []int64:
		for i, val := range values {
			if i > 0 {
				*formatted = append(*formatted, ' ')
			}
			*formatted = strconv.AppendInt(*formatted, val, 10)
		}
	case []uint64:
		for i, val := range values {
			if i > 0 {
				*formatted = append(*formatted, ' ')
			}
			*formatted = strconv.AppendUint(*formatted, val, 10)
		}
	case []float64:
		for i, val := range values {
			if i > 0 {
				*formatted = append(*formatted, ' ')
			}
			*formatted = strconv.AppendFloat(*formatted, val, 'g', -1, 64)
		}
	case []bool:
		for i, val := range values {
			if i > 0 {
				*formatted = append(*formatted, ' ')
			}
			*formatted = strconv.AppendBool(*formatted, val)
		}
	case []string:
		for i, val := range values {
			if i > 0 {
				*formatted = append(*formatted, ' ')
			}
			*formatted = append(*formatted, val...)
		}
	case []time.Time:
		for i, val := range values {
			if i > 0 {
				*formatted = append(*formatted, ' ')
			}
			*formatted = append(*formatted, val.String()...)
		}
	}

	*formatted = append(*formatted, ']')
	s.appendString(bytesToString(*formatted))
	return true
}
