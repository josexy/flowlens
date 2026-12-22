// Package ruleview builds what the Rewrite Rules and Breakpoints sections
// share: the rule list, the page around a rule's form, the delete dialog, and
// the prompt about unsaved rules before quitting.
package ruleview

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// RowHeight is the minimum rule row pitch, scaled with the app font size.
const RowHeight float32 = 80

// Host is what a rule section needs from the rest of the application.
type Host struct {
	// Kbds returns the keys of a command.
	Kbds func(commandID string) []string
	// Select shows the section.
	Select func()
}

// Kind is what one kind of rule adds to the shared list and page.
type Kind[R any] struct {
	// Icon marks the page header and empty states.
	Icon func() *ui.SVG
	// Title, EnableAll, NoRules, and QuitTitle return the section's copy.
	Title, EnableAll, NoRules, QuitTitle func() string
	// Search, when set, returns the text the search box matches. By default it
	// matches the name and URL pattern.
	Search func(rule *R) string
	// Badges builds the kind's badges in a rule row.
	Badges func(theme nui.Theme, rule func() *R)
	// Tools, when set, builds controls under the master switch.
	Tools func(theme nui.Theme)
	// Form builds the editor of a draft.
	Form func(theme nui.Theme, draft *store.RuleDraft[R])
	// FieldError, when set, returns the message of the kind's own field
	// problem.
	FieldError func(code string) string
}

// View is a rule section's sidebar, page, and prompts.
type View[R any, P ruleset.Ptr[R]] struct {
	Kind Kind[R]
	// Store returns the rules on show.
	Store      func() *store.RuleStore[R, P]
	Host       Host
	Dispatcher *shortcuts.Dispatcher

	search      *ui.Signal[string]
	localOrder  []string
	remove      deleteDialog
	prompt      *QuitPrompt
	quitting    *ui.Signal[bool]
	initialized *store.RuleStore[R, P]
}

// New returns a rule section of a window.
func New[R any, P ruleset.Ptr[R]](kind Kind[R], rules func() *store.RuleStore[R, P], host Host, dispatcher *shortcuts.Dispatcher) *View[R, P] {
	return &View[R, P]{Kind: kind, Store: rules, Host: host, Dispatcher: dispatcher, search: ui.NewSignal(""), remove: deleteDialog{open: ui.NewSignal(false)}, quitting: ui.NewSignal(false)}
}

// ensureInitialized loads the store the first time the section is built. The
// quit prompt reads it without loading it.
func (v *View[R, P]) ensureInitialized() *store.RuleStore[R, P] {
	rules := v.Store()
	if v.initialized != rules {
		ui.Watch(rules.Observe, func(_, _ uint64) {
			if v.initialized != rules {
				v.initialized = rules
				rules.Initialize()
			}
		})
	}
	return rules
}

func (v *View[R, P]) matches(rule *R, query string) bool {
	if query == "" {
		return true
	}
	var text string
	if v.Kind.Search != nil {
		text = v.Kind.Search(rule)
	} else {
		m := P(rule).RuleMeta()
		text = m.Name + "\n" + m.URLPattern
	}
	return strings.Contains(strings.ToLower(text), query)
}

// Rows returns the rows in display order: those the search matches, in the
// order being saved, if any.
func (v *View[R, P]) Rows() []store.RuleRow[R] {
	v.Store().Observe()
	rows := v.Store().Rows()
	query := strings.ToLower(strings.TrimSpace(v.search.Get()))
	filtered := make([]store.RuleRow[R], 0, len(rows))
	for _, row := range rows {
		if v.matches(row.Rule, query) {
			filtered = append(filtered, row)
		}
	}
	if v.localOrder == nil {
		return filtered
	}
	position := func(key string) int {
		if index := slices.Index(v.localOrder, key); index >= 0 {
			return index
		}
		return len(v.localOrder) + 1
	}
	slices.SortStableFunc(filtered, func(a, b store.RuleRow[R]) int { return position(a.Key) - position(b.Key) })
	return filtered
}

