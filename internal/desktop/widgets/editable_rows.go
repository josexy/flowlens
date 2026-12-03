package widgets

import (
	"strconv"
	"strings"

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
	ValidateName                     func(string) bool
	KeyPlaceholder, ValuePlaceholder string
}

func EditableRows(c *ui.Context, theme nui.Theme, options EditableRowsOptions) {
	if options.KeyPlaceholder == "" {
		options.KeyPlaceholder = locales.WorkspaceHttpRequestHeaderKeyPlaceholder()
	}
	if options.ValuePlaceholder == "" {
		options.ValuePlaceholder = locales.WorkspaceHttpRequestHeaderValuePlaceholder()
	}
	number := func(i int) string { return strconv.Itoa(i + 1) }
	PaneContent(c.Key("grid"), func() {
		EditableGrid(c, theme, EditableGridOptions{
			Label: options.KeyPlaceholder, Rows: options.Rows, RowKey: options.RowKey, Resizable: true,
			Enabled: options.Enabled, Key: options.Key, Value: options.Value,
			EnabledLabel: func(i int) string {
				return options.KeyPlaceholder + " " + number(i) + " " + locales.WorkspaceHttpRequestFormDataColEnabled()
			},
			KeyLabel:       func(i int) string { return options.KeyPlaceholder + " " + number(i) },
			ValueLabel:     func(i int) string { return options.ValuePlaceholder + " " + number(i) },
			KeyPlaceholder: options.KeyPlaceholder, ValuePlaceholder: options.ValuePlaceholder,
			KeyTrailing: func(i int) {
				name := strings.TrimSpace(*options.Key(i))
				if options.ValidateName != nil && *options.Enabled(i) && name != "" && !options.ValidateName(name) {
					icon := ui.Icon(c.Key("invalid"), lucide.CircleX()).Size(16, 16).Shrink(0).TextColor(theme.Error).Label(locales.WorkspaceHttpRequestHeaderInvalidName(name))
					nui.Tooltip(c, theme, icon, locales.WorkspaceHttpRequestHeaderInvalidName(name), nui.TooltipOptions{})
				}
			},
			Actions: func(i int) {
				nui.Button(c.Key("remove"), theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: lucide.CircleMinus(), AccessibleLabel: locales.WorkspaceHttpRequestFormDataRowMenuDelete() + " " + number(i)}).
					OnClick(func() { options.Remove(i) })
			},
		})
	})
}
