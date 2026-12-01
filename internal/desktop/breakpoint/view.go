// Package breakpoint builds the Breakpoint Rules section.
package breakpoint

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Host is what the section needs from the rest of the application.
type Host struct {
	// Kbds returns the keys of a command.
	Kbds func(commandID string) []string
	// Select shows the Breakpoint Rules section.
	Select func()
}

// View is the Breakpoint Rules sidebar and page.
type View struct {
	Data       *store.Store
	Host       Host
	Dispatcher *shortcuts.Dispatcher
	Notifier   *widgets.Notifier

	search      string
	list        widgets.ReorderListState
	localOrder  []string
	remove      deleteDialog
	guard       quitDialog
	clipboard   *string
	seenRule    *store.BreakpointRule
	seenContent *store.BreakpointRule
	initialized bool
}

// New returns the section of a window.
func New(data *store.Store, host Host, dispatcher *shortcuts.Dispatcher, notifier *widgets.Notifier) *View {
	return &View{Data: data, Host: host, Dispatcher: dispatcher, Notifier: notifier}
}

func (v *View) ensureInitialized() {
	if !v.initialized {
		v.initialized = true
		v.Data.Breakpoint.Initialize()
	}
}

func filterRow(row store.BreakpointRow, query string) bool {
	if query == "" {
		return true
	}
	rule := row.Rule
	return strings.Contains(strings.ToLower(rule.Name+"\n"+rule.URLPattern), query)
}

// rows returns the rows in display order, including an order being saved.
func (v *View) rows() []store.BreakpointRow {
	rows := v.Data.Breakpoint.Rows()
	query := strings.ToLower(strings.TrimSpace(v.search))
	filtered := make([]store.BreakpointRow, 0, len(rows))
	for _, row := range rows {
		if filterRow(row, query) {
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
	slices.SortStableFunc(filtered, func(a, b store.BreakpointRow) int { return position(a.Key) - position(b.Key) })
	return filtered
}

// Sidebar builds the rule list.
func (v *View) Sidebar(c *ui.Context, theme nui.Theme) {
	v.ensureInitialized()
	breakpoint := v.Data.Breakpoint
	// Pending writes block further mutations without dimming every control.
	// Only the active control shows loading; unavailable controls still dim.
	ui.Column(c.Key("breakpoint-sidebar")).Fill().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Shrink(0).Gap(6).Padding(8).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, locales.MenuBreakpoints()).FontSize(apptheme.TextSize(c, 14)).FontWeight(600).TextColor(theme.Highlighted)
				ui.Row(c).Gap(2).Children(func() {
					refresh := nui.Button(c.Key("refresh"), theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: lucide.RefreshCw(), AccessibleLabel: locales.RewriteRulesRefresh(), Loading: breakpoint.Loading, Disabled: breakpoint.Busy()}).DimDisabled(false)
					if !breakpoint.Busy() {
						refresh.OnClick(func() { breakpoint.Refresh(true, nil) })
					}
					nui.Tooltip(c, theme, refresh, locales.RewriteRulesRefresh(), nui.TooltipOptions{})
					disabled := breakpoint.Busy() || !breakpoint.Ready()
					create := nui.Button(c.Key("new"), theme, "", nui.ButtonOptions{Variant: nui.Soft, Color: nui.Primary, Size: nui.XS, Square: true, Leading: lucide.Plus(), AccessibleLabel: locales.RewriteRulesNewRule(), Disabled: disabled}).DimDisabled(!breakpoint.Ready())
					if !disabled {
						create.OnClick(v.create)
					}
					nui.Tooltip(c, theme, create, locales.RewriteRulesNewRule(), nui.TooltipOptions{})
				})
			})
			enabled := breakpoint.State.Enabled
			loading := breakpoint.Pending != nil && breakpoint.Pending.Kind == store.BreakpointMutationEnabled
			if loading {
				enabled = breakpoint.Pending.Enabled
			}
			before := enabled
			nui.Switch(c.Key("enable-all"), theme, &enabled, nui.SwitchOptions{Label: locales.BreakpointRulesEnableAll(), Disabled: breakpoint.Busy() || !breakpoint.Ready(), Loading: loading}).DimDisabled(!breakpoint.Ready())
			if enabled != before {
				breakpoint.SetEnabled(enabled, func(bool) {})
			}
			if v.Data.BreakpointQueue != nil && len(v.Data.BreakpointQueue.Items) > 0 {
				nui.Button(c.Key("disable-execute-all"), theme, locales.BreakpointsDisableExecuteAll(), nui.ButtonOptions{Size: nui.SM, Color: nui.Warning, Variant: nui.Outline, Disabled: breakpoint.Busy()}).OnClick(func() { breakpoint.DisableAndExecuteAll(func(bool) {}) })
			}
			nui.Input(c.Key("search"), theme, &v.search, nui.InputOptions{Label: locales.RewriteRulesSearch(), Placeholder: locales.RewriteRulesSearch(), Leading: lucide.Search(), Size: nui.SM}).FillWidth()
		})
		rows := v.rows()
		if len(rows) == 0 {
			v.emptyList(c, theme)
		}
		reorderable := strings.TrimSpace(v.search) == "" && breakpoint.Ready()
		usable := reorderable && !breakpoint.Busy()
		v.list.Build(c.Key("rules"), savedIDs(rows), strconv.FormatInt(breakpoint.State.Revision, 10), usable, len(rows), func(ids []string) {
			v.localOrder = ids
			breakpoint.Reorder(ids, func(bool) { v.localOrder = nil })
		}).FillWidth().Grow(1).Basis(0).MinHeight(0).PaddingY(6).
			ItemKey(func(index int) any { return rows[index].Key }).Rows(func(item ui.ListRow) {
			v.row(item.Context, theme, rows[item.Index], reorderable)
		})
	})
}

