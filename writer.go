package log

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// backupTimeFormat 使用不含冒号的本地带时区毫秒格式（如 2026-12-08T22-25-34.123+0800），
// 全平台文件名合法且自带时区信息，无需额外的 LocalTime 开关。
const (
	backupTimeFormat = "2006-01-02T15-04-05.000-0700"
	compressSuffix   = ".gz"
	defaultFileMode  = os.FileMode(0o644)
)

// FileWriter 是一个并发安全、零外部依赖的滚动日志文件 Writer（实现 io.WriteCloser）。
// 当前活跃日志始终写入 Filename，轮转时重命名为 <name>-<timestamp><ext> 并打开新文件。
type FileWriter struct {
	// Filename 日志文件路径；父目录不存在时自动创建。
	Filename string

	// MaxSize 单文件最大字节数（例如 100 << 20）；<= 0 表示不按大小轮转。
	MaxSize int64

	// MaxBackups 最多保留的旧备份文件数量；<= 0 表示不限制数量。
	MaxBackups int

	// MaxAge 旧备份文件最多保留天数；<= 0 表示不按天数清理。
	MaxAge int

	// RotationInterval 按时间间隔轮转（例如 24*time.Hour）；<= 0 表示不按时间轮转。
	// 采用 Write 时懒检查，不常驻后台定时器 goroutine。
	RotationInterval time.Duration

	// Compress 为 true 时，轮转后的旧文件将在后台异步进行 gzip 压缩。
	Compress bool

	// FileMode 日志文件权限；为 0 时默认使用 0644。
	FileMode os.FileMode

	mu       sync.Mutex
	file     *os.File
	size     int64
	openedAt time.Time

	// millMu 串行化后台压缩/清理，millWg 让 Close 可等待后台任务干净退出。
	millMu sync.Mutex
	millWg sync.WaitGroup
}

// Write implements io.Writer.
func (w *FileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	writeLen := int64(len(p))
	if w.file == nil {
		if err := w.openExistingOrNew(writeLen); err != nil {
			return 0, err
		}
	} else {
		needSizeRotate := w.MaxSize > 0 && w.size > 0 && w.size+writeLen > w.MaxSize
		needTimeRotate := w.RotationInterval > 0 && time.Since(w.openedAt) >= w.RotationInterval
		if needSizeRotate || needTimeRotate {
			if err := w.rotate(); err != nil {
				return 0, err
			}
		}
	}

	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// Rotate closes the current log file, renames it to a timestamped backup,
// opens a fresh log file, and triggers async cleanup/compression.
func (w *FileWriter) Rotate() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.rotate()
}

// Close closes the active log file and waits for any in-flight backup
// compression or cleanup to finish.
func (w *FileWriter) Close() error {
	w.mu.Lock()
	err := w.closeFile()
	w.mu.Unlock()
	w.millWg.Wait()
	return err
}

func (w *FileWriter) closeFile() error {
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	w.size = 0
	return err
}

func (w *FileWriter) mode() os.FileMode {
	if w.FileMode != 0 {
		return w.FileMode
	}
	return defaultFileMode
}

func (w *FileWriter) openExistingOrNew(writeLen int64) error {
	if w.Filename == "" {
		return errors.New("log: FileWriter Filename is empty")
	}

	info, err := os.Stat(w.Filename)
	if errors.Is(err, os.ErrNotExist) {
		return w.openNew()
	}
	if err != nil {
		return fmt.Errorf("log: stat log file: %w", err)
	}

	if w.MaxSize > 0 && info.Size() > 0 && info.Size()+writeLen > w.MaxSize {
		return w.rotate()
	}
	if w.RotationInterval > 0 && time.Since(info.ModTime()) >= w.RotationInterval {
		return w.rotate()
	}

	f, err := os.OpenFile(w.Filename, os.O_APPEND|os.O_WRONLY, w.mode())
	if err != nil {
		return w.openNew()
	}
	w.file = f
	w.size = info.Size()
	w.openedAt = info.ModTime()
	return nil
}

