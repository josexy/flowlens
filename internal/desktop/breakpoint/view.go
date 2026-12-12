// Package breakpoint builds the Breakpoint Rules section.
package breakpoint

import (
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/ruleview"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// View is the Breakpoint Rules sidebar and page. The shared rule view builds
// the list and page; this one adds the phases and Disable & Execute All.
type View struct {
	*ruleview.View[store.BreakpointRule, *store.BreakpointRule]
	Data *store.Store
}

// New returns the section of a window.
func New(data *store.Store, host ruleview.Host, dispatcher *shortcuts.Dispatcher) *View {
	v := &View{Data: data}
	v.View = ruleview.New(ruleview.Kind[store.BreakpointRule]{
		Icon:      lucide.CirclePause,
		Title:     locales.MenuBreakpoints,
		EnableAll: locales.BreakpointRulesEnableAll,
		NoRules:   locales.BreakpointRulesNoRules,
		QuitTitle: locales.BreakpointRulesQuitTitle,
		Search: func(rule *store.BreakpointRule) string {
			return rule.Name + "\n" + rule.Method + "\n" + rule.URLPattern
		},
		Badges: badges,
		Tools:  v.tools,
		Form:   v.form,
		FieldError: func(code string) string {
			if code == store.BreakpointErrorPhaseRequired {
				return locales.BreakpointsPhaseRequired()
			}
			return ""
		},
	}, func() *store.RuleStore[store.BreakpointRule, *store.BreakpointRule] { return data.Breakpoint.RuleStore }, host, dispatcher)
	return v
}

func badges(theme nui.Theme, rule func() *store.BreakpointRule) {
	ui.Show(func() bool { return rule().Method != "" }, func() {
		nui.Badge(theme, func() string { return rule().Method }, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Subtle, Size: nui.SM})
	})
	ui.Show(func() bool { return rule().BreakRequest }, func() {
		nui.Badge(theme, locales.BreakpointsPhaseRequest, nui.BadgeOptions{Color: nui.Primary, Variant: nui.Subtle, Size: nui.SM})
	})
	ui.Show(func() bool { return rule().BreakResponse }, func() {
		nui.Badge(theme, locales.BreakpointsPhaseResponse, nui.BadgeOptions{Color: nui.Info, Variant: nui.Subtle, Size: nui.SM})
	})
}

// tools offers Disable & Execute All while exchanges wait.
func (v *View) tools(theme nui.Theme) {
	queue := v.Data.BreakpointQueue
	if queue == nil {
		return
	}
	rules := v.Data.Breakpoint
	ui.Show(func() bool { queue.Observe(); return len(queue.Items) > 0 }, func() {
		nui.Button(theme, locales.BreakpointsDisableExecuteAll, func() nui.ButtonOptions {
			rules.Observe()
			return nui.ButtonOptions{Size: nui.SM, Color: nui.Warning, Variant: nui.Outline, Disabled: rules.Busy()}
		}).OnClick(func() { rules.DisableAndExecuteAll(func(bool) {}) })
	})
}