func (v *View) emptyList(c *ui.Context, theme nui.Theme) {
	switch {
	case v.Data.Breakpoint.Loading:
		ui.Row(c.Key("loading")).FillWidth().Height(96).Center().Children(func() {
			ui.Text(c, locales.RewriteRulesLoading()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Muted)
		})
	case strings.TrimSpace(v.search) != "":
		widgets.EmptyState(c.Key("empty"), theme, nui.EmptyOptions{Icon: lucide.CirclePause(), Title: locales.RewriteRulesNoSearchResults()})
	default:
		widgets.EmptyState(c.Key("empty"), theme, nui.EmptyOptions{Icon: lucide.CirclePause(), Title: locales.BreakpointRulesNoRules()})
	}
}

func (v *View) create() {
	v.Data.Breakpoint.Create(locales.RewriteRulesNewName())
	if v.Host.Select != nil {
		v.Host.Select()
	}
}

func (v *View) selectRule(key string) {
	v.Data.Breakpoint.Select(key)
	if v.Host.Select != nil {
		v.Host.Select()
	}
}

// Minimum rule row pitch, scaled with the app font size.
const ruleRowHeight float32 = 80

func (v *View) row(c *ui.Context, theme nui.Theme, row store.BreakpointRow, reorderable bool) {
	breakpoint := v.Data.Breakpoint
	selected := breakpoint.SelectedID == row.Key
	name := row.Rule.Name
	if name == "" {
		name = locales.RewriteRulesNewName()
	}
	box := ui.ButtonBase(c.Key(row.Key)).Role(ui.RoleGroup).Column().AlignItems(ui.Stretch).Justify(ui.Start).FillWidth().Height(max(ruleRowHeight, apptheme.TextSize(c, ruleRowHeight))).Padding(6, 6, 6, 4).Gap(2).FocusRing(true).AccessSelected(selected).Label(name)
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
			ui.Box(c.Key("grip")).Shrink(0).Disabled(breakpoint.Busy()).DimDisabled(false).Children(func() {
				widgets.ReorderGrip(c, theme, "drag "+row.Rule.Name, reorderable && row.Saved != nil)
			})
			ui.Row(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, name).SingleLine().Shrink(1).FontSize(apptheme.TextSize(c, 14)).FontWeight(500).TextColor(theme.Highlighted).MinWidth(0)
				if breakpoint.IsDirty(row.Key) {
					ui.Box(c.Key("dirty")).Size(6, 6).Shrink(0).Radius(3).Background(theme.Primary).Label(locales.RewriteRulesUnsaved())
				}
			})
			v.ruleSwitch(c, theme, row)
		})
		ui.Text(c, row.Rule.URLPattern).SingleLine().FontSize(apptheme.TextSize(c, 12)).Font(theme.MonoFont).TextColor(theme.Muted)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
			if row.Rule.BreakRequest {
				nui.Badge(c.Key("request"), theme, "REQ", nui.BadgeOptions{Color: nui.Primary, Variant: nui.Subtle, Size: nui.SM})
			}
			if row.Rule.BreakResponse {
				nui.Badge(c.Key("response"), theme, "RES", nui.BadgeOptions{Color: nui.Info, Variant: nui.Subtle, Size: nui.SM})
			}
			if row.Saved == nil {
				ui.Text(c, locales.RewriteRulesDraft()).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted)
			}
		})
	})
}

