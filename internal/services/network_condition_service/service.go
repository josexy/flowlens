package networkconditionservice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
	"github.com/josexy/flowlens/internal/pkg/urlpattern"
	"github.com/josexy/flowlens/internal/serviceruntime"
)

const controlID = "@global"

type Rule struct {
	ruleset.Meta
	Method  string
	Profile Profile
	kind    string
}
type State struct {
	Revision int64
	Enabled  bool
	Mode     string
	Global   Profile
	Rules    []Rule
}

func (c State) Clone() State { c.Rules = slices.Clone(c.Rules); return c }
func (c State) ActiveRules() int {
	n := 0
	for _, r := range c.Rules {
		if r.Enabled && r.UnavailableReason == "" {
			n++
		}
	}
	return n
}

type Selection struct {
	Profile          Profile
	RuleID, RuleName string
	Release          <-chan struct{}
}
type rows = ruleset.State[Rule]
type policy struct {
	snapshot *ruleset.Snapshot[Rule, *urlpattern.Matcher]
	release  chan struct{}
}
type Service struct {
	set     *ruleset.Set[Rule, *Rule, *urlpattern.Matcher]
	current atomic.Pointer[policy]
	Changed serviceruntime.Topic[ruleset.Changed]
}

func New(db *sql.DB) *Service {
	s := &Service{}
	s.set = ruleset.New[Rule, *Rule](db, ruleset.Kind[Rule, *urlpattern.Matcher]{
		Name: "network_condition", Columns: []string{"method", "kind", "profile_json"},
		Scan: func(r *Rule) ([]any, func() error) {
			var raw string
			return []any{&r.Method, &r.kind, &raw}, func() error {
				d := json.NewDecoder(strings.NewReader(raw))
				d.DisallowUnknownFields()
				if err := d.Decode(&r.Profile); err != nil {
					return err
				}
				if d.Decode(new(any)) != io.EOF {
					return errors.New("invalid network condition profile")
				}
				return nil
			}
		},
		Values: func(r *Rule) ([]any, error) {
			b, err := json.Marshal(r.Profile)
			return []any{r.Method, r.kind, string(b)}, err
		},
		Same: func(a, b Rule) bool {
			return a.kind == b.kind && a.Method == b.Method && a.Name == b.Name && a.URLPattern == b.URLPattern && a.Profile == b.Profile
		},
		Compile:   compile,
		OnPublish: s.publish,
	}, &s.Changed)
	return s
}

func compile(r Rule) (*urlpattern.Matcher, error) {
	if err := r.Profile.Validate(); err != nil {
		return nil, err
	}
	if r.ID == controlID {
		if (r.kind != Global && r.kind != ByRules) || r.Enabled || r.Name != "" || r.Method != "ALL" || r.URLPattern != "*" {
			return nil, errors.New("invalid network condition control")
		}
		return nil, nil
	}
	if r.kind != "rule" || r.ID == "" || len(r.ID) > 256 {
		return nil, errors.New("unsupported network condition rule")
	}
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 256 || !utf8.ValidString(r.Name) {
		return nil, errors.New("invalid rule name")
	}
	switch r.Method {
	case "ALL", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE":
	default:
		return nil, errors.New("invalid method")
	}
	// Older databases can still contain patterns pasted with surrounding whitespace.
	return urlpattern.Compile(strings.TrimSpace(r.URLPattern))
}

// Called under the ruleset publication lock. Pair the exact compiled
// snapshot with its release signal in one atomic read for admission.
func (s *Service) publish(c rows) {
	if len(c.Rules) == 0 || c.Rules[0].ID != controlID || c.Rules[0].UnavailableReason != "" {
		return
	}
	next := &policy{snapshot: s.set.Current()}
	old := s.current.Load()
	if c.Enabled {
		if old != nil && old.release != nil {
			next.release = old.release
		} else {
			next.release = make(chan struct{})
		}
	}
	s.current.Store(next)
	if !c.Enabled && old != nil && old.release != nil {
		close(old.release)
	}
}
func (s *Service) Match(method, rawURL string) (Selection, bool) {
	p := s.current.Load()
	if p == nil || p.release == nil || method == "CONNECT" {
		return Selection{}, false
	}
	head := p.snapshot.State.Rules[0]
	if head.kind == Global {
		return Selection{Profile: head.Profile, Release: p.release}, true
	}
	for _, e := range p.snapshot.Entries[1:] {
		r := e.Rule
		if r.Enabled && (r.Method == "ALL" || r.Method == method) && e.Compiled.FindStringSubmatch(rawURL) != nil {
			return Selection{r.Profile, r.ID, r.Name, p.release}, true
		}
	}
	return Selection{}, false
}
func (s *Service) ServiceStartup(ctx context.Context) error { s.set.Start(ctx); return nil }
func (s *Service) ServiceShutdown() error                   { return s.set.Shutdown() }
func (s *Service) WaitReady(ctx context.Context) error {
	if err := s.set.WaitReady(ctx); err != nil {
		return err
	}
	if s.current.Load() == nil {
		return errors.New("missing or unsupported network condition control")
	}
	return nil
}
func config(c rows) State {
	return State{c.Revision, c.Enabled, c.Rules[0].kind, c.Rules[0].Profile, slices.Clone(c.Rules[1:])}
}
func (s *Service) GetState(ctx context.Context) (State, error) {
	if err := s.WaitReady(ctx); err != nil {
		return State{}, err
	}
	return config(s.current.Load().snapshot.State), nil
}

// Apply commits both tabs and the switch together. IDs and timestamps are
// service-owned. Unrecognized rows can move or be explicitly removed.
func (s *Service) Apply(c State) (State, error) {
	if s.current.Load() == nil {
		return State{}, errors.New("network conditions unavailable")
	}
	saved, err := s.set.Mutate(c.Revision, func(prev *rows) error {
		now := time.Now().UnixMicro()
		before := map[string]Rule{}
		for _, r := range prev.Rules[1:] {
			before[r.ID] = r
		}
		head := prev.Rules[0]
		if head.kind != c.Mode || head.Profile != c.Global {
			head.UpdatedAt = now
		}
		head.kind, head.Profile = c.Mode, c.Global
		out := make([]Rule, 1, len(c.Rules)+1)
		out[0] = head
		for _, r := range c.Rules {
			old, ok := before[r.ID]
			if r.ID == "" {
				r.ID = uuid.NewString()
				r.CreatedAt = now
			} else if !ok || r.ID == controlID {
				return errors.New("unknown or duplicate rule ID")
			} else {
				delete(before, r.ID)
				r.CreatedAt = old.CreatedAt
				r.UpdatedAt = old.UpdatedAt
			}
			if old.UnavailableReason != "" {
				if old != r {
					return errors.New("unsupported rule cannot be edited")
				}
			} else {
				r.kind = "rule"
				r.UnavailableReason = ""
				r.URLPattern = strings.TrimSpace(r.URLPattern)
				if old != r {
					r.UpdatedAt = now
				}
			}
			out = append(out, r)
		}
		prev.Enabled, prev.Rules = c.Enabled, out
		return nil
	}, nil)
	if err != nil {
		return State{}, err
	}
	return config(saved), nil
}
