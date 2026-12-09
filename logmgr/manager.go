package logmgr

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"

	"github.com/nexuer/log"
)

// manager manages logger scopes and shared configuration.
type manager struct {
	initOptions []Option
	name        string
	flags       *flags
	syncGlobal  bool

	mu     sync.RWMutex
	scopes map[string]*Scope
	closed bool
}

func newManager(name string, fl *flags, syncGlobal bool, opts ...Option) (*manager, error) {
	m := &manager{
		name:        name,
		initOptions: append([]Option(nil), opts...),
		flags:       fl,
		syncGlobal:  syncGlobal,
		scopes:      make(map[string]*Scope),
	}
	if _, err := m.register(name, true); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *manager) flagConfigs(name string) []*config {
	if m.flags == nil {
		return nil
	}
	return []*config{m.flags.config, m.flags.set[""], m.flags.set[name]}
}

func (m *manager) lookupScope(name string) (*Scope, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	scope, ok := m.scopes[name]
	return scope, ok
}

func (m *manager) getScope(name ...string) (*Scope, error) {
	key := m.name
	if len(name) > 0 {
		key = name[0]
	}
	scope, ok := m.lookupScope(key)
	if !ok {
		return nil, fmt.Errorf("logmgr: no such scope: %q", key)
	}
	return scope, nil
}

func (m *manager) logger(name ...string) Printer {
	scope, err := m.getScope()
	if err != nil {
		panic(err)
	}
	return scope.Logger(name...)
}

func (m *manager) registerScope(name string, opts ...Option) (*Scope, error) {
	return m.register(name, false, opts...)
}

func (m *manager) register(name string, isDefault bool, opts ...Option) (*Scope, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errors.New("logmgr: closed")
	}
	if name == "" {
		return nil, errors.New("logmgr: scope name is empty")
	}
	if _, ok := m.scopes[name]; ok {
		return nil, fmt.Errorf("logmgr: duplicate scope %s", name)
	}
	scope := newScope(m, name, isDefault, opts...)
	m.scopes[name] = scope
	return scope, nil
}

func (m *manager) scopeOpts(opts ...Option) []Option {
	if len(opts) == 0 {
		return m.initOptions
	}
	if len(m.initOptions) == 0 {
		return opts
	}
	scopeOpts := make([]Option, 0, len(m.initOptions)+len(opts))
	scopeOpts = append(scopeOpts, m.initOptions...)
	scopeOpts = append(scopeOpts, opts...)
	return scopeOpts
}

func (m *manager) listScopes() []*Scope {
	m.mu.RLock()
	defer m.mu.RUnlock()
	scopes := make([]*Scope, 0, len(m.scopes))
	for _, scope := range m.scopes {
		scopes = append(scopes, scope)
	}
	sort.Slice(scopes, func(i, j int) bool { return scopes[i].name < scopes[j].name })
	return scopes
}

func (m *manager) remove(scope string, loggers ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.scopes[scope]
	if s == nil {
		return nil
	}
	if s.isDefault && len(loggers) == 0 {
		return errors.New("logmgr: cannot remove default scope")
	}
	writers := s.takeWriters(loggers)
	if len(loggers) == 0 {
		delete(m.scopes, scope)
	}
	return closeWriters(writers)
}

func (m *manager) close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	var writers []io.Writer
	for _, scope := range m.scopes {
		writers = append(writers, scope.takeWriters(nil)...)
	}
	clear(m.scopes)
	return closeWriters(writers)
}

func closeWriter(w io.Writer) error {
	if w == os.Stdout || w == os.Stderr {
		return nil
	}
	closer, ok := w.(io.Closer)
	if !ok {
		return nil
	}
	err := closer.Close()
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}

func closeWriters(writers []io.Writer) error {
	var errs []error
	for _, w := range writers {
		if err := closeWriter(w); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func cloneConfig(src *config) *config {
	if src == nil {
		return nil
	}
	dst := *src
	dst.File = src.File
	if src.Fields != nil {
		dst.Fields = append([]log.Field(nil), src.Fields...)
	}
	return &dst
}
