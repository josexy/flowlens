// Package rewrite builds the Rewrite Rules section.
package rewrite

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/ruleview"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Host is what the section needs from the rest of the application.
type Host struct {
	// Preview tests a rule against a URL.
	Preview func(rule store.RewriteRule, method, url string) (rewriteservice.PreviewResult, error)
	// PreviewBody tests a regular expression against sample text.
	PreviewBody func(ctx context.Context, action rewriteservice.BodyAction, input string) (rewriteservice.BodyPreviewResult, error)
	// Kbds returns the keys of a command.
	Kbds func(commandID string) []string
	// Select shows the Rewrite Rules section.
	Select func()
}

// View is the Rewrite Rules sidebar and page. The shared rule view builds the
// list and page; this one adds the rewrite form and its previews.
type View struct {
	*ruleview.View[store.RewriteRule, *store.RewriteRule]
	Data     *store.Store
	Host     Host
	Notifier *widgets.Notifier

	forms     map[string]*ruleForm
	clipboard *string
}

// New returns the section of a window.
func New(data *store.Store, host Host, dispatcher *shortcuts.Dispatcher, notifier *widgets.Notifier) *View {
	v := &View{Data: data, Host: host, Notifier: notifier, forms: map[string]*ruleForm{}}
	v.View = ruleview.New(ruleview.Kind[store.RewriteRule]{
		Key:       "rewrite",
		Icon:      lucide.Repeat2,
		Title:     locales.MenuRewriteRules,
		EnableAll: locales.RewriteRulesEnableAll,
		NoRules:   locales.RewriteRulesNoRules,
		QuitTitle: locales.RewriteRulesQuitTitle,
		Search:    func(rule *store.RewriteRule) string { return rule.Name + "\n" + rule.Method + "\n" + rule.URLPattern },
		Badges:    badges,
		Form:      v.form,
	}, func() *store.RewriteStore { return data.Rewrite }, ruleview.Host{Kbds: host.Kbds, Select: host.Select}, dispatcher)
	return v
}

func actionLabel(rule *store.RewriteRule) string {
	if rule.UnavailableReason != "" {
		return locales.RewriteRulesUnavailable()
	}
	switch rule.Action.Type {
	case rewriteservice.ActionRedirect:
		return locales.RewriteRulesActionRedirect()
	case rewriteservice.ActionResponse:
		return locales.RewriteRulesActionResponse()
	default:
		return locales.RewriteRulesActionRequest()
	}
}

func actionColor(rule *store.RewriteRule) nui.Color {
	if rule.UnavailableReason != "" {
		return nui.Error
	}
	if rule.Action.Type == rewriteservice.ActionResponse {
		return nui.Info
	}
	return nui.Primary
}

func badges(c *ui.Context, theme nui.Theme, rule *store.RewriteRule) {
	nui.Badge(c.Key("method"), theme, rule.Method, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Subtle, Size: nui.SM})
	nui.Badge(c.Key("action"), theme, actionLabel(rule), nui.BadgeOptions{Color: actionColor(rule), Variant: nui.Subtle, Size: nui.SM})
}

// form builds a draft's editor, which keeps its state per editor key.
func (v *View) form(c *ui.Context, theme nui.Theme, draft *store.RewriteDraft) {
	form := v.forms[draft.EditorKey]
	if form == nil {
		form = newRuleForm(v)
		v.forms[draft.EditorKey] = form
	}
	form.build(c, theme, draft)
}

// prune closes the editors of drafts that are gone.
func (v *View) prune() {
	rewrite := v.Data.Rewrite
	live := map[string]bool{}
	for _, row := range rewrite.Rows() {
		if draft := rewrite.Draft(row.Key); draft != nil {
			live[draft.EditorKey] = true
		}
	}
	for key, form := range v.forms {
		if !live[key] {
			form.close()
			delete(v.forms, key)
		}
	}
}

// Content builds the page of the selected rule.
func (v *View) Content(c *ui.Context, theme nui.Theme) {
	if v.clipboard != nil {
		c.WriteClipboard(*v.clipboard)
		v.clipboard = nil
	}
	v.prune()
	v.View.Content(c, theme)
}
