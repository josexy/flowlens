package rewrite

import (
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/josexy/flowlens/internal/desktop/ruleview"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	bodyPreviewDelay     = 300 * time.Millisecond
	maxPreviewSampleSize = 8 * 1024 * 1024
)

// ruleForm edits one draft and keeps what its editors show.
type ruleForm struct {
	view *View

	replacement *widgets.CodeView
	match       matchTest
	preview     *bodyPreview
}

func newRuleForm(v *View) *ruleForm {
	return &ruleForm{view: v, replacement: widgets.NewCodeView("plaintext", false), preview: newBodyPreview(v),
		match: matchTest{method: ui.NewSignal("GET"), url: ui.NewSignal("https://example.com/example"), changed: ui.NewSignal(struct{}{})}}
}

func (f *ruleForm) close() { f.preview.cancelPending(); f.match.invalidate() }

func option(values []string, label func(string) string) []nui.Option[string] {
	options := make([]nui.Option[string], len(values))
	for index, value := range values {
		options[index] = nui.Option[string]{Value: value, Label: label(value)}
	}
	return options
}

func actionTypeLabel(value string) string {
	switch value {
	case rewriteservice.ActionRedirect:
		return locales.RewriteRulesActionRedirect()
	case rewriteservice.ActionResponse:
		return locales.RewriteRulesActionResponse()
	default:
		return locales.RewriteRulesActionRequest()
	}
}

func hostPolicyLabel(value string) string {
	if value == "preserve" {
		return locales.RewriteRulesHostPreserve()
	}
	return locales.RewriteRulesHostTarget()
}

func changeAction(rule *store.RewriteRule, kind string) {
	action := &rule.Action
	action.Type = kind
	if kind != rewriteservice.ActionRedirect {
		action.TargetURL = ""
	}
	edits := kind == rewriteservice.ActionRequest || kind == rewriteservice.ActionResponse
	if !edits {
		action.Headers = []rewriteservice.FieldOperation{}
		action.Body = rewriteservice.BodyAction{Mode: "none"}
	}
	if kind != rewriteservice.ActionRequest {
		action.Query = []rewriteservice.FieldOperation{}
	}
}

func (f *ruleForm) build(theme nui.Theme, draft *store.RewriteDraft) {
	rules, rule := f.view.Data.Rewrite, draft.Rule
	disabled := rule.UnavailableReason != ""
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(896), s.Gap(12), s.Padding(12), s.AlignSelf(s.Center)).Children(func() {
		f.view.MatchFields(theme, rule, &rule.Method)
		kinds := []string{rewriteservice.ActionRedirect, rewriteservice.ActionRequest, rewriteservice.ActionResponse}
		selected := widgets.EditValue(func() string {
			rules.Observe()
			if disabled {
				return ""
			}
			return rule.Action.Type
		}, func(next string) {
			if !disabled && next != "" && rules.SelectedRule() == rule {
				changeAction(rule, next)
				rules.DraftChanged(rule)
			}
		})
		selectField(theme, locales.RewriteRulesAction, selected, kinds, actionTypeLabel, disabled, 256)
		ui.DynamicOn(func() string { rules.Observe(); return rule.Action.Type }, func(kind string) {
			switch kind {
			case rewriteservice.ActionRedirect:
				f.redirect(theme, rule, disabled)
			case rewriteservice.ActionRequest, rewriteservice.ActionResponse:
				title := locales.RewriteRulesRequestHeaders
				if kind == rewriteservice.ActionResponse {
					title = locales.RewriteRulesResponseHeaders
				}
				f.operationList(theme, title, rule, &rule.Action.Headers, disabled)
				if kind == rewriteservice.ActionRequest {
					f.operationList(theme, locales.RewriteRulesQuery, rule, &rule.Action.Query, disabled)
				}
				f.body(theme, rule, disabled)
			}
		})
		f.match.build(theme, f.view, rule)
		ui.Show(func() bool {
			rules.Observe()
			return (rule.Action.Type == rewriteservice.ActionRequest || rule.Action.Type == rewriteservice.ActionResponse) && rule.Action.Body.Mode == "regex"
		}, func() { f.preview.build(theme, &rule.Action.Body) })
	})
}

