package widgets

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// The detail dialogs of SSE messages, WebSocket messages and Python console
// entries share 1.0.5's frame: min(960px, 92vw) wide, with a header row and
// a bordered content area min(70vh, 720px) tall.
const (
	detailDialogMaxWidth     = 960
	detailDialogWidthShare   = 0.92
	detailContentMaxHeight   = 720
	detailContentHeightShare = 0.7
)

// DetailDialogSize returns the width of a detail dialog and the height of
// its content area in a window of width × height.
func DetailDialogSize(width, height float32) (dialog, content float32) {
	return min(detailDialogMaxWidth, width*detailDialogWidthShare), min(height*detailContentHeightShare, detailContentMaxHeight)
}

// DetailAction is an icon action of a detail dialog: a ghost button with a
// tooltip, drawn in the primary color while Pressed.
type DetailAction struct {
	Key   string
	Icon  *ui.SVG
	Label string
	// Toggle marks an action that is on or off, as Wrap: Pressed tells
	// assistive technology which.
	Toggle   bool
	Pressed  bool
	Disabled bool
	Run      func()
}

// DetailWrap is the Wrap of a detail dialog. It is off each time the dialog
// opens, as each 1.0.5 dialog's wrap flag was.
type DetailWrap struct{ on *ui.Signal[bool] }

func (w *DetailWrap) value() *ui.Signal[bool] {
	if w.on == nil {
		w.on = ui.NewSignal(false)
	}
	return w.on
}

// On reports whether the dialog wraps its text.
func (w *DetailWrap) On() bool { return w.value().Get() }

// Action returns the Wrap action for the current dialog.
func (w *DetailWrap) Action(label string) DetailAction {
	return DetailAction{Key: "wrap", Icon: lucide.TextWrap(), Label: label, Toggle: true, Pressed: w.On(), Run: func() { w.on.Set(!w.on.Peek()) }}
}

// DetailDialogOptions describe a detail dialog.
type DetailDialogOptions struct {
	Title string
	// Lead, when set, builds a row above the header row, as the badges of an
	// SSE message.
	Lead func(theme nui.Theme)
	// Header builds the start of the header row, before the actions.
	Header func(theme nui.Theme)
	// Actions end the header row.
	Actions []DetailAction
	// Wrap, when set, is turned off as the dialog opens.
	Wrap *DetailWrap
	// Content fills the content area.
	Content func(theme nui.Theme)
}

// DetailDialog mounts content once per opening. Size, action availability
// and labels follow changes while an editor or selection stays mounted.
func DetailDialog(theme nui.Theme, open *ui.Signal[bool], options func() DetailDialogOptions) {
	size := ui.Current().Size()
	o := ui.NewMemoFunc(options, nil)
	ui.Watch(open.Get, func(on, _ bool) {
		if wrap := o.Peek().Wrap; on && wrap != nil {
			wrap.value().Set(false)
		}
	})
	nui.Modal(theme, open, func() nui.ModalOptions {
		window := size.Get()
		width, _ := DetailDialogSize(window.Width, window.Height)
		return nui.ModalOptions{Title: o.Get().Title, Width: nui.Set(width)}
	}, func(palette nui.Theme) {
		content := o.Peek()
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			if content.Lead != nil {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() { content.Lead(palette) })
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
					if content.Header != nil {
						content.Header(palette)
					}
				})
				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(4)).Children(func() {
					ids := ui.NewMemoFunc(func() []string {
						var keys []string
						for _, a := range o.Get().Actions {
							keys = append(keys, a.Key)
						}
						return keys
					}, slices.Equal)
					ui.For(ids, func(key string) string { return key }, func(key string) {
						detailActionButton(palette, func() DetailAction {
							for _, a := range o.Get().Actions {
								if a.Key == key {
									return a
								}
							}
							return DetailAction{Disabled: true}
						})
					})
				})
			})
			ui.Column().Style(s.Width(s.Fill), s.Height(func() float32 {
				window := size.Get()
				_, height := DetailDialogSize(window.Width, window.Height)
				return height
			}), s.NoShrink(true), s.MinHeight(0), s.Overflow(s.Clip), s.BorderWidth(1),
				palette.Style(func(t nui.Tokens) s.Attr { return s.Of(s.BorderColor(t.Border), s.Background(t.Elevated)) })).Children(func() {
				if content.Content != nil {
					content.Content(palette)
				}
			})
		})
	})
}

func detailActionButton(theme nui.Theme, action func() DetailAction) {
	button := nui.Button(theme, "", func() nui.ButtonOptions {
		a := action()
		color := nui.Neutral
		if a.Pressed {
			color = nui.Primary
		}
		return nui.ButtonOptions{Variant: nui.Ghost, Color: color, Size: nui.SM, Square: true, Leading: a.Icon, AccessibleLabel: a.Label, Disabled: a.Disabled, Active: a.Toggle && a.Pressed}
	})
	button.OnClick(func() {
		if a := action(); !a.Disabled && a.Run != nil {
			a.Run()
		}
	})
	nui.Tooltip(theme, button, func() string { return action().Label }, nui.TooltipOptions{})
}
