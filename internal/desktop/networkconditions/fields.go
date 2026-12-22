package networkconditions

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/ruleview"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/urlpattern"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func (v *View) field(value *string, after func()) *ui.Signal[string] {
	return widgets.EditValue(func() string { v.version.Get(); return *value }, func(next string) {
		*value = next
		if after != nil {
			after()
		}
		v.change()
	})
}

func (v *View) input(t nui.Theme, label func() string, value *string, after func(), validation func() string) ui.Element {
	issue := func() string {
		v.version.Get()
		if !v.validating.Get() {
			return ""
		}
		return validation()
	}
	return nui.FormField(t, func() nui.FormFieldOptions { return nui.FormFieldOptions{Label: label(), Error: issue()} }, func(t nui.Theme) {
		nui.Input(t, v.field(value, after), func() nui.InputOptions { return nui.InputOptions{Label: label(), Invalid: issue() != "", Size: nui.SM} }).Style(s.Width(s.Fill))
	})
}
func (v *View) matchFields(t nui.Theme, r *ruleDraft) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
		v.input(t, locales.CommonName, &r.rule.Name, nil, func() string {
			if strings.TrimSpace(r.rule.Name) == "" {
				return locales.RewriteRulesValidationNameRequired()
			}
			if len(r.rule.Name) > 256 {
				return locales.RewriteRulesValidationNameTooLong()
			}
			return ""
		}).Style(fill())
		nui.FormField(t, func() nui.FormFieldOptions { return nui.FormFieldOptions{Label: locales.RewriteRulesMethod()} }, func(t nui.Theme) {
			nui.Select(t, v.field(&r.rule.Method, nil), ruleview.MethodOptions(), func() nui.SelectOptions { return nui.SelectOptions{Label: locales.RewriteRulesMethod(), Size: nui.SM} }).Style(s.Width(s.Fill))
		}).Style(s.Width(120))
	})
	patternError := func() string {
		pattern := strings.TrimSpace(r.rule.URLPattern)
		if pattern == "" {
			return locales.RewriteRulesValidationUrlRequired()
		}
		if _, err := urlpattern.Compile(pattern); err != nil {
			return locales.NetworkInvalidPattern()
		}
		return ""
	}
	v.input(t, locales.RewriteRulesUrlPattern, &r.rule.URLPattern, nil, patternError).Style(s.Width(s.Fill))
	ui.Show(func() bool {
		v.version.Get()
		return !v.validating.Get() || patternError() == ""
	}, func() { hint(t, locales.RewriteRulesPatternHint) })
}

func (v *View) profile(t nui.Theme, p *profileForm) {
	line(func() {
		for _, id := range []string{"3g", "slow4g", "4g", conditions.Custom} {
			segment(t, func() string { return logic.ConditionProfile(id) }, func() bool { v.version.Get(); return p.Name == id }, func() {
				if id == conditions.Custom {
					p.Name = id
				} else {
					*p = formOf(conditions.Preset(id))
				}
				v.change()
			})
		}
	})
	custom := func() { p.Name = conditions.Custom }
	pair := func(build func()) { ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Start)).Children(build) }
	pair(func() {
		for _, down := range []bool{true, false} {
			r, label := &p.Up, locales.NetworkUpload
			if down {
				r, label = &p.Down, locales.NetworkDownload
			}
			issue := func() string {
				v.version.Get()
				if _, err := r.parse(); err != nil && v.validating.Get() {
					return locales.NetworkInvalidRate()
				}
				return ""
			}
			nui.FormField(t, func() nui.FormFieldOptions { return nui.FormFieldOptions{Label: label(), Error: issue()} }, func(t nui.Theme) {
				line(func() {
					nui.Input(t, v.field(&r.Value, custom), func() nui.InputOptions {
						v.version.Get()
						return nui.InputOptions{Label: label(), Disabled: r.Unit == "unlimited", Size: nui.SM, Invalid: issue() != ""}
					}).Style(fill())
					unit := widgets.EditValue(func() string { v.version.Get(); return r.Unit }, func(next string) {
						if n, err := r.parse(); err == nil && n != conditions.Unlimited && next != "unlimited" {
							if next == "Kbps" {
								r.Value = strconv.FormatInt(n, 10)
							} else {
								r.Value = logic.ConditionMbps(n)
							}
						}
						r.Unit = next
						custom()
						v.change()
					})
					nui.Select(t, unit, func() []nui.Option[string] {
						return []nui.Option[string]{{Value: "Kbps", Label: "Kbps"}, {Value: "Mbps", Label: "Mbps"}, {Value: "unlimited", Label: locales.NetworkUnlimited()}}
					}, func() nui.SelectOptions {
						return nui.SelectOptions{Label: locales.NetworkLimitUnit(label()), Size: nui.SM}
					}).Style(s.Width(105))
				})
			}).Style(fill())
		}
	})
	pair(func() {
		v.input(t, locales.NetworkLatency, &p.Latency, custom, func() string {
			if _, key := p.parse(); key == "latency" {
				return locales.NetworkInvalidLatency()
			}
			return ""
		}).Style(fill())
		v.input(t, locales.NetworkJitter, &p.Jitter, custom, func() string {
			if _, key := p.parse(); key == "jitter" {
				return locales.NetworkInvalidJitter()
			}
			return ""
		}).Style(fill())
	})
}
