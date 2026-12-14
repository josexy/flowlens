package protolibrary

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func button(t nui.Theme, label func() string, icon *ui.SVG, run func()) {
	nui.Button(t, label, nui.ButtonOptions{Leading: icon, Size: nui.SM, Color: nui.Neutral, Variant: nui.Outline}).OnClick(run)
}
func primary(t nui.Theme, label func() string, run func()) {
	nui.Button(t, label, nui.ButtonOptions{Size: nui.SM, Color: nui.Primary}).OnClick(run)
}
func (m *Manager) saveButton(t nui.Theme, label func() string, run func()) {
	nui.Button(t, label, func() nui.ButtonOptions {
		return nui.ButtonOptions{Size: nui.SM, Color: nui.Primary, Leading: lucide.Save(),
			Loading: m.saving.Get() && m.deleting.Get() == "" && m.toggling.Get() == nil}
	}).DimDisabled(false).OnClick(run)
}
func line(children func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.NoShrink(true), s.Gap(8)).Children(children)
}
func pane(children func()) {
	ui.Column().Style(s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Grow(1), s.Basis(0), s.Gap(10)).Children(children)
}
func hint(t nui.Theme, label func() string) {
	ui.Text(label).Style(s.TextColor(func() s.Color { return t.Get().Muted }), s.Width(s.Fill))
}
func input(t nui.Theme, value *ui.Signal[string], label func() string) ui.Element {
	return nui.Input(t, value, func() nui.InputOptions { return nui.InputOptions{Label: label(), Placeholder: label(), Size: nui.SM} }).Style(s.MinWidth(0), s.Grow(1), s.Basis(0))
}

// Build mounts the library in its own window. Only the frame and the cancel
// action stay interactive during a preview.
func (m *Manager) Build(frame widgets.WindowFrame, config func() nui.AppConfig) {
	t := theme.Begin(config)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return t.Get().Background })).Children(func() {
		frame.Build(t)
		ui.Show(func() bool { return m.problem.Get() != "" }, func() {
			nui.Alert(t, func() nui.AlertOptions {
				return nui.AlertOptions{Description: m.problem.Get(), Color: nui.Error, Variant: nui.Soft}
			}).Style(s.Width(s.Fill), s.MaxHeight(108))
		})
		ui.Show(func() bool { return m.busy.Get() && !m.saving.Get() && m.deleting.Get() == "" }, func() {
			ui.Row().Style(s.Padding(8, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
				widgets.Spinner(t)
				button(t, locales.CommonCancel, nil, func() { m.show(nil) })
			})
		})
		ui.Column().Disabled(m.busy.Get).DimDisabled(false).Busy(m.busy.Get).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			m.browse(t)
		})
	})
	m.confirmDelete.Build(t)
}

func (m *Manager) browse(t nui.Theme) {
	editing := func() bool { return m.page.Get() != nil }
	ui.Row().Disabled(editing).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 16), s.Align(s.Center), s.Gap(8),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return t.Get().Border })).Children(func() {
		nui.Input(t, m.search, func() nui.InputOptions {
			return nui.InputOptions{Label: locales.GrpcSearch(), Placeholder: locales.GrpcSearch(), Leading: lucide.Search(), Size: nui.SM, Clearable: true, ClearLabel: locales.CommonClear()}
		}).AutoFocus().Style(s.MinWidth(0), s.Grow(1), s.Basis(0))
		button(t, locales.GrpcImportFiles, lucide.FileCode(), func() { m.choose(Files) })
		button(t, locales.GrpcImportDirectory, lucide.FolderPlus(), func() { m.choose(Directory) })
	})
	items := ui.NewMemoFunc(m.filtered, nil)
	nui.Splitter(t, ui.NewSignal(float32(296)), nui.SplitterOptions{Min: nui.Set[float32](230), Max: nui.Set[float32](380)}, func() {
		m.definitions(t, items)
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12), s.MinHeight(0), s.MinWidth(0)).Children(func() {
			// Keep the draft mounted when a preview arrives from another window.
			ui.Column().Hidden(editing).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Gap(12)).Children(func() {
				m.selection(t, items)
			})
			ui.DynamicOn(m.page.Get, func(p *page) {
				if p == nil {
					return
				}
				line(func() {
					button(t, locales.GrpcClose, lucide.ArrowLeft(), func() { m.show(nil) })
					ui.Text(p.set.Name).Style(s.FontWeight(600), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				})
				switch p.kind {
				case "sources":
					m.sources(t, p)
				case "preview":
					m.confirm(t, p)
				case "binding":
					m.binding(t, p)
				}
			})
		})
	}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (m *Manager) definitions(t nui.Theme, items *ui.Memo[[]protoservice.Set]) {
	list := ui.List(items.Get, func(set protoservice.Set) string { return set.ID }, func(set protoservice.Set, row ui.ListRow) {
		m.definitionRow(t, set, row)
	}).Select(m.selected).RowLabel(func(set protoservice.Set) string { return set.Name })
	list.Disabled(func() bool { return m.page.Get() != nil }).DimDisabled(false).Style(s.Width(s.Fill), s.Height(s.Fill))
	// Reveal newly imported definitions. After deleting the selected row use
	// its next neighbor, or the previous one at the end of the filtered list.
	ui.WatchFunc(items.Get, func(visible, previous []protoservice.Set) {
		if len(visible) == 0 || !list.Valid() {
			return
		}
		selected := m.selected.Peek()
		matches := func(set protoservice.Set) bool { return set.ID == selected }
		i := slices.IndexFunc(visible, matches)
		if i >= 0 && slices.ContainsFunc(previous, matches) {
			return
		}
		if i < 0 {
			i = 0
			if !slices.ContainsFunc(m.sets, matches) {
				i = min(max(0, slices.IndexFunc(previous, matches)), len(visible)-1)
			}
			m.selected.Set(visible[i].ID)
		}
		list.ScrollTo(i, 0)
	}, nil)
}

