package widgets

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// EditableRowsOptions adapts persistent row state to the common key/value
// presentation. Callers own row identity, insertion and removal semantics.
type EditableRowsOptions struct {
	Rows                             int
	RowKey                           func(int) any
	Enabled                          func(int) *bool
	Key, Value                       func(int) *string
	Remove                           func(int)
	Changed                          func(int)
	ValidateName                     func(string) bool
	KeyPlaceholder, ValuePlaceholder string
}

// EditableRows adapts header and query drafts to the shared grid.
func EditableRows(theme nui.Theme, read func() EditableRowsOptions) {
	number := func(i int) string { return strconv.Itoa(i + 1) }
	PaneContent(func() {
		EditableGrid(theme, func() EditableGridOptions {
			o := read()
			if o.KeyPlaceholder == "" {
				o.KeyPlaceholder = locales.WorkspaceHttpRequestHeaderKeyPlaceholder()
			}
			if o.ValuePlaceholder == "" {
				o.ValuePlaceholder = locales.WorkspaceHttpRequestHeaderValuePlaceholder()
			}
			return EditableGridOptions{
				Label: o.KeyPlaceholder, Rows: o.Rows, RowKey: o.RowKey, Resizable: true,
				Enabled: o.Enabled, Key: o.Key, Value: o.Value, Changed: o.Changed,
				EnabledLabel: func(i int) string {
					return o.KeyPlaceholder + " " + number(i) + " " + locales.WorkspaceHttpRequestFormDataColEnabled()
				},
				KeyLabel:       func(i int) string { return o.KeyPlaceholder + " " + number(i) },
				ValueLabel:     func(i int) string { return o.ValuePlaceholder + " " + number(i) },
				KeyPlaceholder: o.KeyPlaceholder, ValuePlaceholder: o.ValuePlaceholder,
				KeyTrailing: func(i int) {
					name := strings.TrimSpace(*o.Key(i))
					if o.ValidateName != nil && *o.Enabled(i) && name != "" && !o.ValidateName(name) {
						label := func() string { return locales.WorkspaceHttpRequestHeaderInvalidName(name) }
						icon := ui.Icon(lucide.CircleX()).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Error })).Label(label)
						nui.Tooltip(theme, icon, label, nui.TooltipOptions{})
					}
				},
				Actions: func(i int) {
					nui.Button(theme, "", func() nui.ButtonOptions {
						return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: lucide.CircleMinus(), AccessibleLabel: locales.WorkspaceHttpRequestFormDataRowMenuDelete() + " " + number(i)}
					}).OnClick(func() { read().Remove(i) })
				},
			}
		})
	})
}
