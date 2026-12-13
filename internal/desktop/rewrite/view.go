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

	forms map[string]*ruleForm
}

// New returns the section of a window.
func New(data *store.Store, host Host, dispatcher *shortcuts.Dispatcher, notifier *widgets.Notifier) *View {
	v := &View{Data: data, Host: host, Notifier: notifier, forms: map[string]*ruleForm{}}
	v.View = ruleview.New(ruleview.Kind[store.RewriteRule]{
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

func badges(theme nui.Theme, rule func() *store.RewriteRule) {
	nui.Badge(theme, func() string { return rule().Method }, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Subtle, Size: nui.SM})
	nui.Badge(theme, func() string { return actionLabel(rule()) }, func() nui.BadgeOptions {
		return nui.BadgeOptions{Color: actionColor(rule()), Variant: nui.Subtle, Size: nui.SM}
	})
}

// Keep the editor buffers with the draft even if its saved ID changes.
func (v *View) form(theme nui.Theme, draft *store.RewriteDraft) {
	form := v.forms[draft.EditorKey]
	if form == nil {
		form = newRuleForm(v)
		v.forms[draft.EditorKey] = form
	}
	form.build(theme, draft)
}

// prune closes the editors of drafts that are gone.
func (v *View) prune() {
	rewrite := v.Data.Rewrite
	live := map[string]bool{}
	for _, row := range rewrite.Rows() {
		draft := rewrite.Draft(row.Key)
		if draft == nil {
			continue
		}
		live[draft.EditorKey] = true
		// Revert can reuse the key but remove the replacement altogether.
		// Drop the buffer including its version log, even for a hidden rule.
		mode := draft.Rule.Action.Body.Mode
		form := v.forms[draft.EditorKey]
		if form != nil && (mode == "" || mode == "none") && form.replacement.State().Buffer.Version() != 0 {
			form.replacement = widgets.NewCodeView("plaintext", false)
		}
	}
	for key, form := range v.forms {
		if !live[key] {
			form.close()
			delete(v.forms, key)
		}
	}
}

// Overlay stays mounted when another section is active. An external
// deletion can therefore retire an old buffer without reopening its page.
func (v *View) Overlay(theme nui.Theme) {
	ui.Watch(v.Data.Rewrite.Observe, func(_, _ uint64) { v.prune() })
	v.View.Overlay(theme)
}
