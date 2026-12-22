package ruleview

import (
	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

var ruleMethods = []string{"ALL", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE"}

// MethodOptions lists methods shared by live HTTP rules.
func MethodOptions() []nui.Option[string] {
	options := make([]nui.Option[string], len(ruleMethods))
	for i, method := range ruleMethods {
		options[i] = nui.Option[string]{Value: method, Label: method}
	}
	return options
}

// MatchFields gives both rule kinds the same field order, validation
// and method choices. A disabled unknown method is kept as its placeholder.
func (v *View[R, P]) MatchFields(theme nui.Theme, rule *R, method *string) {
	rules := v.Store()
	meta := P(rule).RuleMeta()
	disabled := meta.UnavailableReason != ""
	errors := ui.NewMemo(func() store.RuleFieldErrors { rules.Observe(); return rules.FieldErrors(rules.SelectedID) })
	input := func(label func() string, value *string, issue func() string, pattern bool) ui.Element {
		return nui.FormField(theme, func() nui.FormFieldOptions {
			return nui.FormFieldOptions{Label: label(), Required: true, Error: v.FieldError(issue()), Disabled: disabled}
		}, func(field nui.Theme) {
			nui.Input(field, Field(rules, rule, value), func() nui.InputOptions {
				o := nui.InputOptions{Label: label(), Disabled: disabled, Invalid: issue() != ""}
				if pattern {
					o.Placeholder = "*://api.example.com/*"
				}
				return o
			}).Style(s.Width(s.Fill))
			if pattern {
				ui.Show(func() bool { return issue() == "" }, func() {
					ui.Text(locales.RewriteRulesPatternHint).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return field.Get().Muted }), s.Width(s.Fill), s.Margin(6, 0, 0, 0))
				})
			}
		})
	}
	input(locales.CommonName, &meta.Name, func() string { return errors.Get().Name }, false)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(12)).Children(func() {
		nui.FormField(theme, func() nui.FormFieldOptions {
			return nui.FormFieldOptions{Label: locales.RewriteRulesMethod(), Disabled: disabled}
		}, func(field nui.Theme) {
			value := Field(rules, rule, method)
			nui.Select(field, value, MethodOptions(), func() nui.SelectOptions {
				placeholder := value.Get()
				if placeholder == "" {
					placeholder = locales.RewriteRulesUnavailable()
				}
				return nui.SelectOptions{Label: locales.RewriteRulesMethod(), Placeholder: placeholder, Disabled: disabled}
			})
		}).Style(s.Width(128), s.NoShrink(true))
		input(locales.RewriteRulesUrlPattern, &meta.URLPattern, func() string { return errors.Get().URLPattern }, true).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
	})
}