func (m *Manager) selection(t nui.Theme, items *ui.Memo[[]protoservice.Set]) {
	current := ui.NewMemoFunc(func() protoservice.Set {
		selected := m.selected.Get()
		for _, set := range items.Get() {
			if set.ID == selected {
				return set
			}
		}
		return protoservice.Set{}
	}, func(a, b protoservice.Set) bool { return a.ID == b.ID && a.Generation == b.Generation })
	ui.DynamicOn(func() string { return current.Get().ID }, func(id string) {
		if id != "" {
			m.detail(t, current)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			widgets.EmptyState(t, func() nui.EmptyOptions {
				if len(m.Sets()) == 0 {
					return nui.EmptyOptions{Icon: lucide.BookOpen(), Title: locales.GrpcNoDefinition()}
				}
				return nui.EmptyOptions{Icon: lucide.Search(), Title: locales.GrpcNoResults()}
			})
		})
	})
}

func (m *Manager) definitionRow(t nui.Theme, set protoservice.Set, row ui.ListRow) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(9, 10), s.Gap(5), t.Style(func(tok nui.Tokens) s.Attr {
		bg, hover := tok.Background, tok.Elevated
		if row.Selected() {
			bg = tok.Background.Mix(tok.Primary, 0.12)
			hover = bg
		}
		return s.Of(s.Background(bg), s.TextColor(tok.Highlighted), s.Hover(s.Background(hover)), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.Border))
	})).Children(func() {
		line(func() {
			ui.Text(set.Name).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.FontWeight(600))
			pending := func() bool {
				next := m.toggling.Get()
				return next != nil && next.ID == set.ID
			}
			enabled := widgets.EditValue(func() bool {
				if pending() {
					return m.toggling.Get().Enabled
				}
				return set.Enabled
			}, func(on bool) { m.setEnabled(set, on) })
			nui.Switch(t, enabled, func() nui.SwitchOptions {
				return nui.SwitchOptions{Size: nui.SM, Loading: pending()}
			}).DimDisabled(false).Label(func() string { return locales.GrpcEnableDefinition(set.Name) })
			label := func() string { return locales.GrpcDeleteDefinition(set.Name) }
			remove := nui.Button(t, "", func() nui.ButtonOptions {
				return nui.ButtonOptions{AccessibleLabel: label(), Leading: lucide.Trash(), Size: nui.XS, Square: true,
					Color: nui.Neutral, Variant: nui.Ghost, Loading: m.deleting.Get() == set.ID}
			}).OnClick(func() { m.remove(set) })
			nui.Tooltip(t, remove, label, nui.TooltipOptions{})
		})
		summary := func(icon *ui.SVG, label func() string, count int) {
			line(func() {
				ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color { return t.Get().Muted }))
				ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(func() s.Color { return t.Get().Toned }))
				if count > 1 {
					ui.Text("+" + strconv.Itoa(count-1)).Style(s.TextColor(func() s.Color { return t.Get().Muted }))
				}
			})
		}
		src := set.Source
		if src.ReflectionEndpoint != "" {
			summary(lucide.FileCode(), locales.GrpcReflection, 1)
		} else if len(src.Entries) > 0 {
			summary(lucide.FileCode(), func() string { return src.Entries[0] }, len(src.Entries))
		}
		summary(lucide.Globe(), func() string {
			if len(set.Bindings) == 0 {
				if set.AutoMatch {
					return locales.GrpcAutomatic()
				}
				return locales.GrpcNoBinding()
			}
			b := set.Bindings[0]
			if !b.Enabled {
				return locales.CommonDisabled() + " · " + b.Endpoint
			}
			return b.Endpoint
		}, len(set.Bindings))
		if len(set.Bindings) != 0 && set.Bindings[0].Scope != "" {
			summary(lucide.Network(), func() string { return set.Bindings[0].Scope }, 1)
		}
	})
}

