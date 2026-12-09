package logmgr

import (
	"context"
	"io"
	"testing"

	"github.com/nexuer/log"
)

func BenchmarkPrinterDisabled(b *testing.B) {
	m, err := newManager("app", nil, false,
		WithWriter(io.Discard),
		WithLevel(log.LevelInfo),
	)
	if err != nil {
		b.Fatalf("newManager: %v", err)
	}
	defer m.close()

	p := m.logger("order")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.Debug("order created")
	}
}

func BenchmarkScopeLoggerLookup(b *testing.B) {
	m, err := newManager("app", nil, false, WithWriter(io.Discard))
	if err != nil {
		b.Fatalf("newManager: %v", err)
	}
	defer m.close()

	scope, _ := m.getScope()
	_ = scope.Logger("order")

	b.Run("Serial", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = scope.Logger("order")
		}
	})

	b.Run("Parallel", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				_ = scope.Logger("order")
			}
		})
	})
}

func BenchmarkPrinter(b *testing.B) {
	ctx := context.WithValue(context.Background(), ctxKey("req_id"), "req-123456")
	reqIDField := log.Lazy("req_id", func(ctx context.Context) log.Value {
		if ctx == nil {
			return log.Value{}
		}
		if v, ok := ctx.Value(ctxKey("req_id")).(string); ok {
			return log.StringValue(v)
		}
		return log.Value{}
	})

	for _, tc := range []struct {
		name   string
		format Format
	}{
		{"Text", TextFormat},
		{"JSON", JSONFormat},
	} {
		b.Run(tc.name, func(b *testing.B) {
			m, err := newManager("app", nil, false,
				WithWriter(io.Discard),
				WithFormat(tc.format),
				WithFields(log.Timestamp("ts"), reqIDField),
			)
			if err != nil {
				b.Fatalf("newManager: %v", err)
			}
			defer m.close()

			p := m.logger("order")
			bound := p.WithContext(ctx)

			b.Run("Info", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					p.Info("order created")
				}
			})

			b.Run("WithContext", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					p.WithContext(ctx).Info("order created")
				}
			})

			b.Run("WithContext_Parallel", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				b.RunParallel(func(pb *testing.PB) {
					for pb.Next() {
						bound.Info("order created")
					}
				})
			})
		})
	}
}
