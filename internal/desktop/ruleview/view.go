// Package ruleview builds what the Rewrite Rules and Breakpoints sections
// share: the rule list, the page around a rule's form, the delete dialog, and
// the prompt about unsaved rules before quitting.
package ruleview

import (
	"slices"
	"strconv"
	"strings"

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
	// Key prefixes the section's element keys, such as "rewrite".
	Key string
	// Icon marks the page header and empty states.
	Icon func() *ui.SVG
	// Title, EnableAll, NoRules, and QuitTitle return the section's copy.
	Title, EnableAll, NoRules, QuitTitle func() string
	// Search, when set, returns the text the search box matches. By default it
	// matches the name and URL pattern.
	Search func(rule *R) string
	// Badges builds the kind's badges in a rule row.
	Badges func(c *ui.Context, theme nui.Theme, rule *R)
	// Tools, when set, builds controls under the master switch.
	Tools func(c *ui.Context, theme nui.Theme)
	// Form builds the editor of a draft.
	Form func(c *ui.Context, theme nui.Theme, draft *store.RuleDraft[R])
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

	search      string
	list        widgets.ReorderListState
	localOrder  []string
	remove      deleteDialog
	prompt      *QuitPrompt
	seenRule    *R
	seenContent *R
	initialized *store.RuleStore[R, P]
}

// New returns a rule section of a window.
func New[R any, P ruleset.Ptr[R]](kind Kind[R], rules func() *store.RuleStore[R, P], host Host, dispatcher *shortcuts.Dispatcher) *View[R, P] {
	return &View[R, P]{Kind: kind, Store: rules, Host: host, Dispatcher: dispatcher}
}

// ensureInitialized loads the store the first time the section is built. The
// quit prompt reads it without loading it.
func (v *View[R, P]) ensureInitialized() *store.RuleStore[R, P] {
	rules := v.Store()
	if v.initialized != rules {
		v.initialized = rules
		rules.Initialize()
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
	rows := v.Store().Rows()
	query := strings.ToLower(strings.TrimSpace(v.search))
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
func (v *View[R, P]) Sidebar(c *ui.Context, theme nui.Theme) {
	rules := v.ensureInitialized()
	// Pending writes block further mutations without dimming every control.
	// Only the active control shows loading; unavailable controls still dim.
	ui.Column(c.Key(v.Kind.Key + "-sidebar")).Fill().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Shrink(0).Gap(6).Padding(8).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, v.Kind.Title()).FontSize(apptheme.TextSize(c, 14)).FontWeight(600).TextColor(theme.Highlighted)
				ui.Row(c).Gap(2).Children(func() {
					refresh := nui.Button(c.Key("refresh"), theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: lucide.RefreshCw(), AccessibleLabel: locales.RewriteRulesRefresh(), Loading: rules.Loading, Disabled: rules.Busy()}).DimDisabled(false)
					if !rules.Busy() {
						refresh.OnClick(func() { rules.Refresh(true, nil) })
					}
					nui.Tooltip(c, theme, refresh, locales.RewriteRulesRefresh(), nui.TooltipOptions{})
					disabled := rules.Busy() || !rules.Ready()
					create := nui.Button(c.Key("new"), theme, "", nui.ButtonOptions{Variant: nui.Soft, Color: nui.Primary, Size: nui.XS, Square: true, Leading: lucide.Plus(), AccessibleLabel: locales.RewriteRulesNewRule(), Disabled: disabled}).DimDisabled(!rules.Ready())
					if !disabled {
						create.OnClick(v.create)
					}
					nui.Tooltip(c, theme, create, locales.RewriteRulesNewRule(), nui.TooltipOptions{})
				})
			})
			enabled := rules.State.Enabled
			loading := rules.Pending != nil && rules.Pending.Kind == store.RuleMutationEnabled
			if loading {
				enabled = rules.Pending.Enabled
			}
			before := enabled
			nui.Switch(c.Key("enable-all"), theme, &enabled, nui.SwitchOptions{Label: v.Kind.EnableAll(), Disabled: rules.Busy() || !rules.Ready(), Loading: loading}).DimDisabled(!rules.Ready())
			if enabled != before {
				rules.SetEnabled(enabled, func(bool) {})
			}
			if v.Kind.Tools != nil {
				v.Kind.Tools(c, theme)
			}
			nui.Input(c.Key("search"), theme, &v.search, nui.InputOptions{Label: locales.RewriteRulesSearch(), Placeholder: locales.RewriteRulesSearch(), Leading: lucide.Search(), Size: nui.SM}).FillWidth()
		})
		rows := v.Rows()
		if len(rows) == 0 {
			v.emptyList(c, theme)
		}
		reorderable := strings.TrimSpace(v.search) == "" && rules.Ready()
		usable := reorderable && !rules.Busy()
		v.list.Build(c.Key("rules"), savedIDs(rows), strconv.FormatInt(rules.State.Revision, 10), usable, len(rows), func(ids []string) {
			v.localOrder = ids
			rules.Reorder(ids, func(bool) { v.localOrder = nil })
		}).FillWidth().Grow(1).Basis(0).MinHeight(0).PaddingY(6).
			ItemKey(func(index int) any { return rows[index].Key }).Rows(func(item ui.ListRow) {
			v.row(item.Context, theme, rows[item.Index], reorderable)
		})
	})
}

