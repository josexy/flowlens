package editor

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	desktoptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// requestLine is the strip above an editor's panes.
func requestLine(theme nui.Theme, key string) ui.Element {
	row := ui.Row().Key(key).Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(6), s.Padding(4, 8), s.Background(func() s.Color { return theme.Get().MutedBackground }))
	return row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border }))
}

// urlField groups the optional method or scheme, the highlighted address
// and the MITM proxy toggle inside one border.
type urlField struct {
	url        *ui.Signal[string]
	scheme     *ui.Signal[string] // Set when a separate control holds the scheme.
	label      func() string
	leading    func()
	mitm       func() bool
	toggleMITM func()
	submit     func(string)
}

func (f urlField) build(theme nui.Theme) ui.Element {
	return widgets.RequestLineBox(theme).Key("url-group").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
		if f.leading != nil {
			f.leading()
		}
		ui.Row().Key("url").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Padding(0, 5, 0, 0)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				font := desktoptheme.FontSize(15)
				input := nui.Input(theme, f.url, func() nui.InputOptions {
					return nui.InputOptions{Label: f.label(), Placeholder: f.label(), Variant: nui.None, Size: nui.MD, OnSubmit: f.submit,
						Decoration: nui.Decoration{Slots: nui.Slots{nui.Root: s.Padding(0, 12), nui.Editor: font}}}
				})
				widgets.ProtectInputSelection(input, f.url)
				input.TextRanges(func() []ui.TextRange {
					if f.scheme != nil {
						return widgets.TargetTextRanges(f.scheme.Get()+"://", f.url.Get(), theme.Get())
					}
					return widgets.URLTextRanges(f.url.Get(), theme.Get())
				}).Style(s.Width(s.Fill))
			})
			mitmButton(theme, f.mitm, f.toggleMITM)
		})
	})
}

func mitmButton(theme nui.Theme, active func() bool, toggle func()) {
	label := func() string {
		if active() {
			return locales.WorkspaceHttpRequestDisableMitmProxy()
		}
		return locales.WorkspaceHttpRequestEnableMitmProxy()
	}
	button := ui.ButtonBase().Key("mitm").Style(s.Width(26), s.Height(26), s.NoShrink(true), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		theme.Style(func(t nui.Tokens) s.Attr {
			if active() {
				return s.Of(s.Background(t.Primary), s.TextColor(t.Inverted), s.Shadow(s.BoxShadow{Y: 4, Blur: 10, Color: t.Primary.Alpha(.24)}))
			}
			accent := s.TextColor(t.Primary)
			return s.Of(s.TextColor(t.Muted), s.Hover(accent), s.FocusVisible(accent))
		})).Label(label).AccessSelected(active).OnClick(toggle)
	button.Children(func() {
		ui.Icon(func() *ui.SVG {
			if active() {
				return lucide.ShieldCheck()
			}
			return lucide.Shield()
		}).Style(s.Width(16), s.Height(16))
	})
	nui.Tooltip(theme, button, label, nui.TooltipOptions{})
}

// Request actions share the URL field's height and leave room for longer labels.
func requestLineButton(theme nui.Theme, label func() string, options func() nui.ButtonOptions) ui.Element {
	c := ui.Current()
	return nui.Button(theme, label, func() nui.ButtonOptions {
		o := options()
		o.Size = nui.MD
		return o
	}).Style(s.MinWidth(110), s.Height(func() float32 { return max(widgets.RequestLineHeight, desktoptheme.TextSize(c, 14)*1.5+8) }),
		s.NoShrink(true), s.Justify(s.Center), s.Radius(4))
}

type lineAction struct {
	label, tooltip string
	icon           *ui.SVG
	color          nui.Color
	kbds           []string
	run            func()
}

// primaryAction keeps focus while the same button switches to Stop.
func primaryAction(theme nui.Theme, read func() lineAction) {
	action := ui.NewMemoFunc(read, nil)
	button := requestLineButton(theme, func() string { return action.Get().label }, func() nui.ButtonOptions {
		a := action.Get()
		return nui.ButtonOptions{Color: a.color, Leading: a.icon}
	})
	button.OnClick(func() { action.Peek().run() })
	nui.Tooltip(theme, button, func() string { return action.Get().tooltip }, func() nui.TooltipOptions { return nui.TooltipOptions{Kbds: action.Get().kbds} })
}