func (v *View) ruleSwitch(c *ui.Context, theme nui.Theme, row store.BreakpointRow) {
	breakpoint := v.Data.Breakpoint
	enabled := row.Saved != nil && row.Saved.Enabled
	loading := breakpoint.Pending != nil && breakpoint.Pending.Kind == store.BreakpointMutationRuleEnabled && breakpoint.Pending.ID == row.Key
	if loading {
		enabled = breakpoint.Pending.Enabled
	}
	before := enabled
	unavailable := row.Saved == nil || row.Saved.UnavailableReason != ""
	nui.Switch(c.Key("enabled"), theme, &enabled, nui.SwitchOptions{Size: nui.SM, Disabled: unavailable || breakpoint.Busy(), Loading: loading}).DimDisabled(unavailable).Label(locales.RewriteRulesEnableRule(row.Rule.Name))
	if enabled != before {
		breakpoint.SetRuleEnabled(row.Key, enabled, func(bool) {})
	}
}

func savedIDs(rows []store.BreakpointRow) []string {
	var ids []string
	for _, row := range rows {
		if row.Saved != nil {
			ids = append(ids, row.Key)
		}
	}
	return ids
}

func (v *View) canSave() bool {
	breakpoint := v.Data.Breakpoint
	draft := breakpoint.SelectedDraft()
	return draft != nil && breakpoint.IsDirty(breakpoint.SelectedID) && !draft.Conflict && draft.Rule.UnavailableReason == ""
}

func (v *View) save() { v.Data.Breakpoint.Save("", func(store.BreakpointSaveResult) {}) }

func (v *View) declareShortcut() {
	breakpoint := v.Data.Breakpoint
	v.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.AppSave,
		When: func() bool {
			draft := breakpoint.SelectedDraft()
			return !breakpoint.Busy() && draft != nil && !draft.Conflict
		},
		Run: v.save,
	})
}

// clearErrorOnEdit forgets a shown error once the draft changes.
func (v *View) clearErrorOnEdit() {
	rule := v.Data.Breakpoint.SelectedRule()
	if rule == nil {
		v.seenRule, v.seenContent = nil, nil
		return
	}
	if rule != v.seenRule || v.seenContent == nil {
		v.seenRule, v.seenContent = rule, store.CloneBreakpointRule(*rule)
		return
	}
	if !store.SameBreakpointRuleContent(*rule, *v.seenContent) {
		v.seenContent = store.CloneBreakpointRule(*rule)
		v.Data.Breakpoint.Error = ""
	}
}

// Content builds the page of the selected rule.
func (v *View) Content(c *ui.Context, theme nui.Theme) {
	v.ensureInitialized()
	if v.clipboard != nil {
		c.WriteClipboard(*v.clipboard)
		v.clipboard = nil
	}
	v.declareShortcut()
	v.clearErrorOnEdit()
	breakpoint := v.Data.Breakpoint
	draft := breakpoint.SelectedDraft()
	ui.Column(c.Key("breakpoint-page")).Fill().MinHeight(0).Background(theme.Background).Children(func() {
		v.header(c, theme, draft)
		if breakpoint.Error != "" {
			pageAlert(c, theme, "error", breakpoint.Error, nui.Error)
		}
		if draft != nil && draft.Conflict {
			v.conflictBanner(c, theme)
		}
		if draft != nil && draft.Rule.UnavailableReason != "" {
			pageAlert(c, theme, "unavailable", draft.Rule.UnavailableReason, nui.Error)
		}
		switch {
		case draft != nil:
			ui.Scroll(c.Key(draft.EditorKey)).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
				v.form(c, theme, draft)
			})
		case breakpoint.Loading:
			ui.Row(c.Key("loading")).FillWidth().Grow(1).Basis(0).Center().Gap(8).Children(func() {
				widgets.Spinner(c, theme)
				ui.Text(c, locales.RewriteRulesLoading()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Muted)
			})
		default:
			v.emptyPage(c, theme)
		}
	})
	v.remove.build(c, theme, v)
}

