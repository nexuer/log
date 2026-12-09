package logmgr

import (
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/nexuer/log"
)

const defaultLoggerName = ""

// Scope groups loggers sharing the same configuration.
type Scope struct {
	manager *manager

	isDefault bool
	name      string
	config    *config
	mu        sync.RWMutex
	loggers   map[string]*managedLogger // default logger key is ""
}

func newScope(m *manager, name string, isDefault bool, opts ...Option) *Scope {
	s := &Scope{
		name:      name,
		manager:   m,
		isDefault: isDefault,
		config:    applyConfig(nil, m.scopeOpts(opts...), m.flagConfigs(name)...),
		loggers:   make(map[string]*managedLogger),
	}
	s.addLogger(defaultLoggerName)
	return s
}

// Name returns the scope name.
func (s *Scope) Name() string {
	return s.name
}

// Logger returns an existing logger or creates one. Omit name for the default logger.
func (s *Scope) Logger(name ...string) Printer {
	n := defaultLoggerName
	if len(name) > 0 {
		n = name[0]
	}
	ml := s.getOrCreate(n)
	return Printer{shared: ml}
}

func (s *Scope) isDefaultLogger(name string) bool {
	return s.isDefault && name == defaultLoggerName
}

// Apply updates the scope configuration, including previously obtained loggers
// and any context-bound Printers derived from them.
func (s *Scope) Apply(opts ...Option) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(opts) == 0 {
		return
	}
	oldCfg := cloneConfig(s.config)
	s.config = applyConfig(oldCfg, opts, s.manager.flagConfigs(s.name)...)
	for k, v := range s.loggers {
		v.apply(s.fullName(k), s.config, s.isDefaultLogger(k) && s.manager.syncGlobal)
	}
}

// takeWriters removes loggers and returns their outputs. Empty name selects all.
func (s *Scope) takeWriters(names []string) []io.Writer {
	s.mu.Lock()
	defer s.mu.Unlock()
	var writers []io.Writer
	if len(names) == 0 {
		for _, l := range s.loggers {
			if cur := l.load(); cur != nil {
				writers = append(writers, cur.Writer())
			}
		}
		clear(s.loggers)
		return writers
	}
	for _, v := range names {
		if s.isDefault && v == defaultLoggerName {
			continue
		}
		l, ok := s.loggers[v]
		if !ok {
			continue
		}
		if cur := l.load(); cur != nil {
			writers = append(writers, cur.Writer())
		}
		delete(s.loggers, v)
	}
	return writers
}

func (s *Scope) fullName(name string) string {
	if name == defaultLoggerName {
		return s.name
	}
	return s.name + "." + name
}

func (s *Scope) getOrCreate(name string) *managedLogger {
	s.mu.RLock()
	l, ok := s.loggers[name]
	s.mu.RUnlock()
	if ok {
		return l
	}
	return s.addLogger(name)
}

func (s *Scope) addLogger(name string) *managedLogger {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.loggers[name]; ok {
		return l
	}
	l := &managedLogger{}
	l.apply(s.fullName(name), s.config, s.isDefaultLogger(name) && s.manager.syncGlobal)
	s.loggers[name] = l
	return l
}

func (m *managedLogger) apply(name string, cfg *config, syncDefault bool) {
	h := cfg.handler(name)
	if len(cfg.Fields) > 0 {
		h = h.WithFields(cfg.Fields...)
	}

	var oldWriter io.Writer
	if old := m.load(); old != nil {
		oldWriter = old.Writer()
	}

	w, redirected := cfg.writer(name, oldWriter)
	if redirected != "" {
		noticeWriter := oldWriter
		if noticeWriter == nil {
			noticeWriter = os.Stderr
		}
		log.New(
			log.WithWriter(noticeWriter),
			log.WithHandler(h),
		).Infof("log output redirected to %s", redirected)
	}

	base := log.New(
		log.WithWriter(w),
		log.WithHandler(h),
		log.WithLevel(*cfg.Level),
	)
	m.store(base.WithCallerSkip(1))

	if oldWriter != nil && oldWriter != w {
		if err := closeWriter(oldWriter); err != nil && log.ErrorHandler != nil {
			log.ErrorHandler(fmt.Errorf("logmgr: close previous output: %w", err))
		}
	}
	if syncDefault {
		log.SetDefault(base)
	}
}
