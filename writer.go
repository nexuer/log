package log

import (
	"io"

	"gopkg.in/natefinch/lumberjack.v2"
)

func FileWriter(path string, size int64, backups int64, compress ...bool) io.Writer {
	w := &lumberjack.Logger{
		Filename:   path,
		MaxSize:    int(size),
		MaxBackups: int(backups),
		LocalTime:  true,
	}
	if len(compress) > 0 && compress[0] {
		w.Compress = true
	}
	return w
}
