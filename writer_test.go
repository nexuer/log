package log

import (
	"context"
	"errors"
	"io"
	"testing"
)

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) {
	return len(p) - 1, nil
}

func TestLoggerReportsShortWrite(t *testing.T) {
	logger := New(shortWriter{})
	err := logger.Log(context.Background(), LevelInfo, "short")
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("Log error = %v, want %v", err, io.ErrShortWrite)
	}
}
