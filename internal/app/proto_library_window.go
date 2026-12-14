package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type protoLibraryWindowController struct {
	data              *store.Store
	library           *protolibrary.Manager
	window            *mygo.Window
	blocked, canClose func() bool
}

func (c *protoLibraryWindowController) open() bool {
	if c.blocked() {
		return false
	}
	if c.window != nil {
		showWindow(c.window)
		return true
	}
	options := mygo.WindowOptions{Width: 1080, Height: 720, MinWidth: 860, MinHeight: 560}
	frame := secondaryFrame(&options, c.data.Settings.UsesCustomFrame(), locales.GrpcLibrary, func() *mygo.Window { return c.window })
	options.Content = ui.View(func() {
		c.library.Build(frame, func() nui.AppConfig { return c.data.Settings.Theme().Config })
	})
	window := mygo.NewWindow(options)
	c.window = window
	registerSecondary(c.data, "protoLibrary", window, frame)
	window.OnClose(func(event *mygo.CloseEvent) {
		if !c.canClose() && c.library.Saving() {
			event.PreventDefault()
		}
	})
	window.OnClosed(func() {
		c.library.End()
		c.window = nil
	})
	showWindow(window)
	return true
}

func (c *protoLibraryWindowController) pick(kind protolibrary.InputKind) ([]string, error) {
	opts := mygo.OpenDialogOptions{Parent: c.window}
	switch kind {
	case protolibrary.Directory:
		opts.Directory = true
	case protolibrary.Files:
		opts.Multiple = true
		opts.Filters = []mygo.FileFilter{{Name: locales.GrpcImportFiles(), Extensions: []string{"proto"}}}
	}
	return mygo.Dialog.Open(opts)
}
