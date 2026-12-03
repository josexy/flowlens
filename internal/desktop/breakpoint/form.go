package breakpoint

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

var ruleMethods = []string{"ALL", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE"}

func methodOptions() []nui.Option[string] {
	options := make([]nui.Option[string], len(ruleMethods))
	for i, method := range ruleMethods {
		options[i] = nui.Option[string]{Value: method, Label: method}
	}
	return options
}

func (v *View) form(c *ui.Context, theme nui.Theme, draft *store.BreakpointDraft) {
	if v.editorKey != draft.EditorKey {
		v.editorKey = draft.EditorKey
		v.methodChoice = widgets.SelectState[string]{}
	}
	rule := draft.Rule
	s := v.Data.Breakpoint
	fields := s.FieldErrors(s.SelectedID)
	disabled := rule.UnavailableReason != ""
	methodPlaceholder := locales.RewriteRulesUnavailable()
	if rule.Method != "" {
		methodPlaceholder = rule.Method
	}
	ui.Column(c.Key("form")).FillWidth().MaxWidth(896).Gap(12).Padding(12).AlignSelf(ui.Center).Children(func() {
		nui.FormField(c.Key("name"), theme, nui.FormFieldOptions{Label: locales.CommonName(), Required: true, Error: v.FieldError(fields.Name), Disabled: disabled}, func(palette nui.Theme) {
			nui.Input(c.Key("input"), palette, &rule.Name, nui.InputOptions{Label: locales.CommonName(), Disabled: disabled, Invalid: fields.Name != ""}).FillWidth()
		})
		ui.Row(c.Key("match-fields")).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
			nui.FormField(c.Key("method"), theme, nui.FormFieldOptions{Label: locales.RewriteRulesMethod(), Disabled: disabled}, func(palette nui.Theme) {
				nui.Select(c.Key("select"), palette, &rule.Method, v.methodChoice.Prepare("", methodOptions), nui.SelectOptions{Label: locales.RewriteRulesMethod(), Placeholder: methodPlaceholder, Disabled: disabled})
			}).Width(128).Shrink(0)
			nui.FormField(c.Key("pattern"), theme, nui.FormFieldOptions{Label: locales.RewriteRulesUrlPattern(), Required: true, Error: v.FieldError(fields.URLPattern), Disabled: disabled}, func(palette nui.Theme) {
				nui.Input(c.Key("input"), palette, &rule.URLPattern, nui.InputOptions{Label: locales.RewriteRulesUrlPattern(), Placeholder: "*://api.example.com/*", Disabled: disabled, Invalid: fields.URLPattern != ""}).FillWidth()
				if fields.URLPattern == "" {
					ui.Text(c, locales.RewriteRulesPatternHint()).FontSize(apptheme.TextSize(c, 12)).TextColor(palette.Muted).FillWidth().Margin(6, 0, 0, 0)
				}
			}).Grow(1).Basis(0).MinWidth(0)
		})
		if broadPattern(rule.URLPattern) {
			nui.Alert(c.Key("broad"), theme, nui.AlertOptions{Description: locales.BreakpointsBroadWarning(), Color: nui.Warning, Variant: nui.Subtle})
		}
		nui.FormField(c.Key("phases"), theme, nui.FormFieldOptions{Label: locales.BreakpointsPhases(), Required: true, Error: v.FieldError(fields.Other), Disabled: disabled}, func(palette nui.Theme) {
			ui.Row(c).Gap(20).Children(func() {
				nui.Checkbox(c.Key("request"), palette, &rule.BreakRequest, nui.CheckboxOptions{Label: locales.BreakpointsPhaseRequest(), Disabled: disabled})
				nui.Checkbox(c.Key("response"), palette, &rule.BreakResponse, nui.CheckboxOptions{Label: locales.BreakpointsPhaseResponse(), Disabled: disabled})
			})
		})
	})
}
func broadPattern(pattern string) bool {
	pattern = strings.TrimSpace(pattern)
	pattern = strings.TrimPrefix(strings.TrimPrefix(pattern, "https://"), "http://")
	return strings.Contains(pattern, "*") && strings.Trim(pattern, "*:/") == ""
}