// Sidebar builds the rule list.
func (v *View[R, P]) Sidebar(theme nui.Theme) {
	rules := v.ensureInitialized()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(6), s.Padding(8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(v.Kind.Title).Style(apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
				ui.Row().Style(s.Gap(2)).Children(func() {
					refresh := nui.Button(theme, "", func() nui.ButtonOptions {
						rules.Observe()
						return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: lucide.RefreshCw(), AccessibleLabel: locales.RewriteRulesRefresh(), Loading: rules.Loading, Disabled: rules.Busy()}
					}).DimDisabled(false).OnClick(func() { rules.Refresh(true, nil) })
					nui.Tooltip(theme, refresh, locales.RewriteRulesRefresh, nui.TooltipOptions{})
					create := nui.Button(theme, "", func() nui.ButtonOptions {
						rules.Observe()
						return nui.ButtonOptions{Variant: nui.Soft, Color: nui.Primary, Size: nui.XS, Square: true, Leading: lucide.Plus(), AccessibleLabel: locales.RewriteRulesNewRule(), Disabled: rules.Busy() || !rules.Ready()}
					}).DimDisabled(false).OnClick(v.create)
					nui.Tooltip(theme, create, locales.RewriteRulesNewRule, nui.TooltipOptions{})
				})
			})
			v.ruleSwitch(theme, "", nil)
			if v.Kind.Tools != nil {
				v.Kind.Tools(theme)
			}
			nui.Input(theme, v.search, func() nui.InputOptions {
				return nui.InputOptions{Label: locales.RewriteRulesSearch(), Placeholder: locales.RewriteRulesSearch(), Leading: lucide.Search(), Size: nui.SM}
			}).Style(s.Width(s.Fill))
		})
		type listing struct {
			rows widgets.ReorderRows
			byID map[string]store.RuleRow[R]
		}
		data := ui.NewMemo(func() *listing {
			rows := v.Rows()
			next := &listing{byID: make(map[string]store.RuleRow[R], len(rows))}
			next.rows.Revision = strconv.FormatInt(rules.State.Revision, 10)
			enabled := strings.TrimSpace(v.search.Get()) == "" && rules.Ready() && !rules.Busy()
			for _, row := range rows {
				next.byID[row.Key] = row
				next.rows.Keys = append(next.rows.Keys, row.Key)
				if enabled && row.Saved != nil {
					next.rows.Movable++
				}
			}
			return next
		})
		ui.Show(func() bool { return len(data.Get().rows.Keys) == 0 }, func() {
			widgets.EmptyState(theme, func() nui.EmptyOptions {
				rules.Observe()
				text := v.Kind.NoRules()
				if rules.Loading {
					text = locales.RewriteRulesLoading()
				} else if strings.TrimSpace(v.search.Get()) != "" {
					text = locales.RewriteRulesNoSearchResults()
				}
				return nui.EmptyOptions{Icon: v.Kind.Icon(), Title: text}
			})
		})
		widgets.ReorderList(func() widgets.ReorderRows { return data.Get().rows }, func(key string, _ ui.ListRow) {
			v.row(theme, key, func() store.RuleRow[R] { return data.Get().byID[key] })
		}, func(ids []string) {
			v.localOrder = ids
			rules.Reorder(ids, func(bool) { v.localOrder = nil })
		}, s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(6, 0))
	})
}

func (v *View[R, P]) create() {
	v.Store().Create(locales.RewriteRulesNewName())
	if v.Host.Select != nil {
		v.Host.Select()
	}
}

func (v *View[R, P]) selectRule(key string) {
	v.Store().Select(key)
	if v.Host.Select != nil {
		v.Host.Select()
	}
}