func (v *View[R, P]) emptyList(c *ui.Context, theme nui.Theme) {
	switch {
	case v.Store().Loading:
		ui.Row(c.Key("loading")).FillWidth().Height(96).Center().Children(func() {
			ui.Text(c, locales.RewriteRulesLoading()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Muted)
		})
	case strings.TrimSpace(v.search) != "":
		widgets.EmptyState(c.Key("empty"), theme, nui.EmptyOptions{Icon: v.Kind.Icon(), Title: locales.RewriteRulesNoSearchResults()})
	default:
		widgets.EmptyState(c.Key("empty"), theme, nui.EmptyOptions{Icon: v.Kind.Icon(), Title: v.Kind.NoRules()})
	}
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

func (v *View[R, P]) row(c *ui.Context, theme nui.Theme, row store.RuleRow[R], reorderable bool) {
	rules := v.Store()
	rule := P(row.Rule).RuleMeta()
	selected := rules.SelectedID == row.Key
	name := rule.Name
	if name == "" {
		name = locales.RewriteRulesNewName()
	}
	box := ui.ButtonBase(c.Key(row.Key)).Role(ui.RoleGroup).Column().AlignItems(ui.Stretch).Justify(ui.Start).FillWidth().Height(max(RowHeight, apptheme.TextSize(c, RowHeight))).Padding(6, 6, 6, 4).Gap(2).FocusRing(true).AccessSelected(selected).Label(name)
	box.BorderWidth(0, 0, 0, 3).BorderColor(ui.Transparent).Background(theme.Background)
	switch {
	case selected:
		box.BorderColor(theme.Primary).Background(theme.Primary.Alpha(0.1).Over(theme.Background))
	case box.Hovered():
		box.Background(theme.Elevated)
	}
	if row.Saved == nil {
		// Drafts keep their position and cannot initiate a native row drag.
		box.Dragged()
	}
	box.OnClick(func() { v.selectRule(row.Key) })
	box.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Box(c.Key("grip")).Shrink(0).Disabled(rules.Busy()).DimDisabled(false).Children(func() {
				widgets.ReorderGrip(c, theme, "drag "+rule.Name, reorderable && row.Saved != nil)
			})
			ui.Row(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, name).SingleLine().Shrink(1).FontSize(apptheme.TextSize(c, 14)).FontWeight(500).TextColor(theme.Highlighted).MinWidth(0)
				if rules.IsDirty(row.Key) {
					ui.Box(c.Key("dirty")).Size(6, 6).Shrink(0).Radius(3).Background(theme.Primary).Label(locales.RewriteRulesUnsaved())
				}
			})
			v.ruleSwitch(c, theme, row)
		})
		ui.Text(c, rule.URLPattern).SingleLine().FontSize(apptheme.TextSize(c, 12)).Font(theme.MonoFont).TextColor(theme.Muted)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
			v.Kind.Badges(c, theme, row.Rule)
			if row.Saved == nil {
				ui.Text(c, locales.RewriteRulesDraft()).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted)
			}
		})
	})
}

func (v *View[R, P]) ruleSwitch(c *ui.Context, theme nui.Theme, row store.RuleRow[R]) {
	rules := v.Store()
	var saved *ruleset.Meta
	if row.Saved != nil {
		saved = P(row.Saved).RuleMeta()
	}
	enabled := saved != nil && saved.Enabled
	loading := rules.Pending != nil && rules.Pending.Kind == store.RuleMutationRuleEnabled && rules.Pending.ID == row.Key
	if loading {
		enabled = rules.Pending.Enabled
	}
	before := enabled
	unavailable := saved == nil || saved.UnavailableReason != ""
	nui.Switch(c.Key("enabled"), theme, &enabled, nui.SwitchOptions{Size: nui.SM, Disabled: unavailable || rules.Busy(), Loading: loading}).DimDisabled(unavailable).Label(locales.RewriteRulesEnableRule(P(row.Rule).RuleMeta().Name))
	if enabled != before {
		rules.SetRuleEnabled(row.Key, enabled, func(bool) {})
	}
}

