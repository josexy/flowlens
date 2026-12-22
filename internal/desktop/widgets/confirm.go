package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// ConfirmAction is a button in a confirmation dialog.
type ConfirmAction struct {
	Label string
	Color nui.Color
	Run   func()
}

// ConfirmRequest describes one confirmation. Dismissing the dialog counts as
// Cancel.
type ConfirmRequest struct {
	Title   string
	Message string
	Confirm ConfirmAction
	// A nonempty reason disables the primary action and explains why in the dialog.
	ConfirmDisabledReason func() string
	// Secondary is an optional extra choice, such as Discard beside Save.
	Secondary *ConfirmAction
	// CancelLabel names the cancel button. Empty hides the button.
	CancelLabel string
	OnCancel    func()
}

func (r *ConfirmRequest) confirmDisabled() bool {
	return r.ConfirmDisabledReason != nil && r.ConfirmDisabledReason() != ""
}

// ConfirmDialog shows one confirmation at a time for a window.
type ConfirmDialog struct {
	current *ui.Signal[*ConfirmRequest]
}

func (d *ConfirmDialog) request() *ui.Signal[*ConfirmRequest] {
	if d.current == nil {
		d.current = ui.NewSignal((*ConfirmRequest)(nil))
	}
	return d.current
}

// Ask replaces an existing confirmation and cancels the previous request.
func (d *ConfirmDialog) Ask(request ConfirmRequest) {
	d.Cancel()
	d.request().Set(&request)
}

// Accept runs the current confirmation once.
func (d *ConfirmDialog) Accept() {
	if r := d.request().Peek(); r != nil && !r.confirmDisabled() {
		d.finish(r, r.Confirm.Run)
	}
}

// Cancel dismisses the active confirmation.
func (d *ConfirmDialog) Cancel() {
	if r := d.request().Peek(); r != nil {
		d.finish(r, r.OnCancel)
	}
}

// Open reports whether a confirmation is showing.
func (d *ConfirmDialog) Open() bool { return d.request().Get() != nil }

func (d *ConfirmDialog) finish(request *ConfirmRequest, run func()) {
	if d.request().Peek() != request {
		return
	}
	d.current.Set(nil)
	if run != nil {
		run()
	}
}

// Build mounts a scoped modal per request. A stale close or action cannot
// settle the next request, including one opened in a completion callback.
func (d *ConfirmDialog) Build(theme nui.Theme) {
	ui.DynamicOn(d.request().Get, func(request *ConfirmRequest) {
		if request == nil {
			return
		}
		cancel := func() { d.finish(request, request.OnCancel) }
		nui.Modal(theme, ui.NewSignal(true), nui.ModalOptions{
			Title: request.Title, Width: nui.Set[float32](420), OnClose: cancel,
			Footer: func(palette nui.Theme) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
					if request.CancelLabel != "" {
						nui.Button(palette, request.CancelLabel, nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral}).OnClick(cancel)
					}
					if second := request.Secondary; second != nil {
						nui.Button(palette, second.Label, nui.ButtonOptions{Variant: nui.Outline, Color: second.Color}).OnClick(func() { d.finish(request, second.Run) })
					}
					nui.Button(palette, request.Confirm.Label, func() nui.ButtonOptions {
						return nui.ButtonOptions{Color: request.Confirm.Color, Disabled: request.confirmDisabled()}
					}).OnClick(func() { d.finish(request, request.Confirm.Run) })
				})
			},
		}, func(palette nui.Theme) {
			ui.Text(request.Message).Style(s.TextColor(func() s.Color { return palette.Get().Toned }))
			if reason := request.ConfirmDisabledReason; reason != nil {
				ui.Show(request.confirmDisabled, func() {
					ui.Text(reason).Style(s.Width(s.Fill), s.TextColor(func() s.Color { return palette.Get().Toned }))
				})
			}
		})
	})
}
