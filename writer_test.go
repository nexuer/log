package log

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

type closeBuffer struct {
	bytes.Buffer
	closed bool
}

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

func (b *closeBuffer) Close() error {
	b.closed = true
	return nil
}

func TestMultiWriterWritesAndClosesAll(t *testing.T) {
	first := &closeBuffer{}
	second := &closeBuffer{}
	w := MultiWriter(first, second)
	logger := New(w)

	logger.Info("hello")
	if err := w.(io.Closer).Close(); err != nil {
		t.Fatal(err)
	}

	want := "INFO msg=hello\n"
	if got := first.String(); got != want {
		t.Fatalf("first writer = %q, want %q", got, want)
	}
	if got := second.String(); got != want {
		t.Fatalf("second writer = %q, want %q", got, want)
	}
	if !first.closed || !second.closed {
		t.Fatalf("close state = (%v, %v), want both closed", first.closed, second.closed)
	}
}

func TestTryMultiWriterWritesAll(t *testing.T) {
	first := &closeBuffer{}
	second := &closeBuffer{}
	w := TryMultiWriter(StrategyFirst, first, second)
	logger := New(w)

	logger.Info("hello")
	if err := w.(io.Closer).Close(); err != nil {
		t.Fatal(err)
	}

	want := "INFO msg=hello\n"
	if got := first.String(); got != want {
		t.Fatalf("first writer = %q, want %q", got, want)
	}
	if got := second.String(); got != want {
		t.Fatalf("second writer = %q, want %q", got, want)
	}
	if !first.closed || !second.closed {
		t.Fatalf("close state = (%v, %v), want both closed", first.closed, second.closed)
	}
}