func pageAlert(c *ui.Context, theme nui.Theme, key, text string, color nui.Color) {
	ui.Box(c.Key(key)).FillWidth().Shrink(0).Children(func() {
		nui.Alert(c, theme, nui.AlertOptions{Description: text, Color: color, Variant: nui.Subtle})
	})
}

func (v *View) emptyPage(c *ui.Context, theme nui.Theme) {
	breakpoint := v.Data.Breakpoint
	ui.Column(c.Key("empty")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		nui.Empty(c, theme, nui.EmptyOptions{
			Icon: lucide.CirclePause(), Title: locales.RewriteRulesEmptyTitle(), Description: locales.RewriteRulesEmptyDescription(),
			Actions: func() {
				disabled := breakpoint.Busy() || !breakpoint.Ready()
				button := nui.Button(c.Key("create"), theme, locales.RewriteRulesNewRule(), nui.ButtonOptions{Leading: lucide.Plus(), Disabled: disabled})
				if !disabled {
					button.OnClick(v.create)
				}
			},
		}).Grow(1).Basis(0)
	})
}

func (v *View) header(c *ui.Context, theme nui.Theme, draft *store.BreakpointDraft) {
	breakpoint := v.Data.Breakpoint
	title := locales.MenuBreakpoints()
	if draft != nil && draft.Rule.Name != "" {
		title = draft.Rule.Name
	}
	ui.Row(c.Key("breakpoint-header")).FillWidth().MinHeight(36).Shrink(0).AlignItems(ui.Center).Gap(6).Padding(4, 8).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
		ui.Icon(c, lucide.CirclePause()).Size(16, 16).Shrink(0).TextColor(theme.Primary)
		ui.Text(c, title).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(apptheme.TextSize(c, 14)).Bold().TextColor(theme.Highlighted)
		if breakpoint.SelectedID != "" && breakpoint.IsDirty(breakpoint.SelectedID) {
			nui.Badge(c.Key("unsaved"), theme, locales.RewriteRulesUnsaved(), nui.BadgeOptions{Color: nui.Warning, Variant: nui.Soft})
		}
		canRevert := breakpoint.SelectedID != "" && (breakpoint.IsDirty(breakpoint.SelectedID) || (draft != nil && draft.Conflict))
		revert := nui.Button(c.Key("revert"), theme, locales.RewriteRulesRevert(), nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Disabled: breakpoint.Busy() || !canRevert}).DimDisabled(!canRevert)
		if !breakpoint.Busy() && canRevert {
			revert.OnClick(func() { breakpoint.Revert("") })
		}
		saving := breakpoint.Pending != nil && breakpoint.Pending.Kind == store.BreakpointMutationSave && breakpoint.Pending.ID == breakpoint.SelectedID
		canSave := v.canSave()
		save := nui.Button(c.Key("save"), theme, locales.CommonSave(), nui.ButtonOptions{Leading: lucide.Save(), Loading: saving, Disabled: breakpoint.Busy() || !canSave}).DimDisabled(!canSave)
		if !breakpoint.Busy() && canSave {
			save.OnClick(v.save)
		}
		var kbds []string
		if v.Host.Kbds != nil {
			kbds = v.Host.Kbds(shortcuts.AppSave)
		}
		nui.Tooltip(c, theme, save, locales.CommonSave(), nui.TooltipOptions{Kbds: kbds})
		disabled := breakpoint.Busy() || draft == nil
		trash := nui.Button(c.Key("delete"), theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Error, Square: true, Leading: lucide.Trash(), AccessibleLabel: locales.RewriteRulesDelete(), Disabled: disabled}).DimDisabled(draft == nil)
		if !disabled {
			trash.OnClick(func() { v.remove.show(v) })
		}
	})
}

