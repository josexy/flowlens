package breakpoint

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func (v *View) form(c *ui.Context, theme nui.Theme, draft *store.BreakpointDraft) {
	rule := draft.Rule
	s := v.Data.Breakpoint
	fields := s.FieldErrors(s.SelectedID)
	disabled := rule.UnavailableReason != ""
	ui.Column(c.Key("form")).FillWidth().MaxWidth(896).Gap(12).Padding(12).AlignSelf(ui.Center).Children(func() {
		nui.FormField(c.Key("name"), theme, nui.FormFieldOptions{Label: locales.CommonName(), Required: true, Error: v.FieldError(fields.Name)}, func(palette nui.Theme) {
			nui.Input(c.Key("input"), palette, &rule.Name, nui.InputOptions{Label: locales.CommonName(), Disabled: disabled}).FillWidth()
		})
		nui.FormField(c.Key("pattern"), theme, nui.FormFieldOptions{Label: locales.RewriteRulesUrlPattern(), Required: true, Error: v.FieldError(fields.URLPattern)}, func(palette nui.Theme) {
			nui.Input(c.Key("input"), palette, &rule.URLPattern, nui.InputOptions{Label: locales.RewriteRulesUrlPattern(), Placeholder: "*://api.example.com/*", Disabled: disabled}).FillWidth()
		})
		ui.Text(c, locales.RewriteRulesPatternHint()).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted).FillWidth()
		if broadPattern(rule.URLPattern) {
			nui.Alert(c.Key("broad"), theme, nui.AlertOptions{Description: locales.BreakpointsBroadWarning(), Color: nui.Warning, Variant: nui.Subtle})
		}
		nui.FormField(c.Key("phases"), theme, nui.FormFieldOptions{Label: locales.BreakpointsPhases(), Required: true, Error: v.FieldError(fields.Other)}, func(palette nui.Theme) {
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
