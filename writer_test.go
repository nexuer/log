package log

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFileWriterBasicAndSizeRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "app.log")

	fw := &FileWriter{
		Filename:   path,
		MaxSize:    32,
		MaxBackups: 2,
	}
	t.Cleanup(func() { _ = fw.Close() })

	for i := 0; i < 6; i++ {
		if _, err := fw.Write([]byte("0123456789abcdef0123\n")); err != nil {
			t.Fatalf("Write #%d failed: %v", i, err)
		}
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}

	var backups []string
	hasActive := false
	for _, e := range entries {
		if e.Name() == "app.log" {
			hasActive = true
			continue
		}
		if _, ok := parseBackupTime(e.Name(), "app", ".log"); ok {
			backups = append(backups, e.Name())
		}
	}
	if !hasActive {
		t.Fatalf("missing active app.log in %v", entries)
	}
	if len(backups) != 2 {
		t.Fatalf("got %d backups (%v), want 2 (MaxBackups=2)", len(backups), backups)
	}
}

func TestFileWriterCompressAndMaxAge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "srv.log")

	// 预先放一个 5 天前的旧备份，验证 MaxAge=2 会将其清理。
	oldTime := time.Now().Add(-5 * 24 * time.Hour)
	oldBackup := filepath.Join(dir, "srv-"+oldTime.Format(backupTimeFormat)+".log")
	if err := os.WriteFile(oldBackup, []byte("ancient\n"), 0o644); err != nil {
		t.Fatalf("write old backup: %v", err)
	}

	fw := &FileWriter{
		Filename: path,
		MaxSize:  16,
		MaxAge:   2,
		Compress: true,
	}
	if _, err := fw.Write([]byte("first-line-payload\n")); err != nil {
		t.Fatalf("write 1: %v", err)
	}
	if _, err := fw.Write([]byte("second-line\n")); err != nil {
		t.Fatalf("write 2: %v", err)
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if _, err := os.Stat(oldBackup); !os.IsNotExist(err) {
		t.Fatalf("old backup %q should have been deleted by MaxAge", oldBackup)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var gzFile string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log.gz") {
			gzFile = filepath.Join(dir, e.Name())
		}
	}
	if gzFile == "" {
		t.Fatalf("expected compressed .log.gz backup in %v", entries)
	}

	f, err := os.Open(gzFile)
	if err != nil {
		t.Fatalf("open gz: %v", err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gr.Close()
	got, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read gz: %v", err)
	}
	if string(got) != "first-line-payload\n" {
		t.Fatalf("decompressed backup = %q, want %q", string(got), "first-line-payload\n")
	}
}

func TestFileWriterRotationIntervalAndConcurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "interval.log")

	fw := &FileWriter{
		Filename:         path,
		RotationInterval: 20 * time.Millisecond,
	}
	if _, err := fw.Write([]byte("before\n")); err != nil {
		t.Fatalf("write before: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if _, err := fw.Write([]byte("after\n")); err != nil {
		t.Fatalf("write after: %v", err)
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected rotation after RotationInterval, got %d files", len(entries))
	}

	// 并发写入 + 手动 Rotate + Close 竞态校验
	racePath := filepath.Join(dir, "race.log")
	rw := &FileWriter{
		Filename:   racePath,
		MaxSize:    128,
		MaxBackups: 3,
		Compress:   true,
	}
	l := New(WithWriter(rw), WithHandler(NewJSONHandler(nil)))
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				l.Infow("concurrent write", "g", id, "i", i)
				if i%10 == 0 {
					_ = rw.Rotate()
				}
			}
		}(g)
	}
	wg.Wait()
	if err := rw.Close(); err != nil {
		t.Fatalf("rw.Close: %v", err)
	}
}

func TestFileWriterEmptyFilenameError(t *testing.T) {
	fw := &FileWriter{}
	if _, err := fw.Write([]byte("x")); err == nil {
		t.Fatal("expected error when Filename is empty")
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("Close on unopened FileWriter: %v", err)
	}
}

func TestFileWriterReopenExistingAndCustomMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.log")

	// Pre-populate an existing file under MaxSize: should append without rotating.
	if err := os.WriteFile(path, []byte("head\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	fw := &FileWriter{
		Filename: path,
		MaxSize:  64,
		FileMode: 0o640,
	}
	if _, err := fw.Write([]byte("tail\n")); err != nil {
		t.Fatalf("Write append: %v", err)
	}
	if err := fw.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "head\ntail\n" {
		t.Fatalf("appended content = %q, want %q", string(got), "head\ntail\n")
	}

	// Re-open with MaxSize smaller than existing file: should rotate immediately before writing.
	fw2 := &FileWriter{
		Filename: path,
		MaxSize:  5,
		FileMode: 0o600,
	}
	if _, err := fw2.Write([]byte("new\n")); err != nil {
		t.Fatalf("Write over MaxSize: %v", err)
	}
	if err := fw2.Close(); err != nil {
		t.Fatalf("Close fw2: %v", err)
	}
	got2, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile after rotate: %v", err)
	}
	if string(got2) != "new\n" {
		t.Fatalf("rotated content = %q, want %q", string(got2), "new\n")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %o, want 0600", info.Mode().Perm())
	}
}