func (v *View[R, P]) row(theme nui.Theme, key string, read func() store.RuleRow[R]) {
	c := ui.Current()
	rules := v.Store()
	rule := func() *R {
		if r := read().Rule; r != nil {
			return r
		}
		return new(R)
	}
	name := func() string {
		if text := P(rule()).RuleMeta().Name; text != "" {
			return text
		}
		return locales.RewriteRulesNewName()
	}
	selected := func() bool { rules.Observe(); return rules.SelectedID == key }
	box := ui.ButtonBase().Role(ui.RoleGroup).Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Width(s.Fill), s.Height(func() float32 { return max(RowHeight, apptheme.TextSize(c, RowHeight)) }), s.Padding(6, 6, 6, 4), s.Gap(2), s.BorderWidth(0, 0, 0, 3), s.Dynamic(func() s.Attr {
		t := theme.Get()
		if selected() {
			return s.Of(s.BorderColor(t.Primary), s.Background(t.Primary.Alpha(.1).Over(t.Background)))
		}
		return s.Of(s.BorderColor(s.Transparent), s.Background(t.Background), s.Hover(s.Background(t.Elevated)))
	})).FocusRing(true).AccessSelected(selected).Label(name).OnClick(func() { v.selectRule(key) })
	box.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(name).Style(s.SingleLine(true), s.Shrink(1), apptheme.FontSize(14), s.FontWeight(500), s.TextColor(func() s.Color { return theme.Get().Highlighted }), s.MinWidth(0))
				ui.Show(func() bool { rules.Observe(); return rules.IsDirty(key) }, func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3), s.Background(func() s.Color { return theme.Get().Primary })).Label(locales.RewriteRulesUnsaved)
				})
			})
			v.ruleSwitch(theme, key, read)
		})
		ui.Text(func() string { return P(rule()).RuleMeta().URLPattern }).Style(s.SingleLine(true), apptheme.FontSize(12), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Muted }))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
			v.Kind.Badges(theme, rule)
			ui.Show(func() bool { return read().Saved == nil }, func() {
				ui.Text(locales.RewriteRulesDraft).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
		})
	})
}

// The pending value is local to its switch. Changes reported by the
// backend, including a rollback, do not start another write.
func (v *View[R, P]) ruleSwitch(theme nui.Theme, key string, read func() store.RuleRow[R]) {
	rules := v.Store()
	kind := store.RuleMutationEnabled
	if read != nil {
		kind = store.RuleMutationRuleEnabled
	}
	loading := func() bool {
		rules.Observe()
		return rules.Pending != nil && rules.Pending.Kind == kind && rules.Pending.ID == key
	}
	unavailable := func() bool {
		rules.Observe()
		if read == nil {
			return !rules.Ready()
		}
		saved := read().Saved
		return saved == nil || P(saved).RuleMeta().UnavailableReason != ""
	}
	enabled := widgets.EditValue(func() bool {
		if loading() {
			return rules.Pending.Enabled
		}
		if read == nil {
			return rules.State.Enabled
		}
		return read().Saved != nil && P(read().Saved).RuleMeta().Enabled
	}, func(on bool) {
		if unavailable() || rules.Busy() {
			return
		}
		if read == nil {
			rules.SetEnabled(on, func(bool) {})
		} else {
			rules.SetRuleEnabled(key, on, func(bool) {})
		}
	})
	button := nui.Switch(theme, enabled, func() nui.SwitchOptions {
		o := nui.SwitchOptions{Disabled: unavailable() || rules.Busy(), Loading: loading()}
		if read == nil {
			o.Label = v.Kind.EnableAll()
		} else {
			o.Size = nui.SM
		}
		return o
	}).DimDisabled(false).Style(s.Opacity(func() float32 {
		if unavailable() {
			return .5
		}
		return 1
	}))
	if read != nil {
		button.Label(func() string {
			if r := read().Rule; r != nil {
				return locales.RewriteRulesEnableRule(P(r).RuleMeta().Name)
			}
			return ""
		})
	}
}

// Field binds a field to the active rule. A save may change the rule ID
// while preserving the editable pointer and the input's undo history.
func Field[T comparable, R any, P ruleset.Ptr[R]](rules *store.RuleStore[R, P], rule *R, value *T) *ui.Signal[T] {
	return widgets.EditValue(func() T { rules.Observe(); return *value }, func(next T) {
		if rules.SelectedRule() == rule {
			*value = next
			rules.DraftChanged(rule)
		}
	})
}

func (v *View[R, P]) canSave() bool {
	rules := v.Store()
	rules.Observe()
	draft := rules.SelectedDraft()
	return draft != nil && rules.IsDirty(rules.SelectedID) && !draft.Conflict && P(draft.Rule).RuleMeta().UnavailableReason == ""
}

func (v *View[R, P]) save() { v.Store().Save("", func(store.RuleSaveResult) {}) }

func (v *View[R, P]) declareShortcut() {
	rules := v.Store()
	v.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.AppSave,
		When: func() bool {
			draft := rules.SelectedDraft()
			return !rules.Busy() && draft != nil && !draft.Conflict
		},
		Run: v.save,
	})
}

