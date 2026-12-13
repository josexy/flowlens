package plugins

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/pythonapi"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// helpWidth is the help panel's width, as 1.0.5's.
const helpWidth float32 = 420

// Help is the Python API reference, which slides over the window from its
// right edge.
type Help struct {
	Workbench *store.WorkbenchStore
	Notifier  *widgets.Notifier
	// Locale returns the language on show.
	Locale func() string
	// Context identifies what the panel was opened for; it closes when that
	// changes.
	Context func() string

	tab, query *ui.Signal[string]
	details    *ui.Signal[[]string]
}

func NewHelp(workbench *store.WorkbenchStore, notifier *widgets.Notifier, locale func() string) *Help {
	return &Help{Workbench: workbench, Notifier: notifier, Locale: locale, tab: ui.NewSignal("quickstart"), query: ui.NewSignal(""), details: ui.NewSignalFunc([]string(nil), nil)}
}

// Visible reports whether the panel is open.
func (h *Help) Visible() bool { h.Workbench.Observe(); return h.Workbench.PythonHelpScope != "" }

func (h *Help) copy(c *ui.Context, text, success string) {
	c.WriteClipboard(text)
	h.Notifier.Success(success)
}

// Build keeps the header fixed. Scope and language changes replace the
// localized contents without closing the native panel.
func (h *Help) Build(theme nui.Theme) {
	c := ui.Current()
	// Outside clicks and Escape clear the workbench scope before the
	// slideover fades out. Keep the laid-out page for those exit frames.
	shownScope := ui.NewSignal("")
	type location struct{ scope, context string }
	ui.Watch(func() location {
		h.Workbench.Observe()
		loc := location{scope: h.Workbench.PythonHelpScope}
		if loc.scope != "" && h.Context != nil {
			loc.context = h.Context()
		}
		return loc
	}, func(next, last location) {
		if next.scope == "" {
			return
		}
		shownScope.Set(next.scope)
		if last.scope == "" {
			h.tab.Set("quickstart")
			h.query.Set("")
			return
		}
		if next.context != last.context {
			h.Workbench.ClosePythonHelp()
		}
	})
	open := widgets.EditValue(h.Visible, func(on bool) {
		if !on {
			h.Workbench.ClosePythonHelp()
		}
	})
	type page struct{ scope, locale string }
	current := func() page {
		c.Locale()
		return page{shownScope.Get(), h.Locale()}
	}
	nui.Slideover(theme, open, func() nui.SlideoverOptions {
		messages := pythonapi.MessagesFor(current().locale)
		return nui.SlideoverOptions{Side: nui.SideRight, Extent: nui.Set(helpWidth), ModalOptions: nui.ModalOptions{
			Title: messages.Title, Description: messages.Version, CloseLabel: messages.Close, CloseButton: nui.Set(false), OnClose: h.Workbench.ClosePythonHelp,
			Header: func(palette nui.Theme) {
				ui.DynamicOn(current, func(p page) { h.header(palette, p.scope, pythonapi.MessagesFor(p.locale)) })
			},
			Decoration: nui.Decoration{Slots: nui.Slots{nui.Header: s.Padding(12, 16), nui.Body: s.Of(s.Padding(16), s.Gap(16))}},
		}}
	}, func(palette nui.Theme) {
		ui.DynamicOn(current, func(p page) {
			messages := pythonapi.MessagesFor(p.locale)
			ui.DynamicOn(h.tab.Get, func(tab string) {
				if tab == "reference" {
					h.reference(palette, p.locale, messages)
					return
				}
				h.quickstart(palette, p.scope, messages)
			})
		})
	})
}