func (m *Manager) detail(t nui.Theme, current *ui.Memo[protoservice.Set]) {
	// Only sync fields whose saved values changed. Independent writes to
	// bindings or the row switch must leave the draft in this form alone.
	name := ui.NewSignal("")
	auto := ui.NewSignal(false)
	ui.Watch(func() string { return current.Get().Name }, func(value, _ string) { name.Set(value) })
	ui.Watch(func() bool { return current.Get().AutoMatch }, func(value, _ bool) { auto.Set(value) })
	line(func() {
		input(t, name, locales.CommonName)
		m.saveButton(t, locales.CommonSave, func() {
			next := current.Peek().Clone()
			next.Name, next.AutoMatch = name.Peek(), auto.Peek()
			m.update(next)
		})
	})
	nui.Tabs(t, m.tab, func() []nui.TabItem {
		return []nui.TabItem{
			{ID: "services", Label: locales.GrpcMethods()},
			{ID: "sources", Label: locales.GrpcSources()},
			{ID: "bindings", Label: locales.GrpcBindings()},
		}
	}, func() nui.TabsOptions {
		return nui.TabsOptions{Label: locales.GrpcDefinition(), Size: nui.SM, Underline: true, Content: nui.Set(false)}
	}).Style(s.Width(s.Fill), s.NoShrink(true))
	// Rebuild the tab's lists when returning from an import or refresh.
	// The definition ID can stay the same even when its methods changed.
	ui.DynamicOn(func() string {
		if m.page.Get() != nil {
			return ""
		}
		return m.tab.Get()
	}, func(tab string) {
		switch tab {
		case "services":
			m.methods(t, current)
		case "sources":
			set := current.Peek()
			src := set.Source
			switch {
			case src.ReflectionEndpoint != "":
				hint(t, locales.GrpcDiscoveryFromTab)
				line(func() {
					ui.Text(src.ReflectionEndpoint).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
					m.requestButton(t, current, locales.GrpcRequest, "")
				})
			case len(src.Entries) > 0:
				hint(t, locales.GrpcRefreshHint)
				line(func() {
					button(t, locales.CommonRefresh, lucide.RefreshCw(), func() { m.editSources(current.Peek()) })
				})
			}
			files := append(slices.Clone(src.Roots), set.Summary.Files...)
			ui.Text(locales.GrpcFiles).Style(s.FontWeight(600))
			textList(t, files)
			if len(set.Summary.Packages) > 0 {
				ui.Text(locales.GrpcPackages).Style(s.FontWeight(600))
				textList(t, set.Summary.Packages)
			}
		case "bindings":
			hint(t, locales.GrpcBindingsHint)
			line(func() {
				nui.Checkbox(t, auto, func() nui.CheckboxOptions { return nui.CheckboxOptions{Label: locales.GrpcAutomatic(), Size: nui.SM} })
				primary(t, locales.GrpcNewBinding, func() { m.show(&page{kind: "binding", set: current.Peek(), binding: -1}) })
			})
			bindings := func() []protoschema.Binding { return current.Get().Bindings }
			ui.Show(func() bool { return len(bindings()) == 0 }, func() { hint(t, locales.GrpcNoBinding) })
			ui.List(bindings, func(b protoschema.Binding) string { return b.ID }, func(b protoschema.Binding, _ ui.ListRow) {
				line(func() {
					label := b.Endpoint + " " + b.Scope
					nui.Button(t, label, nui.ButtonOptions{Size: nui.SM, Color: nui.Neutral, Variant: nui.Ghost}).OnClick(func() {
						set := current.Peek()
						i := slices.IndexFunc(set.Bindings, func(v protoschema.Binding) bool { return v.ID == b.ID })
						m.show(&page{kind: "binding", set: set, binding: i})
					}).Style(s.Shrink(1), s.MinWidth(0))
					if !b.Enabled {
						ui.Text(locales.CommonDisabled)
					}
					button(t, locales.GrpcRemove, nil, func() {
						next := current.Peek().Clone()
						next.Bindings = slices.DeleteFunc(next.Bindings, func(v protoschema.Binding) bool { return v.ID == b.ID })
						m.update(next)
					})
				})
			}).RowHeight(42).Style(s.Width(s.Fill), s.Height(s.Fill))
		}
	})
}

