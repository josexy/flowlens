package rewrite

import (
	"context"
	"strconv"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// matchTest tries a URL against the rule without sending anything.
type matchTest struct {
	method, url *ui.Signal[string]
	changed     *ui.Signal[struct{}]
	result      *rewriteservice.PreviewResult
	err         string
	busy        bool
	sequence    int
	seen        *store.RewriteRule
}

func (m *matchTest) invalidate() {
	m.sequence++
	m.result, m.err, m.busy, m.seen = nil, "", false, nil
	m.changed.Notify()
}

func (m *matchTest) run(v *View, rule *store.RewriteRule) {
	defer m.changed.Notify()
	m.sequence++
	sequence := m.sequence
	m.seen = v.Data.Rewrite.CloneRule(*rule)
	m.busy, m.err, m.result = false, "", nil
	rewrite := v.Data.Rewrite
	if !rewrite.Validate(rewrite.SelectedID) {
		m.err = locales.RewriteRulesValidationFixFields()
		return
	}
	m.busy = true
	candidate, method, url, preview := rewriteservice.CloneRule(*rule), m.method.Peek(), m.url.Peek(), v.Host.Preview
	runtime.Run(v.Data.Runtime.Jobs, "rewrite:match", func(context.Context) (rewriteservice.PreviewResult, error) {
		return preview(candidate, method, url)
	}, func(result rewriteservice.PreviewResult, err error) {
		if sequence != m.sequence || rewrite.SelectedRule() != rule {
			return
		}
		defer m.changed.Notify()
		m.busy = false
		if err != nil {
			m.err = err.Error()
			return
		}
		m.result = &result
	})
}

func (m *matchTest) build(theme nui.Theme, v *View, rule *store.RewriteRule) {
	ui.OnCleanup(m.invalidate)
	ui.Watch(v.Data.Rewrite.Observe, func(_, _ uint64) {
		if m.seen != nil && !rewriteservice.SameContent(*m.seen, *rule) {
			m.invalidate()
		}
	})
	ui.Watch(func() [2]string { return [2]string{m.method.Get(), m.url.Get()} }, func(_, _ [2]string) {
		if m.seen != nil {
			m.invalidate()
		}
	})
	previewCard(theme, locales.RewriteRulesPreview, locales.RewriteRulesPreviewHint, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(96), s.NoShrink(true)).Children(func() {
				nui.Input(theme, m.method, func() nui.InputOptions { return nui.InputOptions{Label: locales.RewriteRulesMethod() + " test"} }).Style(s.Width(s.Fill))
			})
			ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				nui.Input(theme, m.url, func() nui.InputOptions {
					return nui.InputOptions{Label: locales.RewriteRulesTestUrl(), Placeholder: locales.RewriteRulesTestUrl()}
				}).Style(s.Width(s.Fill))
			})
			nui.Button(theme, locales.RewriteRulesTestMatch, func() nui.ButtonOptions { m.changed.Get(); return nui.ButtonOptions{Loading: m.busy} }).OnClick(func() { m.run(v, rule) })
		})
		previewError(theme, func() string { m.changed.Get(); return m.err })
		ui.DynamicOn(func() *rewriteservice.PreviewResult { m.changed.Get(); return m.result }, func(result *rewriteservice.PreviewResult) {
			if result == nil {
				return
			}
			label, color := locales.RewriteRulesNotMatched, nui.Neutral
			if result.Matched {
				label, color = locales.RewriteRulesMatched, nui.Success
			}
			nui.Badge(theme, label, nui.BadgeOptions{Color: color, Variant: nui.Soft})
			line := func(value string) {
				ui.Text(value).Selectable().Style(apptheme.FontSize(12), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Text }), s.Width(s.Fill))
			}
			for i, item := range result.Captures {
				line(strconv.Itoa(i+1) + ": " + item)
			}
			if result.TargetURL != "" {
				hint(theme, locales.RewriteRulesExpandedTarget)
				line(result.TargetURL)
			}
		})
	})
}

func previewCard(theme nui.Theme, title, description func() string, body func()) {
	nui.Card(theme, func() nui.CardOptions { return nui.CardOptions{Title: title(), Description: description()} }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(body)
	}).Style(s.Width(s.Fill))
}

func previewError(theme nui.Theme, message func() string) {
	ui.Show(func() bool { return message() != "" }, func() {
		nui.Alert(theme, func() nui.AlertOptions {
			return nui.AlertOptions{Description: message(), Color: nui.Error, Variant: nui.Soft}
		})
	})
}