func (v *View) conflictBanner(c *ui.Context, theme nui.Theme) {
	breakpoint := v.Data.Breakpoint
	ui.Column(c.Key("conflict")).FillWidth().Shrink(0).Gap(8).Padding(12).Background(theme.Warning.Alpha(0.1)).BorderWidth(0, 0, 1, 0).BorderColor(theme.Warning.Alpha(0.3)).Children(func() {
		ui.Text(c, locales.RewriteRulesConflict()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Warning).FillWidth()
		ui.Row(c).Gap(8).Children(func() {
			keep := nui.Button(c.Key("keep"), theme, locales.RewriteRulesKeepDraft(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Warning, Size: nui.XS, Disabled: breakpoint.Busy()}).DimDisabled(false)
			load := nui.Button(c.Key("load"), theme, locales.RewriteRulesLoadSaved(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Size: nui.XS, Disabled: breakpoint.Busy()}).DimDisabled(false)
			if !breakpoint.Busy() {
				keep.OnClick(func() { breakpoint.AcceptConflict("") })
				load.OnClick(func() { breakpoint.Revert("") })
			}
		})
	})
}

type deleteDialog struct {
	open  bool
	id    string
	name  string
	dirty bool
}

func (d *deleteDialog) show(v *View) {
	breakpoint := v.Data.Breakpoint
	rule := breakpoint.SelectedRule()
	if rule == nil {
		return
	}
	*d = deleteDialog{open: true, id: breakpoint.SelectedID, name: rule.Name, dirty: breakpoint.IsDirty(breakpoint.SelectedID)}
}

func (d *deleteDialog) run(v *View) {
	v.Data.Breakpoint.Remove(d.id, func(removed bool) {
		if removed {
			d.open = false
		}
	})
}

func fieldErrorMessage(code string) string {
	switch code {
	case "phase_required":
		return locales.BreakpointsPhaseRequired()
	case store.RuleErrorNameRequired:
		return locales.RewriteRulesValidationNameRequired()
	case store.RuleErrorNameTooLong:
		return locales.RewriteRulesValidationNameTooLong()
	case store.RuleErrorURLRequired:
		return locales.RewriteRulesValidationUrlRequired()
	case store.RuleErrorURLTooLong:
		return locales.RewriteRulesValidationUrlTooLong()
	default:
		return ""
	}
}

func (d *deleteDialog) build(c *ui.Context, theme nui.Theme, v *View) {
	if !d.open {
		return
	}
	breakpoint := v.Data.Breakpoint
	busy := breakpoint.Busy()
	v.Dispatcher.NoteModal()
	nui.ModalWithOptions(c.Key("delete-rule"), theme, &d.open, nui.ModalOptions{Title: locales.RewriteRulesDelete(), Width: nui.Set[float32](460), Dismissible: nui.Set(!busy), Footer: func(c *ui.Context, palette nui.Theme) {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			nui.Button(c.Key("cancel"), palette, locales.CommonCancel(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Disabled: busy}).OnClick(func() { d.open = false })
			nui.Button(c.Key("confirm"), palette, locales.CommonDelete(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Error, Disabled: busy}).OnClick(func() { d.run(v) })
		})
	}}, func(palette nui.Theme) {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			message := locales.RewriteRulesDeleteConfirm(d.name)
			if d.dirty {
				message = locales.RewriteRulesDeleteDirty(d.name)
			}
			ui.Text(c, message).FontSize(apptheme.TextSize(c, 14)).TextColor(palette.Text).FillWidth()
			if breakpoint.Error != "" {
				nui.Alert(c.Key("error"), palette, nui.AlertOptions{Description: breakpoint.Error, Color: nui.Error, Variant: nui.Soft})
			}
			if draft := breakpoint.SelectedDraft(); draft != nil && draft.Conflict {
				nui.Alert(c.Key("conflict"), palette, nui.AlertOptions{Description: locales.RewriteRulesConflict(), Color: nui.Warning, Variant: nui.Soft})
			}
		})
	})
}

