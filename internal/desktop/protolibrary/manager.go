// Package protolibrary owns the workbench's shared schema manager.
package protolibrary

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	"github.com/josexy/flowlens/locales"
)

type InputKind int

const (
	Files InputKind = iota
	Directory
)

type Host struct {
	Pick        func(InputKind) ([]string, error)
	NoteModal   func()
	OpenRequest func(protoschema.Ref, string)
}

type Manager struct {
	Library                        *protoservice.Service
	Host                           Host
	jobs                           *runtime.Jobs
	open, busy, saving             *ui.Signal[bool]
	search, selected, tab, problem *ui.Signal[string]
	catalog                        *ui.Signal[*protoschema.Catalog]
	sets                           []protoservice.Set
	page                           *ui.Signal[*page]
}

type page struct {
	kind       string
	set        protoservice.Set
	preview    *protoservice.Preview
	entries    []entry
	references int
	binding    int
}

type entry struct {
	file    string
	include *ui.Signal[bool]
}

func New(library *protoservice.Service, jobs *runtime.Jobs, host Host) *Manager {
	m := &Manager{Library: library, jobs: jobs, Host: host,
		open: ui.NewSignal(false), busy: ui.NewSignal(false), saving: ui.NewSignal(false), catalog: ui.NewSignal(library.Catalog()),
		search: ui.NewSignal(""), selected: ui.NewSignal(""), tab: ui.NewSignal("services"), problem: ui.NewSignal(""),
		page: ui.NewSignal[*page](nil)}
	m.sets = library.Sets()
	return m
}

// Catalog tracks the immutable matching rules published with the displayed sets.
func (m *Manager) Catalog() *protoschema.Catalog { return m.catalog.Get() }

// Sets is a read-only snapshot. Clone the chosen set before editing it.
func (m *Manager) Sets() []protoservice.Set { m.catalog.Get(); return m.sets }

// Find follows the current contents of a set, including disabled sets
// referenced by existing captures or drafts.
func (m *Manager) Find(ref protoschema.Ref) (protoservice.Set, bool) {
	if m != nil {
		for _, set := range m.Sets() {
			if set.ID == ref.SetID {
				return set, set.Problem == ""
			}
		}
	}
	return protoservice.Set{}, false
}

func (m *Manager) Open() {
	m.show(nil)
	m.search.Set("")
	if m.selected.Peek() == "" && len(m.sets) > 0 {
		m.selected.Set(m.sets[0].ID)
	}
	m.open.Set(true)
}

func (m *Manager) job() string { return fmt.Sprintf("proto-library:%p", m) }
func (m *Manager) close() {
	if m.saving.Peek() {
		return
	}
	m.show(nil)
	m.open.Set(false)
}

func (m *Manager) show(next *page) {
	m.jobs.Cancel(m.job())
	m.busy.Set(false)
	m.problem.Set("")
	m.page.Set(next)
}

func (m *Manager) done(err error) bool {
	m.busy.Set(false)
	m.saving.Set(false)
	if err != nil {
		m.problem.Set(err.Error())
		return false
	}
	return true
}

func (m *Manager) run(work func(context.Context) (protoservice.Set, error)) {
	if m.busy.Peek() {
		return
	}
	m.busy.Set(true)
	m.saving.Set(true)
	m.problem.Set("")
	runtime.Run(m.jobs, m.job(), work, func(result protoservice.Set, err error) {
		if !m.done(err) {
			return
		}
		m.sets = m.Library.Sets()
		selected := result.ID
		if selected == "" && len(m.sets) > 0 {
			selected = m.sets[0].ID
		}
		m.catalog.Set(m.Library.Catalog())
		m.selected.Set(selected)
		if m.page.Peek() != nil || !slices.ContainsFunc(m.filtered(), func(s protoservice.Set) bool { return s.ID == selected }) {
			m.search.Set("")
		}
		m.show(nil)
	})
}

