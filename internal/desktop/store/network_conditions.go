package store

import (
	"context"
	"errors"

	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
)

type ConditionBackend interface {
	GetState(context.Context) (conditions.State, error)
	Apply(conditions.State) (conditions.State, error)
}

// ConditionStore outlives the editor. Both entry points use the same
// revision and write slot. Only a committed state changes the gauge.
type ConditionStore struct {
	changes
	rt              Runtime
	backend         ConditionBackend
	topic           Topic[ruleset.Changed]
	off             func()
	generation      uint64
	target          int64
	Applied         conditions.State
	Loading, Saving bool
	Error           string
	waiters         []func(bool)
}

func NewConditionStore(rt Runtime, b ConditionBackend, t Topic[ruleset.Changed]) *ConditionStore {
	return &ConditionStore{rt: rt, backend: b, topic: t, Applied: conditions.State{Revision: -1}}
}
func (s *ConditionStore) Ready() bool { return s.Applied.Revision >= 0 && !s.Loading && !s.Saving }
func (s *ConditionStore) Initialize() {
	token := s.generation
	if s.topic != nil && s.off == nil {
		s.off = s.topic.Subscribe(func(e ruleset.Changed) {
			s.rt.Dispatcher.Post(func() {
				if token != s.generation {
					return
				}
				s.target = max(s.target, e.Revision)
				if s.target > s.Applied.Revision && !s.Loading && !s.Saving {
					s.load()
				}
			})
		})
	}
	s.load()
}
func (s *ConditionStore) load() {
	s.Loading = true
	s.publish()
	token, target := s.generation, s.target
	runtime.Run(s.rt.Jobs, "conditions:load", s.backend.GetState, func(c conditions.State, err error) {
		if token != s.generation {
			return
		}
		s.Loading = false
		if err != nil {
			s.Error = err.Error()
		} else if c.Revision >= s.Applied.Revision {
			s.Applied = c
			if s.target > c.Revision && s.target > target {
				s.load()
				return
			}
		}
		s.publish()
	})
}
func (s *ConditionStore) Cleanup() {
	s.generation++
	if s.off != nil {
		s.off()
		s.off = nil
	}
	s.waiters = nil
}
func (s *ConditionStore) AfterWrite(fn func(bool)) {
	if s.Saving {
		s.waiters = append(s.waiters, fn)
	} else {
		fn(true)
	}
}
func (s *ConditionStore) Write(c conditions.State, done func(bool)) {
	if !s.Ready() || c.Revision != s.Applied.Revision {
		if done != nil {
			done(false)
		}
		return
	}
	s.Saving = true
	s.Error = ""
	s.publish()
	token, backend, next := s.generation, s.backend, c.Clone()
	runtime.Run(s.rt.Jobs, "conditions:save", func(context.Context) (conditions.State, error) { return backend.Apply(next) }, func(saved conditions.State, err error) {
		if token != s.generation {
			return
		}
		s.Saving = false
		if err == nil && saved.Revision <= s.Applied.Revision {
			err = ruleset.ErrRevisionConflict
		}
		if err != nil {
			s.Error = err.Error()
		} else {
			s.Applied = saved
		}
		waiters := s.waiters
		s.waiters = nil
		if s.target > s.Applied.Revision || errors.Is(err, ruleset.ErrRevisionConflict) {
			s.load()
		}
		s.publish()
		if done != nil {
			done(err == nil)
		}
		for _, fn := range waiters {
			fn(err == nil)
		}
	})
}
func (s *ConditionStore) Quick(choice string, done func(bool)) {
	c := s.Applied
	switch choice {
	case "off":
		c.Enabled = false
	case "on":
		c.Enabled = true
	case conditions.ByRules:
		c.Enabled = true
		c.Mode = conditions.ByRules
	default:
		p := conditions.Preset(choice)
		if p.Preset == "" {
			return
		}
		c.Global = p
		c.Enabled = true
		c.Mode = conditions.Global
	}
	if s.Ready() && c.Enabled == s.Applied.Enabled && c.Mode == s.Applied.Mode && c.Global == s.Applied.Global {
		if done != nil {
			done(true)
		}
		return
	}
	s.Write(c, done)
}