// QuitPrompt asks what to do with unsaved rules before quitting or updating.
// Respond hears the decision once, on the main thread.
type QuitPrompt struct {
	Reason  string
	Respond func(decision QuitDecision)
}

// QuitDecision is the answer to a quit prompt.
type QuitDecision uint8

// Decisions a quit prompt can get.
const (
	DecisionSave QuitDecision = iota + 1
	DecisionDiscard
	DecisionCancel
)

// ReasonUpdate is the reason of a prompt before an update restart.
const ReasonUpdate = "update"

type quitDialog struct {
	prompt *QuitPrompt
}

// AskQuit shows the prompt, or answers it when nothing is unsaved.
func (v *View) AskQuit(prompt QuitPrompt) {
	v.guard.prompt = &prompt
	if !v.Data.Breakpoint.HasDirtyDrafts() {
		v.reply(DecisionSave)
	}
}

// QuitPending reports whether a prompt is open.
func (v *View) QuitPending() bool { return v.guard.prompt != nil }

func (v *View) reply(decision QuitDecision) {
	breakpoint := v.Data.Breakpoint
	prompt := v.guard.prompt
	if prompt == nil || breakpoint.Busy() {
		return
	}
	finish := func() {
		v.guard.prompt = nil
		prompt.Respond(decision)
	}
	switch decision {
	case DecisionSave:
		breakpoint.SaveAll(func(saved bool) {
			if !saved {
				if v.Host.Select != nil {
					v.Host.Select()
				}
				return
			}
			finish()
		})
	case DecisionDiscard:
		breakpoint.DiscardAll()
		finish()
	default:
		finish()
	}
}

// Dirty reports whether unsaved rules exist.
func (v *View) Dirty() bool { return v.Data.Breakpoint.HasDirtyDrafts() }

// Overlay builds the prompt shown before quitting.
func (v *View) Overlay(c *ui.Context, theme nui.Theme) {
	if v.guard.prompt == nil {
		return
	}
	breakpoint := v.Data.Breakpoint
	prompt := v.guard.prompt
	open := true
	busy := breakpoint.Busy()
	count := strconv.Itoa(len(breakpoint.DirtyIDs()))
	v.Dispatcher.NoteModal()
	nui.ModalWithOptions(c.Key("breakpoint-quit"), theme, &open, nui.ModalOptions{Title: locales.BreakpointRulesQuitTitle(), Width: nui.Set[float32](480), Dismissible: nui.Set(false), CloseButton: nui.Set(false), Footer: func(c *ui.Context, palette nui.Theme) {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			nui.Button(c.Key("cancel"), palette, locales.CommonCancel(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Disabled: busy}).DimDisabled(false).OnClick(func() { v.reply(DecisionCancel) })
			nui.Button(c.Key("discard"), palette, locales.RewriteRulesDiscardContinue(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Error, Disabled: busy}).DimDisabled(false).OnClick(func() { v.reply(DecisionDiscard) })
			nui.Button(c.Key("save"), palette, locales.RewriteRulesSaveContinue(), nui.ButtonOptions{Leading: lucide.Save(), Loading: busy}).DimDisabled(false).OnClick(func() { v.reply(DecisionSave) })
		})
	}}, func(palette nui.Theme) {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			message := locales.RewriteRulesQuitDirty(count)
			if prompt.Reason == ReasonUpdate {
				message = locales.RewriteRulesUpdateDirty(count)
			}
			ui.Text(c, message).FontSize(apptheme.TextSize(c, 14)).TextColor(palette.Text).FillWidth()
			if field := fieldErrorMessage(breakpoint.FieldErrors(breakpoint.SelectedID).First()); field != "" {
				nui.Alert(c.Key("field"), palette, nui.AlertOptions{Description: field, Color: nui.Error, Variant: nui.Soft})
			}
			if breakpoint.Error != "" {
				nui.Alert(c.Key("error"), palette, nui.AlertOptions{Description: breakpoint.Error, Color: nui.Error, Variant: nui.Soft})
			}
			if draft := breakpoint.SelectedDraft(); draft != nil && draft.Conflict {
				nui.Alert(c.Key("conflict"), palette, nui.AlertOptions{Description: locales.RewriteRulesConflict(), Color: nui.Warning, Variant: nui.Soft})
			}
		})
	})
}