func (m *Manager) update(set protoservice.Set) {
	m.run(func(ctx context.Context) (protoservice.Set, error) { return m.Library.Update(ctx, set) })
}

func (m *Manager) remove(set protoservice.Set) {
	m.busy.Set(true)
	runtime.Run(m.jobs, m.job(), func(ctx context.Context) (int, error) {
		return m.Library.DraftCount(ctx, set.ID)
	}, func(n int, err error) {
		if m.done(err) {
			m.show(&page{kind: "remove", set: set, references: n})
		}
	})
}

// PreviewReflection is called only for an explicitly requested discovery result.
func (m *Manager) PreviewReflection(set protoservice.Set, raw []byte) {
	m.Open()
	m.preview(set, raw)
}

func (m *Manager) preview(set protoservice.Set, raw []byte) {
	m.busy.Set(true)
	m.problem.Set("")
	runtime.Run(m.jobs, m.job(), func(ctx context.Context) (*protoservice.Preview, error) {
		return m.Library.Preview(ctx, set, raw)
	}, func(p *protoservice.Preview, err error) {
		if m.done(err) {
			m.show(&page{kind: "preview", set: p.Proposed(), preview: p})
		}
	})
}

func (m *Manager) choose(kind InputKind) {
	if m.Host.Pick == nil {
		return
	}
	paths, err := m.Host.Pick(kind)
	if err != nil {
		m.problem.Set(err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	name := filepath.Base(paths[0])
	set := protoservice.NewSet(strings.TrimSuffix(name, filepath.Ext(name)), protoservice.Source{})
	switch kind {
	case Directory:
		set.Name = name
		set.Source.Roots = []string{paths[0]}
		m.busy.Set(true)
		runtime.Run(m.jobs, m.job(), func(ctx context.Context) ([]string, error) {
			return protoschema.Discover(ctx, paths[0])
		}, func(files []string, err error) {
			if !m.done(err) {
				return
			}
			set.Source.Entries = files
			m.editSources(set)
		})
	case Files:
		for _, path := range paths {
			root := filepath.Dir(path)
			if !slices.Contains(set.Source.Roots, root) {
				set.Source.Roots = append(set.Source.Roots, root)
			}
			file := filepath.Base(path)
			if !slices.Contains(set.Source.Entries, file) {
				set.Source.Entries = append(set.Source.Entries, file)
			}
		}
		m.editSources(set)
	}
}

func (m *Manager) editSources(set protoservice.Set) {
	p := &page{kind: "sources", set: set.Clone()}
	for _, name := range set.Source.Entries {
		p.entries = append(p.entries, entry{name, ui.NewSignal(true)})
	}
	m.show(p)
}

func (m *Manager) filtered() []protoservice.Set {
	query := strings.ToLower(strings.TrimSpace(m.search.Get()))
	sets := m.Sets()
	if query == "" {
		return sets
	}
	contains := func(value string) bool { return strings.Contains(strings.ToLower(value), query) }
	var filtered []protoservice.Set
	for _, set := range sets {
		src := set.Source
		if contains(set.Name) || contains(src.ReflectionEndpoint) ||
			slices.ContainsFunc(src.Entries, contains) || slices.ContainsFunc(set.Summary.Files, contains) ||
			slices.ContainsFunc(set.Bindings, func(b protoschema.Binding) bool { return contains(b.Endpoint) || contains(b.Scope) }) ||
			slices.ContainsFunc(set.Summary.Methods, func(method protoschema.Method) bool { return contains(method.Path) }) ||
			slices.ContainsFunc(set.Summary.Messages, contains) {
			filtered = append(filtered, set)
		}
	}
	return filtered
}

// Shape labels the declared method, never a guess from a message count.
func Shape(m protoschema.Method) string {
	switch {
	case m.ClientStreaming && m.ServerStreaming:
		return locales.GrpcDuplex()
	case m.ClientStreaming:
		return locales.GrpcClientStream()
	case m.ServerStreaming:
		return locales.GrpcServerStream()
	default:
		return locales.GrpcUnary()
	}
}