// bodyPreview tries a regular expression on sample text.
type bodyPreview struct {
	view *View

	sampleView, outputView            *widgets.CodeView
	sample                            string
	changed                           *ui.Signal[struct{}]
	previewing, busy, wrap, scheduled bool
	result                            *rewriteservice.BodyPreviewResult
	err                               string
	sequence                          int
	cancel, stopTimer                 func()
	diff                              *editor.DiffState
}

func newBodyPreview(v *View) *bodyPreview {
	p := &bodyPreview{view: v, wrap: true, sampleView: widgets.NewCodeView("plaintext", false), outputView: widgets.NewCodeView("plaintext", true), changed: ui.NewSignal(struct{}{})}
	return p
}

func (p *bodyPreview) cancelPending() {
	p.sequence++
	if p.stopTimer != nil {
		p.stopTimer()
		p.stopTimer = nil
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.busy, p.scheduled = false, false
}

func (p *bodyPreview) editSample() {
	p.cancelPending()
	p.previewing, p.result, p.err, p.diff = false, nil, "", nil
	if p.outputView.State().Buffer.Len() > 0 {
		p.outputView.SetText("")
	}
	p.changed.Notify()
}

func (p *bodyPreview) hasPreview() bool { return p.previewing && p.result != nil }

func (p *bodyPreview) largeSample() bool { return widgets.RequiresPlainText(p.sample) }

func (p *bodyPreview) largeResult() bool {
	return p.result != nil && (p.largeSample() || widgets.RequiresPlainText(p.result.Output))
}

func (p *bodyPreview) showDiff() bool { return p.hasPreview() && !p.largeResult() }

func (p *bodyPreview) canCopy() bool { return !p.previewing || (p.hasPreview() && !p.busy) }

func (p *bodyPreview) effectiveWrap() bool { return p.wrap && !p.largeSample() && !p.largeResult() }

func (p *bodyPreview) run(body *rewriteservice.BodyAction) {
	defer p.changed.Notify()
	p.cancelPending()
	p.previewing, p.err = true, ""
	if len(p.sample) > maxPreviewSampleSize {
		p.result, p.err, p.diff = nil, locales.RewriteRulesRegexTestTooLarge(), nil
		return
	}
	sequence := p.sequence
	p.busy = true
	action, input := rewriteservice.BodyAction{Mode: "regex", Pattern: body.Pattern, Replacement: body.Replacement}, p.sample
	jobs, preview := p.view.Data.Runtime.Jobs, p.view.Host.PreviewBody
	const job = "rewrite:preview-body"
	p.cancel = func() { jobs.Cancel(job) }
	runtime.Run(jobs, job, func(ctx context.Context) (rewriteservice.BodyPreviewResult, error) {
		return preview(ctx, action, input)
	}, func(result rewriteservice.BodyPreviewResult, err error) {
		if sequence != p.sequence {
			return
		}
		defer p.changed.Notify()
		p.cancel, p.busy, p.diff = nil, false, nil
		if err != nil {
			p.result, p.err = nil, err.Error()
			return
		}
		p.result = &result
		if p.showDiff() {
			p.diff = &editor.DiffState{Old: editor.NewBuffer(p.sample), New: editor.NewBuffer(result.Output), Layout: editor.DiffUnified, ExpandUnchanged: true}
		} else {
			p.outputView.SetText(result.Output)
		}
	})
}

func (p *bodyPreview) syncInputs(c *ui.Context, body *rewriteservice.BodyAction) {
	p.sampleView.OnChange = func(text string) { p.sample = text; p.changed.Notify() }
	ui.OnCleanup(func() {
		p.editSample()
		p.sample = ""
		p.sampleView = widgets.NewCodeView("plaintext", false)
	})
	ui.Watch(func() [3]string {
		p.view.Data.Rewrite.Observe()
		p.changed.Get()
		return [3]string{body.Pattern, body.Replacement, p.sample}
	}, func(now, last [3]string) {
		if now[2] != last[2] {
			p.sampleView.SetText(now[2])
		}
		if !p.previewing {
			return
		}
		p.cancelPending()
		p.busy, p.scheduled, p.err = true, true, ""
		p.stopTimer = c.After(bodyPreviewDelay, func() {
			p.stopTimer = nil
			p.run(body)
		})
		p.changed.Notify()
	})
	ui.WatchFunc(p.changed.Get, func(_, _ struct{}) {
		p.sampleView.SetReadOnly(p.previewing)
		p.sampleView.SetWordWrap(p.wrap && !p.largeSample())
	}, nil)
}

func (p *bodyPreview) copy(c *ui.Context) {
	if !p.canCopy() {
		return
	}
	text := p.sample
	if p.previewing {
		text = p.result.Output
	}
	c.WriteClipboard(text)
	p.view.Notifier.Success(locales.DetailBodyCopied())
}

func (p *bodyPreview) build(theme nui.Theme, body *rewriteservice.BodyAction) {
	p.syncInputs(ui.Current(), body)
	previewCard(theme, locales.RewriteRulesRegexTest, locales.RewriteRulesRegexTestHint, func() {
		ui.Column().Style(s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }), s.Overflow(s.Clip)).Children(func() {
			p.toolbar(theme, body)
			ui.Box().Style(s.Width(s.Fill), s.Height(288), s.Background(func() s.Color { return theme.Get().Background })).Children(p.content)
		})
		ui.Show(func() bool { p.changed.Get(); return p.busy }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				widgets.Spinner(theme)
				hint(theme, locales.RewriteRulesRegexTestUpdating)
			})
		})
		ui.DynamicOn(func() *rewriteservice.BodyPreviewResult {
			p.changed.Get()
			if p.busy {
				return nil
			}
			return p.result
		}, func(result *rewriteservice.BodyPreviewResult) {
			if result == nil {
				return
			}
			label, color := locales.RewriteRulesNotMatched, nui.Neutral
			if result.MatchCount > 0 {
				color = nui.Success
				label = func() string { return locales.RewriteRulesRegexTestMatches(strconv.Itoa(result.MatchCount)) }
			}
			nui.Badge(theme, label, nui.BadgeOptions{Color: color, Variant: nui.Soft})
		})
		previewError(theme, func() string { p.changed.Get(); return p.err })
	})
}

