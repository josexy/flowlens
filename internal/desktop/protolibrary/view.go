package protolibrary

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
		return nui.ButtonOptions{Size: nui.SM, Color: nui.Primary, Leading: lucide.Save(), Loading: m.saving.Get()}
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
func input(t nui.Theme, value *ui.Signal[string], label func() string) {
	nui.Input(t, value, func() nui.InputOptions { return nui.InputOptions{Label: label(), Placeholder: label(), Size: nui.SM} }).Style(s.MinWidth(0), s.Grow(1), s.Basis(0))
}

func (m *Manager) Build(t nui.Theme) {
	ui.OnCleanup(func() { m.jobs.Cancel(m.job()) })
	nui.Modal(t, m.open, func() nui.ModalOptions {
		return nui.ModalOptions{Title: locales.GrpcLibrary(), Width: nui.Set(float32(940)), Dismissible: nui.Set(!m.saving.Get()), CloseLabel: locales.CommonClose(), Close: &nui.ButtonOptions{Disabled: m.saving.Get()}, OnClose: m.close}
	}, func(t nui.Theme) {
		if m.Host.NoteModal != nil {
			m.Host.NoteModal()
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(494), s.MinHeight(0), s.Gap(10)).Children(func() {
			ui.Show(func() bool { return m.problem.Get() != "" }, func() {
				nui.Alert(t, func() nui.AlertOptions {
					return nui.AlertOptions{Description: m.problem.Get(), Color: nui.Error, Variant: nui.Soft}
				}).Style(s.Width(s.Fill), s.MaxHeight(108))
			})
			ui.Show(func() bool { return m.busy.Get() && !m.saving.Get() }, func() {
				line(func() {
					widgets.Spinner(t)
					button(t, locales.CommonCancel, nil, func() { m.show(nil) })
				})
			})
			ui.Column().Disabled(m.busy.Get).DimDisabled(false).Busy(m.busy.Get).Style(s.Gap(12), s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				ui.DynamicOn(m.page.Get, func(p *page) {
					if p == nil {
						m.browse(t)
						return
					}
					line(func() {
						button(t, locales.GrpcClose, lucide.ArrowLeft(), func() { m.show(nil) })
						ui.Text(p.set.Name).Style(s.FontWeight(600), s.SingleLine(true), s.MinWidth(0))
					})
					switch p.kind {
					case "sources":
						m.sources(t, p)
					case "preview":
						m.confirm(t, p)
					case "binding":
						m.binding(t, p)
					case "remove":
						ui.Text(locales.GrpcRemoveWarning).Style(s.Width(s.Fill))
						ui.Text(func() string {
							return fmt.Sprintf("%s %d   ·   %s %d", locales.GrpcBindings(), len(p.set.Bindings), locales.GrpcReferences(), p.references)
						})
						nui.Button(t, locales.CommonDelete, func() nui.ButtonOptions {
							return nui.ButtonOptions{Color: nui.Error, Leading: lucide.Trash(), Loading: m.saving.Get()}
						}).DimDisabled(false).OnClick(func() {
							m.run(func(ctx context.Context) (protoservice.Set, error) {
								return protoservice.Set{}, m.Library.Remove(ctx, p.set.ID, p.set.Generation)
							})
						})
					}
				})
			})
		})
	})
}

func (m *Manager) browse(t nui.Theme) {
	line(func() {
		nui.Input(t, m.search, func() nui.InputOptions {
			return nui.InputOptions{Label: locales.GrpcSearch(), Placeholder: locales.GrpcSearch(), Leading: lucide.Search(), Size: nui.SM, Clearable: true, ClearLabel: locales.CommonClear()}
		}).Style(s.MinWidth(0), s.Grow(1), s.Basis(0))
		button(t, locales.GrpcImportFiles, lucide.FileCode(), func() { m.choose(Files) })
		button(t, locales.GrpcImportDirectory, lucide.FolderPlus(), func() { m.choose(Directory) })
	})
	items := ui.NewMemoFunc(m.filtered, nil)
	ui.Row().Style(s.Gap(14), s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Basis(0)).Children(func() {
		ui.List(items.Get, func(set protoservice.Set) string { return set.ID }, func(set protoservice.Set, row ui.ListRow) {
			definitionRow(t, set, row)
		}).Select(m.selected).RowLabel(func(set protoservice.Set) string { return set.Name }).
			Style(s.Width(262), s.Shrink(1), s.Height(s.Fill), s.BorderWidth(1), s.Radius(6), s.BorderColor(func() s.Color { return t.Get().Border }))
		pane(func() {
			current := ui.NewMemoFunc(func() protoservice.Set {
				selected := m.selected.Get()
				visible := items.Get()
				if len(visible) == 0 {
					return protoservice.Set{}
				}
				i := slices.IndexFunc(visible, func(item protoservice.Set) bool { return item.ID == selected })
				return visible[max(0, i)]
			}, func(a, b protoservice.Set) bool { return a.ID == b.ID && a.Generation == b.Generation })
			ui.DynamicOn(func() string { return current.Get().ID }, func(id string) {
				if id == "" {
					hint(t, func() string {
						if len(m.Sets()) == 0 {
							return locales.GrpcNoDefinition()
						}
						return locales.GrpcNoResults()
					})
					return
				}
				m.detail(t, current)
			})
		})
	})
}

