package benchmarks

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	nlog "github.com/nexuer/log"
)

type metadataStrippingHandler struct{ slog.Handler }

func (h metadataStrippingHandler) Handle(ctx context.Context, record slog.Record) error {
	record.Time = time.Time{}
	record.PC = 0
	return h.Handler.Handle(ctx, record)
}

func (h metadataStrippingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return metadataStrippingHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h metadataStrippingHandler) WithGroup(name string) slog.Handler {
	return metadataStrippingHandler{Handler: h.Handler.WithGroup(name)}
}

// BenchmarkSlogHandlers compares nexuer/log's NewSlogHandler against stdlib
// log/slog behind the same slog.Logger API and no-op writer.
func BenchmarkSlogHandlers(b *testing.B) {
	ctx := context.Background()
	fiveAttrs := []slog.Attr{
		slog.String("request_id", "req-1"),
		slog.Int("status", 200),
		slog.Bool("ok", true),
		slog.Duration("latency", 12*time.Millisecond),
		slog.String("method", "GET"),
	}
	intSliceAttr := slog.Any("ids", []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10})

	cases := []struct {
		name string
		run  func(l *slog.Logger) func()
	}{
		{
			name: "Message",
			run: func(l *slog.Logger) func() {
				return func() { l.LogAttrs(ctx, slog.LevelInfo, getMessage(0)) }
			},
		},
		{
			name: "Fields5",
			run: func(l *slog.Logger) func() {
				return func() { l.LogAttrs(ctx, slog.LevelInfo, getMessage(0), fiveAttrs...) }
			},
		},
		{
			name: "IntSlice",
			run: func(l *slog.Logger) func() {
				return func() { l.LogAttrs(ctx, slog.LevelInfo, getMessage(0), intSliceAttr) }
			},
		},
	}

	for _, format := range []struct {
		name     string
		standard func(io.Writer) slog.Handler
		nexuer   func(io.Writer) slog.Handler
	}{
		{
			name: "JSON",
			standard: func(w io.Writer) slog.Handler {
				return metadataStrippingHandler{Handler: slog.NewJSONHandler(w, nil)}
			},
			nexuer: func(w io.Writer) slog.Handler {
				return nlog.NewSlogHandler(nlog.New(nlog.WithWriter(w), nlog.WithHandler(nlog.NewJSONHandler(nil))))
			},
		},
		{
			name: "Text",
			standard: func(w io.Writer) slog.Handler {
				return metadataStrippingHandler{Handler: slog.NewTextHandler(w, nil)}
			},
			nexuer: func(w io.Writer) slog.Handler {
				return nlog.NewSlogHandler(nlog.New(nlog.WithWriter(w), nlog.WithHandler(nlog.NewTextHandler(nil))))
			},
		},
	} {
		b.Run(format.name, func(b *testing.B) {
			for _, bc := range cases {
				b.Run(bc.name, func(b *testing.B) {
					for _, impl := range []struct {
						name string
						new  func(io.Writer) slog.Handler
					}{
						{"Standard", format.standard},
						{"Nexuer", format.nexuer},
					} {
						b.Run(impl.name, func(b *testing.B) {
							l := slog.New(impl.new(benchmarkDiscardWriter{}))
							runBenchmark(b, benchmarkSerial, bc.run(l))
						})
					}
				})
			}
		})
	}
}