func selectField(theme nui.Theme, label func() string, value *ui.Signal[string], items []string, text func(string) string, disabled bool, width float32) {
	nui.FormField(theme, func() nui.FormFieldOptions { return nui.FormFieldOptions{Label: label(), Disabled: disabled} }, func(field nui.Theme) {
		nui.Select(field, value, func() []nui.Option[string] { return option(items, text) }, func() nui.SelectOptions {
			return nui.SelectOptions{Label: label(), Placeholder: locales.RewriteRulesUnavailable(), Disabled: disabled}
		}).Style(s.Width(width))
	})
}

func hint(theme nui.Theme, text func() string) {
	ui.Text(text).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
}

func (f *ruleForm) redirect(theme nui.Theme, rule *store.RewriteRule, disabled bool) {
	rules := f.view.Data.Rewrite
	nui.FormField(theme, func() nui.FormFieldOptions {
		return nui.FormFieldOptions{Label: locales.RewriteRulesTargetUrl(), Required: true, Disabled: disabled}
	}, func(field nui.Theme) {
		nui.Input(field, ruleview.Field(rules, rule, &rule.Action.TargetURL), func() nui.InputOptions {
			return nui.InputOptions{Label: locales.RewriteRulesTargetUrl(), Disabled: disabled}
		}).Style(s.Width(s.Fill))
	})
	hint(theme, func() string { return locales.RewriteRulesTargetHint("${1}", "${2}") })
	selectField(theme, locales.RewriteRulesHostPolicy, ruleview.Field(rules, rule, &rule.Action.HostPolicy), []string{"target", "preserve"}, hostPolicyLabel, disabled, 256)
}

func operationLabel(value string) string {
	switch value {
	case "add":
		return locales.CommonAdd()
	case "delete":
		return locales.CommonDelete()
	default:
		return locales.RewriteRulesOperationSet()
	}
}

func (f *ruleForm) operationList(theme nui.Theme, title func() string, rule *store.RewriteRule, operations *[]rewriteservice.FieldOperation, disabled bool) {
	rules := f.view.Data.Rewrite
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(title).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
				help := nui.Button(theme, "", func() nui.ButtonOptions {
					return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: lucide.CircleQuestionMark(), AccessibleLabel: locales.RewriteRulesOperationsHelp()}
				})
				nui.Tooltip(theme, help, locales.RewriteRulesOperationsHint, nui.TooltipOptions{})
			})
			nui.Button(theme, locales.CommonAdd, func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Ghost, Size: nui.XS, Leading: lucide.Plus(), Disabled: disabled, AccessibleLabel: locales.CommonAdd() + " " + title()}
			}).OnClick(func() {
				*operations = append(*operations, rewriteservice.FieldOperation{Operation: "set"})
				rules.DraftChanged(rule)
			})
		})
		// The DTO has no row IDs. Structural updates change the slice
		// identity or length. A keystroke keeps all existing inputs mounted.
		type shape struct {
			first *rewriteservice.FieldOperation
			count int
		}
		ui.DynamicOn(func() shape {
			rules.Observe()
			if len(*operations) == 0 {
				return shape{}
			}
			return shape{&(*operations)[0], len(*operations)}
		}, func(rows shape) {
			for i := range rows.count {
				f.operationRow(theme, rule, operations, i, disabled)
			}
		})
	})
}