// header shows the title, the scope with the prompt to copy, and the tabs,
// which stay in place as the body scrolls.
func (h *Help) header(theme nui.Theme, scope string, messages *pythonapi.Messages) {
	c := ui.Current()
	scopeLabel := messages.Global
	if scope == pythonapi.ScopeInline {
		scopeLabel = messages.Inline
	}
	ui.Column().Key("help-head").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(12)).Children(func() {
		ui.Row().Key("title-row").Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
			ui.Column().Key("title").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(messages.Title).Style(apptheme.FontSize(14), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Highlighted })).Role(ui.RoleHeading).Level(2)
				ui.Text(messages.Version).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
			nui.Button(theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: lucide.X(), AccessibleLabel: messages.Close}).Style(s.NoShrink(true)).OnClick(h.Workbench.ClosePythonHelp)
		})
		ui.Row().Key("scope").Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Wrap(true)).Children(func() {
			nui.Badge(theme, scopeLabel, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft, Size: nui.SM})
			nui.Button(theme, messages.CopyContext, nui.ButtonOptions{Size: nui.SM, Leading: lucide.Copy()}).OnClick(func() {
				h.copy(c, pythonapi.SystemPrompt(scope, h.Locale()), messages.CopiedContext)
			})
		})
		nui.Tabs(theme, h.tab, []nui.TabItem{{ID: "quickstart", Label: messages.Quickstart}, {ID: "reference", Label: messages.Reference}}, nui.TabsOptions{Label: messages.Title, Size: nui.SM, Content: nui.Set(false)})
	})
}

func (h *Help) quickstart(theme nui.Theme, scope string, messages *pythonapi.Messages) {
	ui.Column().Key("quickstart").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(20)).Children(func() {
		ui.Text(messages.Start.AIHint).Key("hint").Style(apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
		edit, enable := messages.Start.Global.Edit, messages.Start.Global.Enable
		if scope == pythonapi.ScopeInline {
			edit, enable = messages.Start.Inline.Edit, messages.Start.Inline.Enable
		}
		ui.Column().Key("steps").Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			for index, step := range []pythonapi.Step{messages.Start.Runtime, edit, enable} {
				ui.Row().Key(index).Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
					ui.Text(strconv.Itoa(index+1)).Style(s.Width(16), s.NoShrink(true), apptheme.FontSize(14), s.LineHeight(20.0/14.0), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Primary }))
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(step.Title).Style(apptheme.FontSize(14), s.LineHeight(20.0/14.0), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Highlighted }), s.Width(s.Fill))
						ui.Text(step.Text).Style(apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
					})
				})
			}
		})
		ui.Column().Key("essentials").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text(messages.Start.EssentialsTitle).Style(apptheme.FontSize(14), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
			helpBullets(theme, messages.Start.Essentials)
		})
		nui.Accordion(theme, h.details, []nui.AccordionItem{
			{ID: "template", Label: messages.MinimalTemplate, Content: func(palette nui.Theme) {
				h.template(palette, messages)
			}},
			{ID: "runtime", Label: messages.RuntimeDetails, Content: func(palette nui.Theme) {
				helpBullets(palette, messages.RuntimeSummary)
			}},
		}, nui.AccordionOptions{Multiple: true, Collapsible: nui.Set(true)})
	})
}

func helpBullets(theme nui.Theme, items []string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		for index, text := range items {
			ui.Row().Key(index).Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(6)).Children(func() {
				ui.Text("•").Style(s.Width(8), s.NoShrink(true), apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Muted }))
				ui.Text(text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Toned }))
			})
		}
	})
}

