package protolibrary

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func (m *Manager) sources(t nui.Theme, p *page) {
	name := ui.NewSignal(p.set.Name)
	line(func() {
		input(t, name, locales.CommonName).AutoFocus()
		primary(t, locales.GrpcPreview, func() {
			next := p.set.Clone()
			next.Name = strings.TrimSpace(name.Peek())
			next.Source.Entries = nil
			for _, e := range p.entries {
				if e.include.Peek() {
					next.Source.Entries = append(next.Source.Entries, e.file)
				}
			}
			m.preview(next, nil)
		})
	})
	line(func() {
		ui.Text(locales.GrpcRoots).Style(s.FontWeight(600))
		button(t, locales.GrpcFolder, lucide.FolderPlus(), func() {
			if m.Host.Pick == nil {
				return
			}
			paths, err := m.Host.Pick(Directory)
			if err != nil {
				m.problem.Set(err.Error())
				return
			}
			if len(paths) == 0 || slices.Contains(p.set.Source.Roots, paths[0]) {
				return
			}
			next := *p
			next.set.Name = name.Peek()
			next.set.Source.Roots = append(slices.Clone(p.set.Source.Roots), paths[0])
			m.show(&next)
		})
	})
	ui.List(func() []string { return p.set.Source.Roots }, func(root string) string { return root }, func(root string, _ ui.ListRow) {
		line(func() {
			ui.Text(root).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if len(p.set.Source.Roots) > 1 {
				button(t, locales.GrpcRemove, nil, func() {
					next := *p
					next.set.Name = name.Peek()
					next.set.Source.Roots = slices.DeleteFunc(slices.Clone(p.set.Source.Roots), func(path string) bool { return path == root })
					m.show(&next)
				})
			}
		})
	}).RowHeight(38).Style(s.Width(s.Fill), s.Height(float32(38*min(3, len(p.set.Source.Roots)))))
	line(func() {
		ui.Text(locales.GrpcFiles).Style(s.FontWeight(600))
		button(t, locales.GrpcImportAll, nil, func() {
			for _, e := range p.entries {
				e.include.Set(true)
			}
		})
		button(t, locales.CommonClear, nil, func() {
			for _, e := range p.entries {
				e.include.Set(false)
			}
		})
	})
	ui.List(func() []entry { return p.entries }, func(e entry) string { return e.file }, func(e entry, _ ui.ListRow) {
		nui.Checkbox(t, e.include, nui.CheckboxOptions{Label: e.file, Size: nui.SM})
	}).RowHeight(32).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
}

func (m *Manager) confirm(t nui.Theme, p *page) {
	// Keep the review visible when the proposal expires, but release its
	// descriptor bytes. Commit already reports ErrConflict for a nil preview.
	if p.preview != nil {
		ui.OnCleanup(ui.Current().After(p.preview.Remaining(), func() { p.preview = nil }))
	}
	sm := p.set.Summary
	line(func() {
		ui.Text(func() string {
			return fmt.Sprintf("%s  %d    %s    %s  %d", locales.GrpcFiles(), len(sm.Files), locales.GrpcMethodCount(strconv.Itoa(len(sm.Methods))), locales.GrpcMessages(), len(sm.Messages))
		}).Style(s.MinWidth(0), s.Grow(1), s.Basis(0))
		label := locales.GrpcCommit
		if p.set.Generation > 0 {
			label = locales.GrpcReplaceDefinition
		}
		m.saveButton(t, label, func() {
			preview := p.preview
			m.run(func(ctx context.Context) (protoservice.Set, error) { return m.Library.Commit(ctx, preview) })
		})
	})
	if changes := p.changes; len(changes) > 0 {
		ui.Text(locales.GrpcDiff).Style(s.FontWeight(600))
		textList(t, changes)
	}
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Basis(0), s.Gap(12)).Children(func() {
		pane(func() { ui.Text(locales.GrpcSources).Style(s.FontWeight(600)); textList(t, sm.Files) })
		pane(func() {
			ui.Text(locales.GrpcMethods).Style(s.FontWeight(600))
			var methods []string
			for _, method := range sm.Methods {
				methods = append(methods, method.Path)
			}
			textList(t, methods)
		})
	})
}
