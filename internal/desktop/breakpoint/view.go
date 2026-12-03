// Package breakpoint builds the Breakpoint Rules section.
package breakpoint

import (
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/ruleview"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// View is the Breakpoint Rules sidebar and page. The shared rule view builds
// the list and page; this one adds the phases and Disable & Execute All.
type View struct {
	*ruleview.View[store.BreakpointRule, *store.BreakpointRule]
	Data *store.Store

	editorKey    string
	methodChoice widgets.SelectState[string]
}

// New returns the section of a window.
func New(data *store.Store, host ruleview.Host, dispatcher *shortcuts.Dispatcher) *View {
	v := &View{Data: data}
	v.View = ruleview.New(ruleview.Kind[store.BreakpointRule]{
		Key:       "breakpoint",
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

func badges(c *ui.Context, theme nui.Theme, rule *store.BreakpointRule) {
	if rule.Method != "" {
		nui.Badge(c.Key("method"), theme, rule.Method, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Subtle, Size: nui.SM})
	}
	if rule.BreakRequest {
		nui.Badge(c.Key("request"), theme, locales.BreakpointsPhaseRequest(), nui.BadgeOptions{Color: nui.Primary, Variant: nui.Subtle, Size: nui.SM})
	}
	if rule.BreakResponse {
		nui.Badge(c.Key("response"), theme, locales.BreakpointsPhaseResponse(), nui.BadgeOptions{Color: nui.Info, Variant: nui.Subtle, Size: nui.SM})
	}
}

// tools offers Disable & Execute All while exchanges wait.
func (v *View) tools(c *ui.Context, theme nui.Theme) {
	if v.Data.BreakpointQueue == nil || len(v.Data.BreakpointQueue.Items) == 0 {
		return
	}
	rules := v.Data.Breakpoint
	nui.Button(c.Key("disable-execute-all"), theme, locales.BreakpointsDisableExecuteAll(), nui.ButtonOptions{Size: nui.SM, Color: nui.Warning, Variant: nui.Outline, Disabled: rules.Busy()}).OnClick(func() { rules.DisableAndExecuteAll(func(bool) {}) })
}