func (m *Manager) requestButton(t nui.Theme, current *ui.Memo[protoservice.Set], label func() string, path string) {
	if m.Host.OpenRequest == nil {
		return
	}
	nui.Button(t, label, func() nui.ButtonOptions {
		set := current.Get()
		return nui.ButtonOptions{Leading: lucide.ArrowRight(), Size: nui.SM, Color: nui.Neutral, Variant: nui.Outline,
			Disabled: !set.Enabled || set.Problem != ""}
	}).OnClick(func() { m.Host.OpenRequest(current.Peek().Ref(), path) })
}

func (m *Manager) methods(t nui.Theme, current *ui.Memo[protoservice.Set]) {
	set := current.Peek()
	if set.Problem != "" {
		ui.Text(set.Problem)
		return
	}
	if len(set.Summary.Methods) == 0 {
		textList(t, set.Summary.Messages)
		return
	}
	rows := func() []protoschema.Method {
		query := strings.ToLower(strings.TrimSpace(m.search.Get()))
		if query == "" {
			return set.Summary.Methods
		}
		var matched []protoschema.Method
		for _, method := range set.Summary.Methods {
			if strings.Contains(strings.ToLower(method.Path+" "+method.Input+" "+method.Output), query) {
				matched = append(matched, method)
			}
		}
		if len(matched) == 0 {
			return set.Summary.Methods
		}
		return matched
	}
	ui.List(rows, func(method protoschema.Method) string { return method.Path }, func(method protoschema.Method, _ ui.ListRow) {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(5), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return t.Get().Border })).Children(func() {
			line(func() {
				ui.Text(method.Path).Style(s.MinWidth(0), s.Grow(1), s.SingleLine(true), s.FontWeight(600))
				m.requestButton(t, current, locales.GrpcOpenRequest, method.Path)
			})
			ui.Text(func() string { return Shape(method) + "    " + method.Input + " → " + method.Output }).Style(s.TextColor(func() s.Color { return t.Get().Muted }), s.SingleLine(true))
		})
	}).RowHeight(78).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
}

func textList(t nui.Theme, items []string) {
	ui.List(func() []string { return items }, func(v string) string { return v }, func(v string, _ ui.ListRow) {
		ui.Text(v).Style(s.Width(s.Fill), s.SingleLine(true), s.TextColor(func() s.Color { return t.Get().Toned }))
	}).RowHeight(26).Style(s.Width(s.Fill), s.MinHeight(0), s.Grow(1), s.Basis(0))
}

func (m *Manager) binding(t nui.Theme, p *page) {
	b := protoschema.Binding{Enabled: true}
	if p.binding >= 0 {
		b = p.set.Bindings[p.binding]
	}
	endpoint, scope := ui.NewSignal(b.Endpoint), ui.NewSignal(b.Scope)
	enabled := ui.NewSignal(b.Enabled)
	line(func() { input(t, endpoint, locales.GrpcBindTarget).AutoFocus() })
	line(func() { input(t, scope, locales.GrpcScope) })
	line(func() {
		nui.Switch(t, enabled, func() nui.SwitchOptions { return nui.SwitchOptions{Label: locales.CommonEnabled(), Size: nui.SM} })
		m.saveButton(t, locales.CommonSave, func() {
			next := p.set.Clone()
			b.Endpoint, b.Scope, b.Enabled = strings.TrimSpace(endpoint.Peek()), strings.TrimSpace(scope.Peek()), enabled.Peek()
			if p.binding < 0 {
				next.Bindings = append(next.Bindings, b)
			} else {
				next.Bindings[p.binding] = b
			}
			m.update(next)
		})
	})
}
