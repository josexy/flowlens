package widgets

import (
	"runtime"

	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	defaultTitleBarHeight = 32
	titleBarIconSize      = 18
	titleBarBrandWidth    = 44
	windowControlWidth    = 42
	windowControlIcon     = 16
	trailingDividerHeight = 16
)

// WindowFrame is the custom title bar a window draws.
type WindowFrame struct {
	// MacOS keeps the native window controls.
	MacOS bool
	// Title is the window or application name.
	Title string
	// LeadingTitle places the title after the 44 px app icon box on
	// Windows/Linux or after native traffic lights on macOS.
	LeadingTitle bool
	// Height overrides the default 32 px title bar height when positive.
	Height float32
	// Trailing builds right-aligned content inside the title bar, separated
	// from Windows/Linux window controls by a vertical divider.
	Trailing       func(c *ui.Context, theme nui.Theme)
	Minimize       func()
	ToggleMaximize func()
	IsMaximized    func() bool
	Close          func()
}

// Build draws the custom title bar.
func (f WindowFrame) Build(c *ui.Context, theme nui.Theme) {
	height := f.Height
	if height <= 0 {
		height = defaultTitleBarHeight
	}
	bar := c.TitleBar()
	row := ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Stretch).Height(max(bar.Height, height)).Padding(0, bar.Right, 0, bar.Left).DragWindow()
	row.Background(theme.Background).Draw(func(p *ui.Painter, bounds ui.Rect) {
		// Paint a single device pixel under the controls so their hover fills reach the edge.
		pixel := 1 / p.Scale()
		p.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + bounds.H - pixel, W: bounds.W, H: pixel}, theme.Border, 0)
	})
	row.Children(func() {
		if f.LeadingTitle {
			if !f.MacOS {
				ui.Box(c.Key("brand")).Width(titleBarBrandWidth).FillHeight().Center().Shrink(0).Children(func() {
					if icon := AppIcon(); icon != nil {
						ui.Image(c, icon).Size(titleBarIconSize, titleBarIconSize).Fit(ui.Contain).Shrink(0)
					}
				})
			}
			ui.Row(c.Key("title")).Grow(1).Basis(0).MinWidth(0).FillHeight().AlignItems(ui.Center).Clip().Children(func() {
				if f.Title != "" {
					ui.Text(c, f.Title).SingleLine().Shrink(1).FontSize(apptheme.TextSize(c, 14)).FontWeight(600).TextColor(theme.Text)
				}
			})
		} else {
			title := ui.Row(c.Key("title")).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Gap(10)
			if f.MacOS {
				title.Justify(ui.Center).PaddingX(88)
			} else {
				title.Padding(0, 0, 0, 12)
			}
			title.Children(func() {
				if icon := AppIcon(); icon != nil {
					ui.Image(c, icon).Size(titleBarIconSize, titleBarIconSize).Fit(ui.Contain).Shrink(0)
				}
				weight := 600
				if f.MacOS {
					weight = 500
				}
				ui.Text(c, f.Title).SingleLine().Shrink(1).FontSize(apptheme.TextSize(c, 14)).FontWeight(weight).TextColor(theme.Text)
			})
		}
		if f.Trailing != nil {
			// In a window too narrow for its content, the slot shrinks and clips
			// rather than pushing the window controls out of the window.
			trailing := ui.Row(c.Key("trailing")).Shrink(1).MinWidth(0).Clip().AlignItems(ui.Center)
			if f.MacOS {
				trailing.Padding(0, 10, 0, 0)
			} else {
				trailing.Padding(0, 8, 0, 0)
			}
			trailing.Children(func() {
				f.Trailing(c, theme)
			})
			if !f.MacOS {
				ui.Box(c.Key("trailing-divider")).Shrink(0).FillHeight().Center().Padding(0, 4, 0, 0).Children(func() {
					ui.Box(c).Size(1, trailingDividerHeight).Background(theme.Border)
				})
			}
		}
		if !f.MacOS {
			f.controls(c, theme)
		}
	})
}

// closeHoverColor is the platform's color for a hovered close button.
func closeHoverColor() ui.Color {
	if runtime.GOOS == "windows" {
		return ui.Hex("#e81123")
	}
	return ui.Hex("#cc0000")
}

func (f WindowFrame) controls(c *ui.Context, theme nui.Theme) {
	maximize, maximizeLabel := lucide.Square(), "Maximize"
	if f.IsMaximized != nil && f.IsMaximized() {
		maximize, maximizeLabel = lucide.Copy(), "Restore"
	}
	control := func(key, label string, icon *ui.SVG, danger bool, run func()) ui.Element {
		button := ui.ButtonBase(c.Key(key)).Width(windowControlWidth).FillHeight().Center().Shrink(0).Label(label)
		color := theme.Text.Alpha(0.9)
		switch {
		case (button.Hovered() || button.Pressed()) && danger:
			button.Background(closeHoverColor())
			color = ui.Hex("#ffffff")
		case button.Hovered() || button.Pressed():
			button.Background(ui.RGBA(128, 128, 128, 0.15))
			color = theme.Text
		}
		button.Children(func() {
			ui.Icon(c, icon).Size(windowControlIcon, windowControlIcon).TextColor(color)
		})
		if run != nil {
			button.OnClick(run)
		}
		return button
	}
	control("minimize", "Minimize", lucide.Minus(), false, f.Minimize)
	control("maximize", maximizeLabel, maximize, false, f.ToggleMaximize).MaximizeButton()
	control("close", "Close", lucide.X(), true, f.Close)
}