func savedIDs[R any](rows []store.RuleRow[R]) []string {
	var ids []string
	for _, row := range rows {
		if row.Saved != nil {
			ids = append(ids, row.Key)
		}
	}
	return ids
}

func (v *View[R, P]) canSave() bool {
	rules := v.Store()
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

// clearErrorOnEdit forgets a shown error once the draft changes.
func (v *View[R, P]) clearErrorOnEdit() {
	rules := v.Store()
	rule := rules.SelectedRule()
	if rule == nil {
		v.seenRule, v.seenContent = nil, nil
		return
	}
	if rule != v.seenRule || v.seenContent == nil {
		v.seenRule, v.seenContent = rule, rules.CloneRule(*rule)
		return
	}
	if !rules.SameContent(*rule, *v.seenContent) {
		v.seenContent = rules.CloneRule(*rule)
		rules.Error = ""
	}
}

// Content builds the page of the selected rule.
func (v *View[R, P]) Content(c *ui.Context, theme nui.Theme) {
	rules := v.ensureInitialized()
	v.declareShortcut()
	v.clearErrorOnEdit()
	draft := rules.SelectedDraft()
	ui.Column(c.Key(v.Kind.Key + "-page")).Fill().MinHeight(0).Background(theme.Background).Children(func() {
		v.header(c, theme, draft)
		if rules.Error != "" {
			pageAlert(c, theme, "error", rules.Error, nui.Error)
		}
		if draft != nil && draft.Conflict {
			v.conflictBanner(c, theme)
		}
		if draft != nil {
			if reason := P(draft.Rule).RuleMeta().UnavailableReason; reason != "" {
				pageAlert(c, theme, "unavailable", reason, nui.Error)
			}
		}
		switch {
		case draft != nil:
			ui.Scroll(c.Key(draft.EditorKey)).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
				v.Kind.Form(c, theme, draft)
			})
		case rules.Loading:
			ui.Row(c.Key("loading")).FillWidth().Grow(1).Basis(0).Center().Gap(8).Children(func() {
				widgets.Spinner(c, theme)
				ui.Text(c, locales.RewriteRulesLoading()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Muted)
			})
		default:
			v.emptyPage(c, theme)
		}
	})
	v.buildDelete(c, theme)
}

func pageAlert(c *ui.Context, theme nui.Theme, key, text string, color nui.Color) {
	ui.Box(c.Key(key)).FillWidth().Shrink(0).Children(func() {
		nui.Alert(c, theme, nui.AlertOptions{Description: text, Color: color, Variant: nui.Subtle})
	})
}

func (v *View[R, P]) emptyPage(c *ui.Context, theme nui.Theme) {
	rules := v.Store()
	ui.Column(c.Key("empty")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		nui.Empty(c, theme, nui.EmptyOptions{
			Icon: v.Kind.Icon(), Title: locales.RewriteRulesEmptyTitle(), Description: locales.RewriteRulesEmptyDescription(),
			Actions: func() {
				disabled := rules.Busy() || !rules.Ready()
				button := nui.Button(c.Key("create"), theme, locales.RewriteRulesNewRule(), nui.ButtonOptions{Leading: lucide.Plus(), Disabled: disabled})
				if !disabled {
					button.OnClick(v.create)
				}
			},
		}).Grow(1).Basis(0)
	})
}

