package ruleview

import (
	"strconv"

	s "github.com/egoist/mygo/style"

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
	if v.prompt != nil {
		return
	}
	v.prompt = &prompt
	v.quitting.Set(true)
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
		if v.prompt != prompt {
			return
		}
		v.prompt = nil
		v.quitting.Set(false)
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
func (v *View[R, P]) Overlay(theme nui.Theme) {
	rules := v.Store()
	busy := func() bool { rules.Observe(); return rules.Busy() }
	nui.Modal(theme, v.quitting, func() nui.ModalOptions {
		return nui.ModalOptions{Title: v.Kind.QuitTitle(), Width: nui.Set[float32](480), Dismissible: nui.Set(false), CloseButton: nui.Set(false), Footer: func(palette nui.Theme) {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				button := func(label func() string, decision QuitDecision, color nui.Color) {
					nui.Button(palette, label, func() nui.ButtonOptions {
						if decision == DecisionSave {
							return nui.ButtonOptions{Leading: lucide.Save(), Loading: busy(), Disabled: busy()}
						}
						return nui.ButtonOptions{Variant: nui.Outline, Color: color, Disabled: busy()}
					}).DimDisabled(false).OnClick(func() { v.reply(decision) })
				}
				button(locales.CommonCancel, DecisionCancel, nui.Neutral)
				button(locales.RewriteRulesDiscardContinue, DecisionDiscard, nui.Error)
				button(locales.RewriteRulesSaveContinue, DecisionSave, nui.Primary)
			})
		}}
	}, func(palette nui.Theme) {
		v.Dispatcher.NoteModal()
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text(func() string {
				rules.Observe()
				count := strconv.Itoa(len(rules.DirtyIDs()))
				if v.prompt != nil && v.prompt.Reason == ReasonUpdate {
					return locales.RewriteRulesUpdateDirty(count)
				}
				return locales.RewriteRulesQuitDirty(count)
			}).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return palette.Get().Text }), s.Width(s.Fill))
			alert(palette, nui.Error, func() string { rules.Observe(); return v.FieldError(rules.FieldErrors(rules.SelectedID).First()) })
			v.errors(palette)
		})
	})
}
