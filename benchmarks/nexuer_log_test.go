package benchmarks

import (
	"io"

	"github.com/nexuer/log"
)

func newNexuerLogger() *log.Logger {
	return log.New(log.WithWriter(io.Discard), log.WithHandler(log.NewJSONHandler(nil)))
}

func newNexuerTextLogger() *log.Logger {
	return log.New(log.WithWriter(io.Discard), log.WithHandler(log.NewTextHandler(nil)))
}

func newDisabledNexuerLogger() *log.Logger {
	return log.New(log.WithWriter(io.Discard), log.WithHandler(log.NewJSONHandler(nil)), log.WithLevel(log.LevelError))
}

func newDisabledNexuerTextLogger() *log.Logger {
	return log.New(log.WithWriter(io.Discard), log.WithHandler(log.NewTextHandler(nil)), log.WithLevel(log.LevelError))
}

func fakeNexuerLogKvs(hasValuer ...bool) []any {
	if len(hasValuer) > 0 && hasValuer[0] {
		defaults := log.DefaultFields()
		return append([]any{defaults[0], defaults[1]}, []any{
			"int", _tenInts[0],
			"ints", _tenInts,
			"string", _tenStrings[0],
			"strings", _tenStrings,
			"time", _tenTimes[0],
			"times", _tenTimes,
			"user1", _oneUser,
			"user2", _oneUser,
			"users", _tenUsers,
			"error", errExample,
		}...)
	}
	return []any{
		"int", _tenInts[0],
		"ints", _tenInts,
		"string", _tenStrings[0],
		"strings", _tenStrings,
		"time", _tenTimes[0],
		"times", _tenTimes,
		"user1", _oneUser,
		"user2", _oneUser,
		"users", _tenUsers,
		"error", errExample,
	}
}

func fakeNexuerLogFields() []log.Field {
	return []log.Field{
		log.Int("int", _tenInts[0]),
		log.Any("ints", _tenInts),
		log.String("string", _tenStrings[0]),
		log.Any("strings", _tenStrings),
		log.Time("time", _tenTimes[0]),
		log.Any("times", _tenTimes),
		log.Any("user1", _oneUser),
		log.Any("user2", _oneUser),
		log.Any("users", _tenUsers),
		log.Any("error", errExample),
	}
}

func fakeNexuerLogFieldArgs() []any {
	fields := fakeNexuerLogFields()
	args := make([]any, len(fields))
	for i := range fields {
		args[i] = fields[i]
	}
	return args
}