// Content mounts the selected editor. Changing metadata or committing a
// new ID keeps the same editable object. Reverting supplies a new one.
func (v *View[R, P]) Content(theme nui.Theme) {
	rules := v.ensureInitialized()
	v.declareShortcut()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		v.header(theme)
		alert(theme, nui.Error, func() string { rules.Observe(); return rules.Error })
		ui.Show(v.conflicted, func() { v.conflictBanner(theme) })
		alert(theme, nui.Error, func() string {
			rules.Observe()
			if r := rules.SelectedRule(); r != nil {
				return P(r).RuleMeta().UnavailableReason
			}
			return ""
		})
		ui.DynamicOn(func() *R { rules.Observe(); return rules.SelectedRule() }, func(rule *R) {
			if rule != nil {
				draft := rules.SelectedDraft()
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() { v.Kind.Form(theme, draft) })
				return
			}
			ui.DynamicOn(func() bool { rules.Observe(); return rules.Loading }, func(loading bool) {
				if loading {
					ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
						widgets.Spinner(theme)
						ui.Text(locales.RewriteRulesLoading).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
					})
					return
				}
				widgets.EmptyState(theme, func() nui.EmptyOptions {
					return nui.EmptyOptions{Icon: v.Kind.Icon(), Title: locales.RewriteRulesEmptyTitle(), Description: locales.RewriteRulesEmptyDescription(), Actions: func() {
						nui.Button(theme, locales.RewriteRulesNewRule, func() nui.ButtonOptions {
							rules.Observe()
							return nui.ButtonOptions{Leading: lucide.Plus(), Disabled: rules.Busy() || !rules.Ready()}
						}).OnClick(v.create)
					}}
				})
			})
		})
	})
	v.buildDelete(theme)
}

func alert(theme nui.Theme, color nui.Color, read func() string) {
	message := ui.NewMemo(read)
	ui.Show(func() bool { return message.Get() != "" }, func() {
		nui.Alert(theme, func() nui.AlertOptions {
			return nui.AlertOptions{Description: message.Get(), Color: color, Variant: nui.Subtle}
		}).Style(s.Width(s.Fill), s.NoShrink(true))
	})
}

func (v *View[R, P]) conflicted() bool {
	rules := v.Store()
	rules.Observe()
	draft := rules.SelectedDraft()
	return draft != nil && draft.Conflict
}

// ActionOpacity dims unavailable actions. Temporary write guards only block input.
func ActionOpacity(available func() bool) s.Attr {
	return s.Opacity(func() float32 {
		if !available() {
			return .5
		}
		return 1
	})
}

func (v *View[R, P]) header(theme nui.Theme) {
	rules := v.Store()
	title := func() string {
		rules.Observe()
		if r := rules.SelectedRule(); r != nil && P(r).RuleMeta().Name != "" {
			return P(r).RuleMeta().Name
		}
		return v.Kind.Title()
	}
	dirty := func() bool { rules.Observe(); return rules.IsDirty(rules.SelectedID) }
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(36), s.NoShrink(true), s.Align(s.Center), s.Gap(6), s.Padding(4, 8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Icon(v.Kind.Icon()).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Primary }))
		ui.Text(title).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
		ui.Show(dirty, func() {
			nui.Badge(theme, locales.RewriteRulesUnsaved, nui.BadgeOptions{Color: nui.Warning, Variant: nui.Soft})
		})
		canRevert := func() bool { return dirty() || v.conflicted() }
		nui.Button(theme, locales.RewriteRulesRevert, func() nui.ButtonOptions {
			return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Disabled: !canRevert() || rules.Busy()}
		}).DimDisabled(false).Style(ActionOpacity(canRevert)).OnClick(func() { rules.Revert("") })
		save := nui.Button(theme, locales.CommonSave, func() nui.ButtonOptions {
			rules.Observe()
			saving := rules.Pending != nil && rules.Pending.Kind == store.RuleMutationSave && rules.Pending.ID == rules.SelectedID
			return nui.ButtonOptions{Leading: lucide.Save(), Loading: saving, Disabled: rules.Busy() || !v.canSave()}
		}).DimDisabled(false).Style(ActionOpacity(v.canSave)).OnClick(v.save)
		nui.Tooltip(theme, save, locales.CommonSave, func() nui.TooltipOptions {
			var kbds []string
			if v.Host.Kbds != nil {
				kbds = v.Host.Kbds(shortcuts.AppSave)
			}
			return nui.TooltipOptions{Kbds: kbds}
		})
		canDelete := func() bool { rules.Observe(); return rules.SelectedDraft() != nil }
		nui.Button(theme, "", func() nui.ButtonOptions {
			return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Error, Square: true, Leading: lucide.Trash(), AccessibleLabel: locales.RewriteRulesDelete(), Disabled: !canDelete() || rules.Busy()}
		}).DimDisabled(false).Style(ActionOpacity(canDelete)).OnClick(v.askDelete)
	})
}

