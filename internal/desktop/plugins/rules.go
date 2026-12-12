package plugins

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type ruleDraft struct {
	id              string
	method, pattern *ui.Signal[string]
	enabled         *ui.Signal[bool]
	dirty           bool
}

type rulesPane struct {
	drafts map[string]*ruleDraft
	err    *ui.Signal[string]
}

func newRulesPane() *rulesPane {
	return &rulesPane{drafts: map[string]*ruleDraft{}, err: ui.NewSignal("")}
}

func rulesSignature(plugin *store.Plugin) string {
	var text strings.Builder
	text.WriteString(plugin.ID)
	for _, rule := range plugin.Rules {
		fmt.Fprintf(&text, "|%s:%d", rule.ID, rule.UpdatedAt)
	}
	return text.String()
}

func (r *rulesPane) sync(plugin *store.Plugin) {
	live := make(map[string]*ruleDraft, len(plugin.Rules))
	for _, rule := range plugin.Rules {
		draft := r.drafts[rule.ID]
		if draft == nil {
			draft = &ruleDraft{id: rule.ID, method: ui.NewSignal(rule.Method), pattern: ui.NewSignal(rule.URLPattern), enabled: ui.NewSignal(rule.Enabled)}
		} else if !draft.dirty {
			draft.method.Set(rule.Method)
			draft.pattern.Set(rule.URLPattern)
			draft.enabled.Set(rule.Enabled)
		}
		live[rule.ID] = draft
	}
	r.drafts = live
}

func (r *rulesPane) report(err error) {
	if err != nil {
		r.err.Set(err.Error())
	}
}

func (r *rulesPane) build(theme nui.Theme, v *View, id string, read func() *store.Plugin) {
	plugins := v.Data.Plugins
	ui.Watch(read, func(plugin, _ *store.Plugin) { r.sync(plugin) })
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(6, 10), s.Gap(8)).Children(func() {
		ui.Text(locales.PythonPluginsRulesHint).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Grow(1), s.Basis(0), s.MinWidth(0))
		nui.Button(theme, locales.PythonPluginsAddRule, func() nui.ButtonOptions {
			return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Size: nui.XS, Leading: lucide.Plus(), Loading: plugins.IsMutating("rule:create:" + id)}
		}).OnClick(func() {
			r.err.Set("")
			plugins.CreateRule(id, func(_ *store.PluginRule, err error) { r.report(err) })
		})
	})
	message(theme, r.err.Get)
	ui.Show(func() bool { return len(read().Rules) == 0 }, func() {
		widgets.EmptyState(theme, func() nui.EmptyOptions {
			return nui.EmptyOptions{Icon: lucide.Route(), Title: locales.PythonPluginsNoRules()}
		})
	})
	widgets.ReorderList(func() widgets.ReorderRows {
		plugin := read()
		rows := widgets.ReorderRows{Revision: rulesSignature(plugin)}
		for _, rule := range plugin.Rules {
			rows.Keys = append(rows.Keys, rule.ID)
		}
		if !plugins.IsMutating("rule:reorder:" + id) {
			rows.Movable = len(rows.Keys)
		}
		return rows
	}, func(key string, item ui.ListRow) {
		if d := r.drafts[key]; d != nil {
			r.row(theme, v, id, item, d)
		}
	}, func(ids []string) {
		r.err.Set("")
		plugins.ReorderRules(id, ids, r.report)
	}, s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (r *rulesPane) row(theme nui.Theme, v *View, id string, item ui.ListRow, d *ruleDraft) {
	plugins := v.Data.Plugins
	number := func() string { return strconv.Itoa(item.Index() + 1) }
	busy := func() bool { return plugins.IsMutating("rule:update:" + id + ":" + d.id) }
	save := func() {
		if busy() || plugins.SelectedPluginID != id || r.drafts[d.id] != d {
			return
		}
		r.err.Set("")
		d.dirty = false
		input := pythonpluginservice.UpdateRuleInput{Enabled: d.enabled.Peek(), Method: d.method.Peek(), URLPattern: d.pattern.Peek()}
		plugins.UpdateRule(id, d.id, input, func(_ *store.PluginRule, err error) {
			if err != nil {
				d.dirty = true
				r.report(err)
			}
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(ruleRowHeight), s.Align(s.Center), s.Gap(6), s.Padding(0, 10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().BorderMuted }), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		edit := func(value *ui.Signal[string], method bool, attrs ...s.Attr) ui.Element {
			return ui.Box().Style(attrs...).Children(func() {
				draft := widgets.EditValue(value.Get, func(next string) {
					if method {
						next = strings.ToUpper(next)
					}
					d.dirty = true
					value.Set(next)
				})
				nui.Input(theme, draft, func() nui.InputOptions {
					o := nui.InputOptions{Size: nui.SM, Disabled: busy(), OnSubmit: func(string) { save() }}
					if method {
						o.Label = "Method " + number()
					} else {
						o.Label = "URL pattern " + number()
						o.Placeholder = locales.PythonPluginsRulePatternPlaceholder()
					}
					return o
				}).DimDisabled(false).Style(s.Width(s.Fill))
			})
		}
		method := edit(d.method, true, s.Width(100), s.NoShrink(true))
		pattern := edit(d.pattern, false, s.Grow(1), s.Basis(0), s.MinWidth(0))
		ui.Watch(func() bool { return method.FocusWithin() || pattern.FocusWithin() }, func(focused, was bool) {
			if was && !focused && d.dirty {
				save()
			}
		})
		toggle := widgets.EditValue(d.enabled.Get, func(next bool) { d.enabled.Set(next); save() })
		nui.Switch(theme, toggle, func() nui.SwitchOptions { return nui.SwitchOptions{Size: nui.SM, Disabled: busy(), Loading: busy()} }).DimDisabled(false).Label(func() string { return locales.CommonEnabled() + " rule " + number() })
		remove := nui.Button(theme, "", func() nui.ButtonOptions {
			return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Error, Size: nui.XS, Square: true, Leading: lucide.Trash(), AccessibleLabel: locales.PythonPluginsDeleteRule() + " " + number(), Loading: plugins.IsMutating("rule:delete:" + id + ":" + d.id)}
		}).OnClick(func() { r.err.Set(""); plugins.DeleteRule(id, d.id, r.report) })
		nui.Tooltip(theme, remove, locales.PythonPluginsDeleteRule, nui.TooltipOptions{})
	})
}
