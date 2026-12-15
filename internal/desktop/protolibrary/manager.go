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
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type InputKind int

const (
	Files InputKind = iota
	Directory
)

type Host struct {
	Show        func() bool
	Pick        func(InputKind) ([]string, error)
	OpenRequest func(protoschema.Ref, string)
}

type Manager struct {
	Library                        *protoservice.Service
	Host                           Host
	jobs                           *runtime.Jobs
	busy, saving                   *ui.Signal[bool]
	afterSave                      func()
	deleting                       *ui.Signal[string]
	toggling                       *ui.Signal[*protoservice.Set]
	confirmDelete                  widgets.ConfirmDialog
	search, selected, tab, problem *ui.Signal[string]
	catalog                        *ui.Signal[*protoschema.Catalog]
	sets                           []protoservice.Set
	page                           *ui.Signal[*page]
}

type page struct {
	kind    string
	set     protoservice.Set
	preview *protoservice.Preview
	changes []string
	entries []entry
	binding int
}

type entry struct {
	file    string
	include *ui.Signal[bool]
}

func New(library *protoservice.Service, jobs *runtime.Jobs, host Host) *Manager {
	m := &Manager{Library: library, jobs: jobs, Host: host,
		busy: ui.NewSignal(false), saving: ui.NewSignal(false), catalog: ui.NewSignal(library.Catalog()),
		deleting: ui.NewSignal(""), toggling: ui.NewSignal[*protoservice.Set](nil),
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
	if m == nil {
		return protoservice.Set{}, false
	}
	return FindSet(m.Sets(), ref)
}

// FindSet looks up a definition in a read-only snapshot, including disabled sets.
func FindSet(sets []protoservice.Set, ref protoschema.Ref) (protoservice.Set, bool) {
	for _, set := range sets {
		if set.ID == ref.SetID {
			return set, set.Problem == ""
		}
	}
	return protoservice.Set{}, false
}

// FindEnabled resolves a definition for a new request, regardless of bindings.
func (m *Manager) FindEnabled(ref protoschema.Ref) (protoservice.Set, bool) {
	set, ok := m.Find(ref)
	return set, ok && set.Enabled
}

func (m *Manager) Open() {
	if m.Host.Show != nil {
		m.Host.Show()
	}
}

func (m *Manager) job() string { return fmt.Sprintf("proto-library:%p", m) }

func (m *Manager) Saving() bool { return m.saving.Peek() }

// WaitForSave defers a quit or restart until the current write is published.
// Repeated requests share the first continuation. A failed write cancels it.
func (m *Manager) WaitForSave(proceed func()) bool {
	if !m.Saving() {
		return false
	}
	if m.afterSave == nil {
		m.afterSave = proceed
	}
	return true
}

// End releases the native window's work. The shared catalog stays available
// to the editor and inspectors while the window is closed.
func (m *Manager) End() {
	m.confirmDelete.Cancel()
	m.show(nil)
	m.search.Set("")
}

func (m *Manager) show(next *page) {
	m.jobs.Cancel(m.job())
	m.busy.Set(false)
	m.deleting.Set("")
	m.problem.Set("")
	m.page.Set(next)
}

func (m *Manager) done(err error) bool {
	m.busy.Set(false)
	m.saving.Set(false)
	m.deleting.Set("")
	m.toggling.Set(nil)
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
		proceed := m.afterSave
		m.afterSave = nil
		toggled := m.toggling.Peek() != nil
		if !m.done(err) {
			if proceed != nil {
				m.Open()
			}
			return
		}
		m.sets = m.Library.Sets()
		if !toggled && result.ID != "" {
			m.selected.Set(result.ID)
			if !slices.ContainsFunc(m.filtered(), func(s protoservice.Set) bool { return s.ID == result.ID }) {
				m.search.Set("")
			}
		}
		m.catalog.Set(m.Library.Catalog())
		m.show(nil)
		if proceed != nil {
			proceed()
		}
	})
}

func (m *Manager) update(set protoservice.Set) {
	m.run(func(ctx context.Context) (protoservice.Set, error) { return m.Library.Update(ctx, set) })
}

// A row switch saves only the published definition's enabled state. The
// selected form may have unrelated changes that have not been saved yet.
func (m *Manager) setEnabled(set protoservice.Set, enabled bool) {
	if m.busy.Peek() || set.Enabled == enabled {
		return
	}
	next := set.Clone()
	next.Enabled = enabled
	m.toggling.Set(&next)
	m.update(next)
}

func (m *Manager) remove(set protoservice.Set) {
	if m.busy.Peek() {
		return
	}
	m.busy.Set(true)
	m.deleting.Set(set.ID)
	m.problem.Set("")
	runtime.Run(m.jobs, m.job(), func(ctx context.Context) (int, error) {
		return m.Library.DraftCount(ctx, set.ID)
	}, func(n int, err error) {
		if !m.done(err) {
			return
		}
		m.confirmDelete.Ask(widgets.ConfirmRequest{
			Title: locales.GrpcDeleteDefinition(set.Name),
			Message: fmt.Sprintf("%s\n\n%s %d   ·   %s %d", locales.GrpcRemoveWarning(),
				locales.GrpcBindings(), len(set.Bindings), locales.GrpcReferences(), n),
			CancelLabel: locales.CommonCancel(),
			Confirm: widgets.ConfirmAction{Label: locales.CommonDelete(), Color: nui.Error, Run: func() {
				m.deleting.Set(set.ID)
				m.run(func(ctx context.Context) (protoservice.Set, error) {
					return protoservice.Set{}, m.Library.Remove(ctx, set.ID, set.Generation)
				})
			}},
		})
	})
}

// Discovery can finish in the main window while the library is editing a
// binding, confirming a deletion or publishing a write. Never replace that work.
func (m *Manager) PreviewReflection(set protoservice.Set, raw []byte) bool {
	if m.busy.Peek() || m.page.Peek() != nil || m.confirmDelete.Open() || m.Host.Show == nil || !m.Host.Show() {
		return false
	}
	m.preview(set, raw)
	return true
}

func (m *Manager) preview(set protoservice.Set, raw []byte) {
	m.busy.Set(true)
	m.problem.Set("")
	runtime.Run(m.jobs, m.job(), func(ctx context.Context) (*protoservice.Preview, error) {
		return m.Library.Preview(ctx, set, raw)
	}, func(p *protoservice.Preview, err error) {
		if m.done(err) {
			m.show(&page{kind: "preview", set: p.Proposed(), changes: p.Changes(), preview: p})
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