func (v *View[R, P]) header(c *ui.Context, theme nui.Theme, draft *store.RuleDraft[R]) {
	rules := v.Store()
	title := v.Kind.Title()
	if draft != nil {
		if name := P(draft.Rule).RuleMeta().Name; name != "" {
			title = name
		}
	}
	ui.Row(c.Key(v.Kind.Key+"-header")).FillWidth().MinHeight(36).Shrink(0).AlignItems(ui.Center).Gap(6).Padding(4, 8).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
		ui.Icon(c, v.Kind.Icon()).Size(16, 16).Shrink(0).TextColor(theme.Primary)
		ui.Text(c, title).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(apptheme.TextSize(c, 14)).Bold().TextColor(theme.Highlighted)
		if rules.SelectedID != "" && rules.IsDirty(rules.SelectedID) {
			nui.Badge(c.Key("unsaved"), theme, locales.RewriteRulesUnsaved(), nui.BadgeOptions{Color: nui.Warning, Variant: nui.Soft})
		}
		canRevert := rules.SelectedID != "" && (rules.IsDirty(rules.SelectedID) || (draft != nil && draft.Conflict))
		revert := nui.Button(c.Key("revert"), theme, locales.RewriteRulesRevert(), nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Disabled: rules.Busy() || !canRevert}).DimDisabled(!canRevert)
		if !rules.Busy() && canRevert {
			revert.OnClick(func() { rules.Revert("") })
		}
		saving := rules.Pending != nil && rules.Pending.Kind == store.RuleMutationSave && rules.Pending.ID == rules.SelectedID
		canSave := v.canSave()
		save := nui.Button(c.Key("save"), theme, locales.CommonSave(), nui.ButtonOptions{Leading: lucide.Save(), Loading: saving, Disabled: rules.Busy() || !canSave}).DimDisabled(!canSave)
		if !rules.Busy() && canSave {
			save.OnClick(v.save)
		}
		var kbds []string
		if v.Host.Kbds != nil {
			kbds = v.Host.Kbds(shortcuts.AppSave)
		}
		nui.Tooltip(c, theme, save, locales.CommonSave(), nui.TooltipOptions{Kbds: kbds})
		disabled := rules.Busy() || draft == nil
		trash := nui.Button(c.Key("delete"), theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Error, Square: true, Leading: lucide.Trash(), AccessibleLabel: locales.RewriteRulesDelete(), Disabled: disabled}).DimDisabled(draft == nil)
		if !disabled {
			trash.OnClick(v.askDelete)
		}
	})
}

func (v *View[R, P]) conflictBanner(c *ui.Context, theme nui.Theme) {
	rules := v.Store()
	ui.Column(c.Key("conflict")).FillWidth().Shrink(0).Gap(8).Padding(12).Background(theme.Warning.Alpha(0.1)).BorderWidth(0, 0, 1, 0).BorderColor(theme.Warning.Alpha(0.3)).Children(func() {
		ui.Text(c, locales.RewriteRulesConflict()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Warning).FillWidth()
		ui.Row(c).Gap(8).Children(func() {
			keep := nui.Button(c.Key("keep"), theme, locales.RewriteRulesKeepDraft(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Warning, Size: nui.XS, Disabled: rules.Busy()}).DimDisabled(false)
			load := nui.Button(c.Key("load"), theme, locales.RewriteRulesLoadSaved(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Size: nui.XS, Disabled: rules.Busy()}).DimDisabled(false)
			if !rules.Busy() {
				keep.OnClick(func() { rules.AcceptConflict("") })
				load.OnClick(func() { rules.Revert("") })
			}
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
	open  bool
	id    string
	name  string
	dirty bool
}

func (v *View[R, P]) askDelete() {
	rules := v.Store()
	rule := rules.SelectedRule()
	if rule == nil {
		return
	}
	v.remove = deleteDialog{open: true, id: rules.SelectedID, name: P(rule).RuleMeta().Name, dirty: rules.IsDirty(rules.SelectedID)}
}

func (v *View[R, P]) buildDelete(c *ui.Context, theme nui.Theme) {
	d := &v.remove
	if !d.open {
		return
	}
	rules := v.Store()
	busy := rules.Busy()
	v.Dispatcher.NoteModal()
	nui.ModalWithOptions(c.Key("delete-rule"), theme, &d.open, nui.ModalOptions{Title: locales.RewriteRulesDelete(), Width: nui.Set[float32](460), Dismissible: nui.Set(!busy), Footer: func(c *ui.Context, palette nui.Theme) {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			nui.Button(c.Key("cancel"), palette, locales.CommonCancel(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Disabled: busy}).OnClick(func() { d.open = false })
			nui.Button(c.Key("confirm"), palette, locales.CommonDelete(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Error, Disabled: busy}).OnClick(func() {
				rules.Remove(d.id, func(removed bool) {
					if removed {
						d.open = false
					}
				})
			})
		})
	}}, func(palette nui.Theme) {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			message := locales.RewriteRulesDeleteConfirm(d.name)
			if d.dirty {
				message = locales.RewriteRulesDeleteDirty(d.name)
			}
			ui.Text(c, message).FontSize(apptheme.TextSize(c, 14)).TextColor(palette.Text).FillWidth()
			if rules.Error != "" {
				nui.Alert(c.Key("error"), palette, nui.AlertOptions{Description: rules.Error, Color: nui.Error, Variant: nui.Soft})
			}
			if draft := rules.SelectedDraft(); draft != nil && draft.Conflict {
				nui.Alert(c.Key("conflict"), palette, nui.AlertOptions{Description: locales.RewriteRulesConflict(), Color: nui.Warning, Variant: nui.Soft})
			}
		})
	})
}
