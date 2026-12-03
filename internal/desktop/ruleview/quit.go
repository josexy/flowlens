package ruleview

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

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

// AskQuit shows the prompt, or answers it when nothing is unsaved.
func (v *View[R, P]) AskQuit(prompt QuitPrompt) {
	v.prompt = &prompt
	if !v.Store().HasDirtyDrafts() {
		v.reply(DecisionSave)
	}
}

// QuitPending reports whether a prompt is open.
func (v *View[R, P]) QuitPending() bool { return v.prompt != nil }

// Dirty reports whether unsaved rules exist.
func (v *View[R, P]) Dirty() bool { return v.Store().HasDirtyDrafts() }

func (v *View[R, P]) reply(decision QuitDecision) {
	rules := v.Store()
	prompt := v.prompt
	if prompt == nil || rules.Busy() {
		return
	}
	finish := func() {
		v.prompt = nil
		prompt.Respond(decision)
	}
	switch decision {
	case DecisionSave:
		rules.SaveAll(func(saved bool) {
			if !saved {
				if v.Host.Select != nil {
					v.Host.Select()
				}
				return
			}
			finish()
		})
	case DecisionDiscard:
		rules.DiscardAll()
		finish()
	default:
		finish()
	}
}

// Overlay builds the prompt shown before quitting.
func (v *View[R, P]) Overlay(c *ui.Context, theme nui.Theme) {
	if v.prompt == nil {
		return
	}
	rules := v.Store()
	prompt := v.prompt
	open := true
	busy := rules.Busy()
	count := strconv.Itoa(len(rules.DirtyIDs()))
	v.Dispatcher.NoteModal()
	nui.ModalWithOptions(c.Key(v.Kind.Key+"-quit"), theme, &open, nui.ModalOptions{Title: v.Kind.QuitTitle(), Width: nui.Set[float32](480), Dismissible: nui.Set(false), CloseButton: nui.Set(false), Footer: func(c *ui.Context, palette nui.Theme) {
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
			if field := v.FieldError(rules.FieldErrors(rules.SelectedID).First()); field != "" {
				nui.Alert(c.Key("field"), palette, nui.AlertOptions{Description: field, Color: nui.Error, Variant: nui.Soft})
			}
			if rules.Error != "" {
				nui.Alert(c.Key("error"), palette, nui.AlertOptions{Description: rules.Error, Color: nui.Error, Variant: nui.Soft})
			}
			if draft := rules.SelectedDraft(); draft != nil && draft.Conflict {
				nui.Alert(c.Key("conflict"), palette, nui.AlertOptions{Description: locales.RewriteRulesConflict(), Color: nui.Warning, Variant: nui.Soft})
			}
		})
	})
}