func (f *ruleForm) operationRow(theme nui.Theme, rule *store.RewriteRule, operations *[]rewriteservice.FieldOperation, index int, disabled bool) {
	rules := f.view.Data.Rewrite
	op := &(*operations)[index]
	number := " " + strconv.Itoa(index+1)
	action := func(icon *ui.SVG, label func() string, blocked bool, delta int) {
		nui.Button(theme, "", func() nui.ButtonOptions {
			return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: icon, AccessibleLabel: label() + number, Disabled: disabled || blocked}
		}).OnClick(func() {
			if index >= len(*operations) || &(*operations)[index] != op {
				return
			}
			next := slices.Clone(*operations)
			if delta == 0 {
				next = slices.Delete(next, index, index+1)
			} else {
				next[index], next[index+delta] = next[index+delta], next[index]
			}
			*operations = next
			rules.DraftChanged(rule)
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		choose := ruleview.Field(rules, rule, &op.Operation)
		nui.Select(theme, choose, func() []nui.Option[string] { return option([]string{"add", "set", "delete"}, operationLabel) }, func() nui.SelectOptions {
			return nui.SelectOptions{Label: locales.RewriteRulesOperation() + number, Size: nui.SM, Disabled: disabled}
		}).Style(s.Width(112), s.NoShrink(true))
		edit := func(label func() string, value *string) {
			ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(96)).Children(func() {
				nui.Input(theme, ruleview.Field(rules, rule, value), func() nui.InputOptions {
					return nui.InputOptions{Label: label() + number, Placeholder: label(), Size: nui.SM, Disabled: disabled}
				}).Style(s.Width(s.Fill))
			})
		}
		edit(locales.RewriteRulesFieldName, &op.Name)
		ui.Show(func() bool { return choose.Get() != "delete" }, func() { edit(locales.RewriteRulesFieldValue, &op.Value) })
		action(lucide.ArrowUp(), locales.RewriteRulesMoveUp, index == 0, -1)
		action(lucide.ArrowDown(), locales.RewriteRulesMoveDown, index == len(*operations)-1, 1)
		action(lucide.X(), locales.RewriteRulesRemoveOperation, false, 0)
	})
}

func bodyModeLabel(value string) string {
	switch value {
	case "replace":
		return locales.RewriteRulesBodyReplace()
	case "regex":
		return locales.RewriteRulesBodyRegex()
	default:
		return locales.RewriteRulesBodyNone()
	}
}

func (f *ruleForm) body(theme nui.Theme, rule *store.RewriteRule, disabled bool) {
	rules, body := f.view.Data.Rewrite, &rule.Action.Body
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		mode := ruleview.Field(rules, rule, &body.Mode)
		selectField(theme, locales.RewriteRulesBody, mode, []string{"none", "replace", "regex"}, bodyModeLabel, disabled, 208)
		ui.DynamicOn(mode.Get, func(kind string) {
			if kind == "none" || kind == "" {
				return
			}
			hint(theme, locales.RewriteRulesBodyHint)
			label, target := locales.RewriteRulesReplacementText, &body.Text
			if kind == "regex" {
				label, target = locales.RewriteRulesRegexReplacement, &body.Replacement
				nui.FormField(theme, func() nui.FormFieldOptions {
					return nui.FormFieldOptions{Label: locales.RewriteRulesRegexPattern(), Disabled: disabled}
				}, func(field nui.Theme) {
					nui.Input(field, ruleview.Field(rules, rule, &body.Pattern), func() nui.InputOptions {
						return nui.InputOptions{Label: locales.RewriteRulesRegexPattern(), Disabled: disabled}
					}).Style(s.Width(s.Fill))
				})
				hint(theme, locales.RewriteRulesRegexHint)
			}
			ui.Text(label).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
			ui.Watch(func() string { rules.Observe(); return *target }, func(next, _ string) {
				f.replacement.SetWordWrap(true)
				f.replacement.SetReadOnly(disabled)
				f.replacement.SetText(next)
			})
			f.replacement.OnChange = func(text string) {
				if rules.SelectedRule() == rule && body.Mode == kind {
					*target = text
					rules.DraftChanged(rule)
				}
			}
			replacement := f.replacement
			ui.OnCleanup(func() { replacement.OnChange = nil })
			ui.Box().Style(s.Width(s.Fill), s.Height(224)).Children(func() { f.replacement.Build(theme, f.view.Data.Settings.CodeFont) })
		})
	})
}
