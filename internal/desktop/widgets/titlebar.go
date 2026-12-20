package widgets

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	titleBarHeight     = 32
	titleBarIconSize   = 18
	windowControlWidth = 42
	windowControlIcon  = 16
)

// WindowFrame is the title bar a window draws in custom title bar mode.
type WindowFrame struct {
	Custom bool
	// MacOS keeps the native window controls.
	MacOS          bool
	Title          func() string
	Minimize       func()
	ToggleMaximize func()
	IsMaximized    func() bool
	Close          func()
}

// BuildPage gives secondary windows the same muted page as Settings.
// Use the original theme for the title bar, sidebars and footer surfaces.
func (f WindowFrame) BuildPage(theme nui.Theme, content func(controls nui.Theme)) ui.Element {
	return MutedPage(theme, func(controls nui.Theme) {
		f.Build(theme)
		content(controls)
	})
}

// Build draws the title bar, or nothing in system title bar mode.
func (f WindowFrame) Build(theme nui.Theme) {
	c := ui.Current()
	if !f.Custom {
		return
	}
	bar := c.TitleBar()
	row := ui.Row().DragWindow().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Stretch), s.Dynamic(func() s.Attr {
		metrics := bar.Get()
		return s.Of(s.Height(max(metrics.Height, titleBarHeight)), s.Padding(0, metrics.Right, 0, metrics.Left))
	}), theme.Style(func(t nui.Tokens) s.Attr { return s.Background(t.Background) }))
	row.Draw(func(p *ui.Painter, bounds ui.Rect) {
		// One device pixel leaves the hover targets flush with the lower edge.
		pixel := 1 / p.Scale()
		p.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + bounds.H - pixel, W: bounds.W, H: pixel}, theme.Peek().Border, 0)
	})
	row.Children(func() {
		title := ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(10))
		if f.MacOS {
			title.Style(s.Justify(s.Center), s.Padding(0, 88))
		} else {
			title.Style(s.Padding(0, 0, 0, 12))
		}
		title.Children(func() {
			if icon := AppIcon(); icon != nil {
				ui.Image(icon).Fit(ui.Contain).Style(s.Width(titleBarIconSize), s.Height(titleBarIconSize), s.NoShrink(true))
			}
			weight := 600
			if f.MacOS {
				weight = 500
			}
			if f.Title != nil {
				ui.Text(f.Title).Style(s.SingleLine(true), s.Shrink(1), apptheme.FontSize(14), s.FontWeight(s.Weight(weight)), s.TextColor(func() s.Color { return theme.Get().Text }))
			}
		})
		if !f.MacOS {
			f.controls(theme)
		}
	})
}

// closeHoverColor is the platform's color for a hovered close button.
func closeHoverColor() s.Color {
	if runtime.GOOS == "windows" {
		return s.Hex("#e81123")
	}
	return s.Hex("#cc0000")
}

func (f WindowFrame) controls(theme nui.Theme) {
	size := ui.Current().Size()
	maximized := ui.NewMemo(func() bool {
		// Native maximize and restore both change the content size.
		size.Get()
		return f.IsMaximized != nil && f.IsMaximized()
	})
	control := func(label func() string, icon func() *ui.SVG, danger bool, run func()) ui.Element {
		hover := s.RGBA(128, 128, 128, 0.15)
		if danger {
			hover = closeHoverColor()
		}
		bg := s.Background(hover)
		button := ui.ButtonBase().Label(label).Style(s.Width(windowControlWidth), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), theme.Style(func(t nui.Tokens) s.Attr {
			ink := t.Text
			if danger {
				ink = s.RGB(255, 255, 255)
			}
			return s.Of(s.TextColor(t.Text.Alpha(0.9)), s.Hover(bg, s.TextColor(ink)), s.Pressed(bg, s.TextColor(ink)))
		}))
		button.Children(func() {
			ui.Icon(icon).Style(s.Width(windowControlIcon), s.Height(windowControlIcon))
		})
		if run != nil {
			button.OnClick(run)
		}
		return button
	}
	control(func() string { return "Minimize" }, lucide.Minus, false, f.Minimize)
	control(func() string {
		if maximized.Get() {
			return "Restore"
		}
		return "Maximize"
	}, func() *ui.SVG {
		if maximized.Get() {
			return lucide.Copy()
		}
		return lucide.Square()
	}, false, f.ToggleMaximize).MaximizeButton()
	control(func() string { return "Close" }, lucide.X, true, f.Close)
}