func definitionRow(t nui.Theme, set protoservice.Set, row ui.ListRow) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(9, 10), s.Gap(5), t.Style(func(tok nui.Tokens) s.Attr {
		bg := tok.Background
		if row.Selected() {
			bg = tok.Elevated
		}
		return s.Of(s.Background(bg), s.TextColor(tok.Highlighted), s.Hover(s.Background(tok.Elevated)), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.Border))
	})).Children(func() {
		line(func() {
			name := ui.Text(set.Name).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.FontWeight(600))
			nui.Tooltip(t, name, set.Name, nui.TooltipOptions{})
			if set.Enabled {
				nui.Badge(t, locales.CommonEnabled, nui.BadgeOptions{Size: nui.SM, Color: nui.Success, Variant: nui.Soft})
			} else {
				nui.Badge(t, locales.CommonDisabled, nui.BadgeOptions{Size: nui.SM, Color: nui.Neutral, Variant: nui.Soft})
			}
		})
		summary := func(icon *ui.SVG, label func() string, count int) {
			line(func() {
				ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color { return t.Get().Muted }))
				text := ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(func() s.Color { return t.Get().Toned }))
				nui.Tooltip(t, text, label, nui.TooltipOptions{})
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
	// A save advances the generation without replacing the form or its lists.
	name := ui.NewSignal("")
	enabled, auto := ui.NewSignal(false), ui.NewSignal(false)
	ui.WatchFunc(current.Get, func(set, _ protoservice.Set) {
		name.Set(set.Name)
		enabled.Set(set.Enabled)
		auto.Set(set.AutoMatch)
	}, nil)
	line(func() {
		input(t, name, locales.CommonName)
		nui.Switch(t, enabled, nui.SwitchOptions{Size: nui.SM}).Label(locales.CommonEnabled)
		m.saveButton(t, locales.CommonSave, func() {
			next := current.Peek().Clone()
			next.Name, next.Enabled, next.AutoMatch = name.Peek(), enabled.Peek(), auto.Peek()
			m.update(next)
		})
		button(t, locales.CommonDelete, lucide.Trash(), func() { m.remove(current.Peek()) })
	})
	line(func() {
		for _, tab := range []struct {
			id    string
			label func() string
		}{
			{"services", locales.GrpcMethods}, {"sources", locales.GrpcSources}, {"bindings", locales.GrpcBindings},
		} {
			nui.Button(t, tab.label, func() nui.ButtonOptions {
				opts := nui.ButtonOptions{Size: nui.SM, Color: nui.Neutral, Variant: nui.Ghost}
				if m.tab.Get() == tab.id {
					opts.Color, opts.Variant = nui.Primary, nui.Soft
				}
				return opts
			}).OnClick(func() { m.tab.Set(tab.id) })
		}
	})
	ui.DynamicOn(m.tab.Get, func(tab string) {
		switch tab {
		case "services":
			m.methods(t, current.Peek())
		case "sources":
			set := current.Peek()
			src := set.Source
			switch {
			case src.ReflectionEndpoint != "":
				hint(t, locales.GrpcDiscoveryFromTab)
				line(func() {
					ui.Text(src.ReflectionEndpoint)
					if m.Host.OpenRequest != nil {
						button(t, locales.GrpcRequest, lucide.ArrowRight(), func() { m.close(); m.Host.OpenRequest(set.Ref(), "") })
					}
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

func (m *Manager) methods(t nui.Theme, set protoservice.Set) {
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
				if m.Host.OpenRequest != nil {
					button(t, locales.GrpcOpenRequest, lucide.ArrowRight(), func() { m.close(); m.Host.OpenRequest(set.Ref(), method.Path) })
				}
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
	line(func() { input(t, endpoint, locales.GrpcBindTarget) })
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