func (v *View[R, P]) conflictBanner(theme nui.Theme) {
	rules := v.Store()
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(8), s.Padding(12), s.Background(func() s.Color { return theme.Get().Warning.Alpha(.1) }), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Warning.Alpha(.3) })).Children(func() {
		ui.Text(locales.RewriteRulesConflict).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Warning }), s.Width(s.Fill))
		ui.Row().Style(s.Gap(8)).Children(func() {
			action := func(label func() string, color nui.Color, run func(string)) {
				nui.Button(theme, label, func() nui.ButtonOptions {
					rules.Observe()
					return nui.ButtonOptions{Variant: nui.Outline, Color: color, Size: nui.XS, Disabled: rules.Busy()}
				}).DimDisabled(false).OnClick(func() { run("") })
			}
			action(locales.RewriteRulesKeepDraft, nui.Warning, rules.AcceptConflict)
			action(locales.RewriteRulesLoadSaved, nui.Neutral, rules.Revert)
		})
	})
}

// FieldError returns the message of a field problem code, or "".
func (v *View[R, P]) FieldError(code string) string {
	switch code {
	case "":
		return ""
	case store.RuleErrorNameRequired:
		return locales.RewriteRulesValidationNameRequired()
	case store.RuleErrorNameTooLong:
		return locales.RewriteRulesValidationNameTooLong()
	case store.RuleErrorURLRequired:
		return locales.RewriteRulesValidationUrlRequired()
	case store.RuleErrorURLTooLong:
		return locales.RewriteRulesValidationUrlTooLong()
	}
	if v.Kind.FieldError != nil {
		return v.Kind.FieldError(code)
	}
	return ""
}

type deleteDialog struct {
	open     *ui.Signal[bool]
	id, name string
	dirty    bool
}

func (v *View[R, P]) askDelete() {
	rules := v.Store()
	r := rules.SelectedRule()
	if r == nil || rules.Busy() {
		return
	}
	d := &v.remove
	d.id, d.name, d.dirty = rules.SelectedID, P(r).RuleMeta().Name, rules.IsDirty(rules.SelectedID)
	d.open.Set(true)
}

func (v *View[R, P]) buildDelete(theme nui.Theme) {
	rules, d := v.Store(), &v.remove
	busy := func() bool { rules.Observe(); return rules.Busy() }
	nui.Modal(theme, d.open, func() nui.ModalOptions {
		return nui.ModalOptions{Title: locales.RewriteRulesDelete(), Width: nui.Set[float32](460), Dismissible: nui.Set(!busy()), Close: &nui.ButtonOptions{Disabled: busy()}, Footer: func(palette nui.Theme) {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				nui.Button(palette, locales.CommonCancel, func() nui.ButtonOptions {
					return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Disabled: busy()}
				}).OnClick(func() { d.open.Set(false) })
				nui.Button(palette, locales.CommonDelete, func() nui.ButtonOptions {
					return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Error, Disabled: busy()}
				}).OnClick(func() {
					rules.Remove(d.id, func(removed bool) {
						if removed {
							d.open.Set(false)
						}
					})
				})
			})
		}}
	}, func(palette nui.Theme) {
		v.Dispatcher.NoteModal()
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text(func() string {
				if d.dirty {
					return locales.RewriteRulesDeleteDirty(d.name)
				}
				return locales.RewriteRulesDeleteConfirm(d.name)
			}).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return palette.Get().Text }), s.Width(s.Fill))
			v.errors(palette)
		})
	})
}

func (v *View[R, P]) errors(theme nui.Theme) {
	alert(theme, nui.Error, func() string { rules := v.Store(); rules.Observe(); return rules.Error })
	alert(theme, nui.Warning, func() string {
		if v.conflicted() {
			return locales.RewriteRulesConflict()
		}
		return ""
	})
}