func (h *Help) template(theme nui.Theme, messages *pythonapi.Messages) {
	c := ui.Current()
	nui.Card(theme, nui.CardOptions{
		Variant: nui.Subtle,
		Header: func() {
			ui.Row().Key("toolbar").Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
				nui.Button(theme, messages.CopyTemplate, nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Leading: lucide.Copy()}).OnClick(func() { h.copy(c, pythonapi.MinimalScript(), messages.CopiedTemplate) })
			})
		},
		Decoration: nui.Decoration{Slots: nui.Slots{nui.Header: s.Padding(4, 8), nui.Body: s.Padding(0)}},
	}, func() {
		// Preserve Python indentation and blank lines without wrapping code.
		script := strings.TrimRight(pythonapi.MinimalScript(), "\n")
		height := func() float32 { return float32(strings.Count(script, "\n")+1)*apptheme.TextSize(c, 12)*1.5 + 24 }
		ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(height)).Children(func() {
			ui.Text(script).Selectable().Style(s.NoWrap(true), s.NoShrink(true), s.Padding(12), apptheme.FontSize(12), s.LineHeight(1.5), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Text }))
		})
	}).Style(s.Width(s.Fill))
}

func (h *Help) reference(theme nui.Theme, locale string, messages *pythonapi.Messages) {
	nui.Input(theme, h.query, nui.InputOptions{Label: messages.Search, Placeholder: messages.Search, Leading: lucide.Search(), Size: nui.SM}).Style(s.Width(s.Fill))
	ui.Text(messages.ProvidedHint).Style(apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
	ui.DynamicOn(h.query.Get, func(query string) {
		groups := pythonapi.Groups(locale, query)
		if len(groups) == 0 {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Align(s.Center), s.Justify(s.Center), s.Gap(4)).Children(func() {
				ui.Text(messages.NoResults).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Text }))
				ui.Text(messages.NoResultsHint).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
			return
		}
		var expanded []string
		items := make([]nui.AccordionItem, 0, len(groups))
		for _, group := range groups {
			if strings.TrimSpace(query) != "" {
				expanded = append(expanded, group.Name)
			}
			items = append(items, nui.AccordionItem{ID: group.Name, Label: group.Name, Content: func(palette nui.Theme) { groupBody(palette, group, messages) }})
		}
		nui.Accordion(theme, ui.NewSignalFunc(expanded, nil), items, nui.AccordionOptions{Multiple: true, Collapsible: nui.Set(true)})
	})
}

func groupBody(theme nui.Theme, group pythonapi.Group, messages *pythonapi.Messages) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		tag := messages.Provided
		switch {
		case group.Name == "Hooks":
			tag = messages.Hook
		case group.Importable:
			tag = messages.Importable
		}
		ui.Row().Key("tag").Style(s.Width(s.Fill)).Children(func() {
			nui.Badge(theme, tag, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Outline, Size: nui.SM})
		})
		if summary := messages.GroupSummaries[group.Name]; summary != "" {
			ui.Text(summary).Key("summary").Style(apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
		}
		if group.Note != "" {
			ui.Text(messages.UsageNotes+": "+group.Note).Key("note").Style(apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Toned }), s.Width(s.Fill))
		}
		for index, entry := range group.Entries {
			item := ui.Column().Key(index).Style(s.Width(s.Fill), s.Gap(6), s.Padding(8, 0, 8, 0))
			if index > 0 {
				item.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().BorderMuted }))
			}
			item.Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
					ui.Text(strings.TrimSuffix(entry.Signature, "  # read-only")).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(12), s.LineHeight(1.5), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Text })).Selectable()
					label := messages.Method
					switch entry.Kind {
					case "property":
						label = messages.Readonly
						if entry.Writable {
							label = messages.Writable
						}
					case "constructor":
						label = messages.Constructor
					case "hook":
						label = messages.Hook
					}
					nui.Badge(theme, label, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft, Size: nui.SM}).Style(s.NoShrink(true))
				})
				ui.Text(entry.Description).Style(apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill)).Selectable()
				if len(entry.Parameters) > 0 {
					ui.Text(messages.Parameters+": "+strings.Join(entry.Parameters, ", ")).Style(apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Toned }), s.Width(s.Fill))
				}
				if entry.ReturnType != "" {
					ui.Text(messages.Returns+": "+entry.ReturnType).Style(apptheme.FontSize(13), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Toned }), s.Width(s.Fill))
				}
			})
		}
	})
}
