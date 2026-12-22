package networkconditions

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/ruleview"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func line(build func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(build)
}
func fill() s.Attr { return s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0)) }
func hint(t nui.Theme, text func() string) {
	ui.Text(text).Style(s.Width(s.Fill), theme.FontSize(12), s.TextColor(func() s.Color { return t.Get().Muted }))
}
func segment(t nui.Theme, label func() string, active func() bool, click func()) {
	nui.Button(t, label, func() nui.ButtonOptions {
		o := nui.ButtonOptions{Size: nui.SM, Color: nui.Neutral, Variant: nui.Ghost}
		if active() {
			o.Color = nui.Primary
			o.Variant = nui.Soft
		}
		return o
	}).AccessSelected(active).OnClick(click)
}
func (v *View) Build(frame widgets.WindowFrame, config func() nui.AppConfig) {
	t := theme.Begin(config)
	c := v.store
	ui.Watch(c.Observe, func(_, _ uint64) {
		if d := v.draft.Peek(); !v.Dirty() && (d == nil || d.revision != c.Applied.Revision) {
			v.revert()
		}
	})
	busy := func() bool { c.Observe(); return !c.Ready() }
	frame.BuildPage(t, func(t nui.Theme) {
		ui.Column().Style(s.Width(s.Fill), s.Padding(14, 18), s.Gap(8), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return t.Get().Border })).Children(func() {
			line(func() {
				ui.Icon(lucide.Gauge()).Style(s.Width(20), s.Height(20), s.TextColor(func() s.Color { return t.Get().Primary }))
				ui.Text(locales.NetworkTitle).Style(theme.FontSize(18), s.FontWeight(600), fill())
				enabled := widgets.EditValue(func() bool { c.Observe(); return c.Applied.Enabled }, func(on bool) {
					if !c.Ready() {
						return
					}
					action := "off"
					if on {
						action = "on"
					}
					current := v.draft.Peek()
					c.Quick(action, func(ok bool) {
						if ok && !v.closed && current != nil && current == v.draft.Peek() && current.revision == c.Applied.Revision-1 {
							current.revision = c.Applied.Revision
							v.version.Set(v.version.Peek() + 1)
						}
					})
				})
				// Failed writes keep the same applied value. An equality-filtered
				// value binding alone cannot undo the attempted toggle.
				ui.Watch(c.Observe, func(_, _ uint64) {
					if !c.Saving {
						enabled.Set(c.Applied.Enabled)
					}
				})
				nui.Switch(t, enabled, func() nui.SwitchOptions {
					return nui.SwitchOptions{Label: locales.ToolbarRulesEnable(), Disabled: busy()}
				}).DimDisabled(false)
			})
			hint(t, func() string {
				c.Observe()
				if c.Applied.Revision < 0 {
					if c.Loading {
						return locales.AppLoading()
					}
					return locales.RewriteRulesUnavailable()
				}
				return logic.ConditionSummary(c.Applied, true)
			})
		})
		ui.Show(func() bool { c.Observe(); return c.Error != "" }, func() {
			nui.Alert(t, func() nui.AlertOptions {
				c.Observe()
				return nui.AlertOptions{Description: c.Error, Color: nui.Error, Variant: nui.Soft}
			}).Style(s.Width(s.Fill), s.MaxHeight(80))
		})
		conflict := ui.NewMemo(v.conflict)
		ui.Show(conflict.Get, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(8, 16), s.Gap(10), s.Background(func() s.Color { return t.Get().Warning.Alpha(.1) })).Children(func() {
				ui.Text(locales.NetworkConflict).Style(fill(), theme.FontSize(12))
				nui.Button(t, locales.RewriteRulesKeepDraft, nui.ButtonOptions{Size: nui.SM, Color: nui.Warning, Variant: nui.Subtle}).OnClick(func() { v.draft.Peek().revision = c.Applied.Revision; v.change() })
			})
		})
		ui.Column().Disabled(busy).DimDisabled(false).Style(s.Width(s.Fill), fill()).Children(func() {
			ui.DynamicOn(v.draft.Get, func(d *draft) {
				if d == nil {
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Padding(10, 16), s.NoShrink(true)).Children(func() {
					for _, key := range []string{conditions.Global, conditions.ByRules} {
						label := locales.CommonGlobal
						if key == conditions.ByRules {
							label = locales.NetworkRules
						}
						segment(t, label, func() bool { v.version.Get(); return d.mode == key }, func() {
							if d.mode != key {
								d.mode = key
								v.change()
							}
						})
					}
				})
				ui.Show(func() bool { v.version.Get(); return d.mode == conditions.Global }, func() {
					formPane(t, func() { v.profile(t, &d.global) })
				}, func() { v.rules(t, d) })
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.NoShrink(true), s.Gap(10), s.Padding(12, 18), s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return t.Get().Border })).Children(func() {
			ui.Text(func() string {
				if v.applying.Get() {
					return locales.NetworkSaving()
				}
				if v.dirty.Get() {
					return locales.RewriteRulesUnsaved()
				}
				return ""
			}).Style(fill(), theme.FontSize(12), s.TextColor(func() s.Color { return t.Get().Toned }))
			canRevert := v.dirty.Get
			canApply := func() bool { return v.dirty.Get() && !conflict.Get() }
			nui.Button(t, locales.RewriteRulesRevert, func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Disabled: busy() || !canRevert()}
			}).DimDisabled(false).Style(ruleview.ActionOpacity(canRevert)).OnClick(v.revert)
			nui.Button(t, locales.CommonApply, func() nui.ButtonOptions {
				return nui.ButtonOptions{Leading: lucide.Check(), Disabled: busy() || !canApply(), Loading: v.applying.Get()}
			}).DimDisabled(false).Style(ruleview.ActionOpacity(canApply)).OnClick(func() { v.apply(nil) })
		})
	})
	v.confirm.Build(t)
}

