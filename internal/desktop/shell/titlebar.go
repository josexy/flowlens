package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const mainTitleBarHeight = 38

func (a *App) titleBar(c *ui.Context, theme nui.Theme) {
	widgets.WindowFrame{
		MacOS: a.MacOS, LeadingTitle: true, Title: locales.AppTitle(), Height: mainTitleBarHeight,
		Trailing: a.TitleBarTrailing,
		Minimize: a.Host.MinimizeWindow, ToggleMaximize: a.Host.ToggleMaximizeWindow, IsMaximized: a.Host.IsWindowMaximized, Close: a.Host.CloseWindow,
	}.Build(c, theme)
}