func (p *bodyPreview) toolbar(theme nui.Theme, body *rewriteservice.BodyAction) {
	c := ui.Current()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(6, 12), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Text(func() string {
			p.changed.Get()
			if p.previewing {
				return locales.RewriteRulesRegexTestOutput()
			}
			return locales.RewriteRulesRegexTestInput()
		}).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			button := func(icon *ui.SVG, label func() string, options func(*nui.ButtonOptions), run func()) {
				b := nui.Button(theme, "", func() nui.ButtonOptions {
					p.changed.Get()
					o := nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: icon, AccessibleLabel: label()}
					if options != nil {
						options(&o)
					}
					return o
				}).OnClick(run)
				nui.Tooltip(theme, b, label, nui.TooltipOptions{})
			}
			button(lucide.Copy(), func() string {
				p.changed.Get()
				if p.previewing {
					return locales.RewriteRulesRegexTestCopyOutput()
				}
				return locales.RewriteRulesRegexTestCopyInput()
			}, func(o *nui.ButtonOptions) { o.Disabled = !p.canCopy() }, func() { p.copy(c) })
			button(lucide.TextWrap(), locales.CommonWordWrap, func(o *nui.ButtonOptions) {
				o.Disabled = p.largeSample() || p.largeResult()
				if p.effectiveWrap() {
					o.Color = nui.Primary
				}
			}, func() { p.wrap = !p.wrap; p.changed.Notify() })
			ui.DynamicOn(func() bool { p.changed.Get(); return p.previewing }, func(previewing bool) {
				if previewing {
					button(lucide.Pencil(), locales.RewriteRulesRegexTestEdit, nil, p.editSample)
				} else {
					button(lucide.ScanText(), locales.RewriteRulesRegexTestPreview, nil, func() { p.run(body) })
				}
			})
		})
	})
}

func (p *bodyPreview) content() {
	c := ui.Current()
	font := p.view.Data.Settings.CodeFont
	ui.DynamicOn(func() *rewriteservice.BodyPreviewResult { p.changed.Get(); return p.result }, func(result *rewriteservice.BodyPreviewResult) {
		if result == nil {
			p.sampleView.BuildUnframed(font)
			return
		}
		diff := p.diff
		if diff == nil {
			p.outputView.BuildUnframed(font)
			return
		}
		type appearance struct {
			native *ui.Theme
			font   ui.Font
			wrap   bool
		}
		ui.Watch(func() appearance { p.changed.Get(); return appearance{c.Theme(), font(), p.effectiveWrap()} }, func(a, _ appearance) {
			f := a.font
			diff.Font = editor.Font{Family: f.Family, Size: f.Size, Weight: f.Weight, Italic: f.Italic, Features: f.Features}
			diff.Theme = apptheme.Editor(a.native)
			diff.Wrap = a.wrap
			diff.Refresh()
		})
		// The diff's nested editors read the locale as they mount. Keep that
		// dependency inside the diff so relabeling cannot clear the sample.
		ui.Dynamic(func() {
			editor.DiffView(diff).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}