func formPane(t nui.Theme, build func()) {
	ui.ScrollView().Style(fill(), s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return t.Get().Background })).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(9), s.Padding(12, 18)).Children(build)
	})
}
func (v *View) rules(t nui.Theme, d *draft) {
	ui.Row().Style(s.Width(s.Fill), fill(), s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return t.Get().Border })).Children(func() {
		ui.Column().Style(s.Width(225), s.NoShrink(true), s.Height(s.Fill), s.MinHeight(0), s.BorderWidth(0, 1, 0, 0), s.BorderColor(func() s.Color { return t.Get().Border })).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(10), s.Gap(6), s.Align(s.Center)).Children(func() {
				nui.Input(t, v.search, func() nui.InputOptions {
					return nui.InputOptions{Label: locales.RewriteRulesSearch(), Placeholder: locales.RewriteRulesSearch(), Leading: lucide.Search(), Size: nui.SM}
				}).Style(fill())
				nui.Button(t, "", func() nui.ButtonOptions {
					return nui.ButtonOptions{AccessibleLabel: locales.RewriteRulesNewRule(), Leading: lucide.Plus(), Square: true, Size: nui.SM}
				}).OnClick(func() { v.add(d) })
			})
			widgets.ReorderList(func() widgets.ReorderRows {
				v.version.Get()
				q := strings.ToLower(strings.TrimSpace(v.search.Get()))
				rows := widgets.ReorderRows{Revision: strconv.FormatInt(d.revision, 10)}
				for _, r := range d.rows {
					if strings.Contains(strings.ToLower(r.rule.Name+" "+r.rule.Method+" "+r.rule.URLPattern), q) {
						rows.Keys = append(rows.Keys, r.key)
					}
				}
				if q == "" {
					rows.Movable = len(rows.Keys)
				}
				return rows
			}, func(id string, _ ui.ListRow) {
				r := d.row(id)
				if r == nil {
					return
				}
				selected := func() bool { return d.selected.Get() == r }
				name := func() string { v.version.Get(); return r.rule.Name }
				ui.ButtonBase().Role(ui.RoleGroup).Label(name).AccessSelected(selected).FocusRing(true).OnClick(func() { d.selected.Set(r) }).Style(s.Width(s.Fill), s.Height(68), s.Direction(s.Vertical), s.Align(s.Stretch), s.Padding(10), s.Gap(5), t.Style(func(k nui.Tokens) s.Attr {
					if selected() {
						return s.Of(s.Background(k.Primary.Alpha(.13)), s.TextColor(k.Primary))
					}
					return s.Of(s.Background(k.Background), s.Hover(s.Background(k.Elevated)))
				})).Children(func() {
					line(func() {
						ui.Text(name).Style(fill(), s.SingleLine(true), s.FontWeight(600))
						enabled := widgets.EditValue(func() bool { v.version.Get(); return r.rule.Enabled }, func(value bool) { r.rule.Enabled = value; v.change() })
						nui.Switch(t, enabled, nui.SwitchOptions{Size: nui.SM, Disabled: r.rule.UnavailableReason != ""}).Label(func() string { return locales.RewriteRulesEnableRule(name()) })
					})
					ui.Text(func() string {
						v.version.Get()
						if r.rule.UnavailableReason != "" {
							return locales.RewriteRulesUnavailable()
						}
						return r.rule.Method + "  " + r.rule.URLPattern
					}).Style(s.SingleLine(true), theme.FontSize(12), s.TextColor(func() s.Color { return t.Get().Muted }))
				})
			}, func(keys []string) {
				next := make([]*ruleDraft, 0, len(keys))
				for _, id := range keys {
					next = append(next, d.row(id))
				}
				d.rows = next
				v.change()
			}, fill(), s.Width(s.Fill))
		})
		ui.DynamicOn(d.selected.Get, func(r *ruleDraft) {
			if r == nil {
				formPane(t, func() {
					hint(t, locales.NetworkRuleHint)
					nui.Button(t, locales.RewriteRulesNewRule, nui.ButtonOptions{Leading: lucide.Plus()}).OnClick(func() { v.add(d) })
				})
				return
			}
			formPane(t, func() {
				line(func() {
					ui.Text(locales.NetworkRuleHint).Style(fill(), theme.FontSize(12), s.TextColor(func() s.Color { return t.Get().Muted }))
					for _, step := range []int{-1, 1} {
						label, icon := locales.RewriteRulesMoveUp, lucide.ArrowUp()
						if step == 1 {
							label, icon = locales.RewriteRulesMoveDown, lucide.ArrowDown()
						}
						nui.Button(t, "", func() nui.ButtonOptions {
							v.version.Get()
							idx := slices.Index(d.rows, r) + step
							return nui.ButtonOptions{AccessibleLabel: label(), Leading: icon, Size: nui.SM, Variant: nui.Ghost, Color: nui.Neutral, Disabled: idx < 0 || idx >= len(d.rows) || v.search.Get() != ""}
						}).OnClick(func() {
							i := slices.Index(d.rows, r)
							j := i + step
							d.rows[i], d.rows[j] = d.rows[j], d.rows[i]
							v.change()
						})
					}
					nui.Button(t, "", func() nui.ButtonOptions {
						return nui.ButtonOptions{Leading: lucide.Trash(), AccessibleLabel: locales.RewriteRulesDelete(), Size: nui.SM, Variant: nui.Ghost, Color: nui.Error}
					}).OnClick(func() { v.remove(d, r) })
				})
				if r.rule.UnavailableReason != "" {
					ui.Text(r.rule.UnavailableReason).Style(s.Width(s.Fill))
					return
				}
				v.matchFields(t, r)
				v.profile(t, &r.form)
			})
		})
	})
}