func (w *FileWriter) openNew() error {
	if w.Filename == "" {
		return errors.New("log: FileWriter Filename is empty")
	}
	dir := filepath.Dir(w.Filename)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("log: create log dir %q: %w", dir, err)
	}

	mode := w.mode()
	if info, err := os.Stat(w.Filename); err == nil {
		mode = info.Mode()
		newName := w.backupName(time.Now())
		if err := os.Rename(w.Filename, newName); err != nil {
			return fmt.Errorf("log: rename log file to %q: %w", newName, err)
		}
	}

	f, err := os.OpenFile(w.Filename, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("log: open new log file %q: %w", w.Filename, err)
	}
	w.file = f
	w.size = 0
	w.openedAt = time.Now()
	w.triggerMill()
	return nil
}

func (w *FileWriter) rotate() error {
	if err := w.closeFile(); err != nil {
		return err
	}
	return w.openNew()
}

func (w *FileWriter) backupName(now time.Time) string {
	dir, prefix, ext := w.filenameParts()
	for {
		candidate := filepath.Join(dir, prefix+"-"+now.Format(backupTimeFormat)+ext)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			if _, errGz := os.Stat(candidate + compressSuffix); errors.Is(errGz, os.ErrNotExist) {
				return candidate
			}
		}
		// 同一毫秒内连续触发多次轮转时顺延 1ms，避免覆盖已有备份。
		now = now.Add(time.Millisecond)
	}
}

func (w *FileWriter) filenameParts() (dir, prefix, ext string) {
	dir = filepath.Dir(w.Filename)
	base := filepath.Base(w.Filename)
	ext = filepath.Ext(base)
	prefix = strings.TrimSuffix(base, ext)
	return dir, prefix, ext
}

func (w *FileWriter) triggerMill() {
	if w.MaxBackups <= 0 && w.MaxAge <= 0 && !w.Compress {
		return
	}
	w.millWg.Add(1)
	go func() {
		defer w.millWg.Done()
		w.millMu.Lock()
		defer w.millMu.Unlock()
		_ = w.millRunOnce()
	}()
}

type backupFile struct {
	name      string
	timestamp time.Time
}

func (w *FileWriter) millRunOnce() error {
	dir, prefix, ext := w.filenameParts()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var backups []backupFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if ts, ok := parseBackupTime(e.Name(), prefix, ext); ok {
			backups = append(backups, backupFile{name: e.Name(), timestamp: ts})
		}
	}
	if len(backups) == 0 {
		return nil
	}

	// 按时间倒序排列（最新在前），便于直接截取保留窗口。
	sort.Slice(backups, func(i, j int) bool {
		return backups[i].timestamp.After(backups[j].timestamp)
	})

	var remove []backupFile
	var keep []backupFile

	if w.MaxBackups > 0 && len(backups) > w.MaxBackups {
		remove = append(remove, backups[w.MaxBackups:]...)
		keep = backups[:w.MaxBackups]
	} else {
		keep = backups
	}

	if w.MaxAge > 0 {
		cutoff := time.Now().Add(-time.Duration(w.MaxAge) * 24 * time.Hour)
		remaining := keep[:0]
		for _, f := range keep {
			if f.timestamp.Before(cutoff) {
				remove = append(remove, f)
			} else {
				remaining = append(remaining, f)
			}
		}
		keep = remaining
	}

	for _, f := range remove {
		_ = os.Remove(filepath.Join(dir, f.name))
	}

	if w.Compress {
		for _, f := range keep {
			if strings.HasSuffix(f.name, compressSuffix) {
				continue
			}
			src := filepath.Join(dir, f.name)
			_ = compressFile(src, src+compressSuffix)
		}
	}
	return nil
}

func parseBackupTime(filename, prefix, ext string) (time.Time, bool) {
	lead := prefix + "-"
	if !strings.HasPrefix(filename, lead) {
		return time.Time{}, false
	}
	rest := filename[len(lead):]
	rest = strings.TrimSuffix(rest, compressSuffix)
	if !strings.HasSuffix(rest, ext) {
		return time.Time{}, false
	}
	tsStr := rest[:len(rest)-len(ext)]
	t, err := time.Parse(backupTimeFormat, tsStr)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// compressFile 先写入 .tmp 再原子 Rename 为 .gz，最后删除源文件，避免中断留下损坏压缩包。
func compressFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
	if err != nil {
		return err
	}

	gz := gzip.NewWriter(out)
	if _, err := io.Copy(gz, in); err != nil {
		_ = gz.Close()
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := gz.Close(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Remove(src)
}
