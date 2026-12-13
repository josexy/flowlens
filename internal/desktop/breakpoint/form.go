package breakpoint

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/josexy/flowlens/internal/desktop/ruleview"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func (v *View) form(theme nui.Theme, draft *store.BreakpointDraft) {
	rules, rule := v.Data.Breakpoint.RuleStore, draft.Rule
	disabled := rule.UnavailableReason != ""
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(896), s.Gap(12), s.Padding(12), s.AlignSelf(s.Center)).Children(func() {
		v.MatchFields(theme, rule, &rule.Method)
		ui.Show(func() bool { rules.Observe(); return broadPattern(rule.URLPattern) }, func() {
			nui.Alert(theme, func() nui.AlertOptions {
				return nui.AlertOptions{Description: locales.BreakpointsBroadWarning(), Color: nui.Warning, Variant: nui.Subtle}
			})
		})
		nui.FormField(theme, func() nui.FormFieldOptions {
			rules.Observe()
			return nui.FormFieldOptions{Label: locales.BreakpointsPhases(), Required: true, Error: v.FieldError(rules.FieldErrors(rules.SelectedID).Other), Disabled: disabled}
		}, func(palette nui.Theme) {
			ui.Row().Style(s.Gap(20)).Children(func() {
				phase := func(label func() string, checked *bool) {
					nui.Checkbox(palette, ruleview.Field(rules, rule, checked), func() nui.CheckboxOptions { return nui.CheckboxOptions{Label: label(), Disabled: disabled} })
				}
				phase(locales.BreakpointsPhaseRequest, &rule.BreakRequest)
				phase(locales.BreakpointsPhaseResponse, &rule.BreakResponse)
			})
		})
	})
}

func broadPattern(pattern string) bool {
	pattern = strings.TrimSpace(pattern)
	pattern = strings.TrimPrefix(strings.TrimPrefix(pattern, "https://"), "http://")
	return strings.Contains(pattern, "*") && strings.Trim(pattern, "*:/") == ""
}
