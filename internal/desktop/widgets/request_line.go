package widgets

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// RequestLineHeight is the height of the controls of a request line.
const RequestLineHeight float32 = 30

// RequestLineBox is a bordered group of a request line.
func RequestLineBox(c *ui.Context, theme nui.Theme, key string) ui.Element {
	// Paint the outline over full-height children: rounding a layout border
	// and its content separately can leave a pixel gap at fractional scales.
	return ui.Row(c.Key(key)).Height(max(RequestLineHeight, apptheme.TextSize(c, 14)*1.5+8)).Shrink(0).AlignItems(ui.Center).Radius(4).Background(theme.Background).Clip().DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Stroke(r, theme.Border, 4, 1)
	})
}

// URLTextRanges colors the scheme, host, path, query and hash of a URL as it
// is edited.
func URLTextRanges(raw string, theme nui.Theme) []ui.TextRange {
	colors := apptheme.URLPalette(theme.Dark)
	parsed := logic.ParseHighlightedURL(raw)
	offset := utf8.RuneCountInString(raw) - utf8.RuneCountInString(strings.TrimLeft(raw, " \t\r\n\v\f"))
	var ranges []ui.TextRange
	add := func(text string, color ui.Color) {
		length := utf8.RuneCountInString(text)
		if length > 0 {
			ranges = append(ranges, ui.TextRange{Start: offset, End: offset + length, Color: color})
		}
		offset += length
	}
	add(parsed.Scheme, theme.Muted)
	add(parsed.Host, colors.Host)
	add(parsed.Path, colors.Path)
	if parsed.HasQuery {
		add("?", colors.QueryPunct)
		for index, item := range parsed.QueryItems {
			if index > 0 {
				add("&", colors.QueryPunct)
			}
			add(item.Key, colors.QueryKey)
			if item.HasEquals {
				add("=", colors.QueryPunct)
				add(item.Value, colors.QueryValue)
			}
		}
	}
	add(parsed.Hash, colors.Hash)
	return ranges
}

// TargetTextRanges colors a path-and-query target shown after a fixed origin,
// such as "https://example.com", as URLTextRanges colors the whole URL.
func TargetTextRanges(origin, target string, theme nui.Theme) []ui.TextRange {
	shift := utf8.RuneCountInString(origin)
	var ranges []ui.TextRange
	for _, r := range URLTextRanges(origin+target, theme) {
		r.Start, r.End = max(r.Start-shift, 0), r.End-shift
		if r.End > r.Start {
			ranges = append(ranges, r)
		}
	}
	return ranges
}

// MethodSelect is the method chooser at the start of a URL group, tinted with
// the method's color. A method outside methods is offered after them.
func MethodSelect(c *ui.Context, theme nui.Theme, method *string, state *SelectState[string], methods []string, disabled bool) {
	color := apptheme.MethodColor(*method)
	box := ui.Row(c.Key("method")).Width(112).FillHeight().Shrink(0).AlignItems(ui.Center).Background(color.Alpha(0.05).Over(theme.Background))
	box.BorderWidth(0, 1, 0, 0).BorderColor(color.Alpha(0.22).Over(theme.Border))
	box.Children(func() {
		extra := ""
		if !slices.Contains(methods, *method) {
			extra = *method
		}
		choices := state.Prepare(strings.Join(methods, " ")+"|"+extra, func() []nui.Option[string] {
			options := make([]nui.Option[string], 0, len(methods)+1)
			for _, value := range methods {
				options = append(options, nui.Option[string]{Value: value, Label: value})
			}
			if extra != "" {
				options = append(options, nui.Option[string]{Value: extra, Label: extra})
			}
			return options
		})
		nui.Select(c, theme, method, choices, nui.SelectOptions{
			Label: "Method", Size: nui.MD, Variant: nui.None, Disabled: disabled,
			UI: nui.Styles{
				nui.Root:     {Foreground: nui.Set(color), Weight: nui.Set(700), PaddingX: nui.Set[float32](12)},
				nui.Trailing: {Foreground: nui.Set(color)},
			},
		}).FillWidth()
	})
}

// FileDropOptions configures FileDropArea. Picking, resolving, and discarding
// stale results stay with the caller.
type FileDropOptions struct {
	// File is the chosen file, or nil.
	File *logic.RequestFileValue
	// Summary, when set, replaces the drop hint while no file is chosen.
	Summary func()
	// OnChoose opens a file picker.
	OnChoose func()
	// OnDrop receives the paths dropped on the area.
	OnDrop func(paths []string)
	// OnClear discards the chosen file.
	OnClear func()
}

// FileDropArea chooses one file by picking or dropping, and shows the chosen
// file's name, path, and size.
func FileDropArea(c *ui.Context, theme nui.Theme, key string, options FileDropOptions) {
	area := ui.Column(c.Key(key)).Fill().Center().Gap(10).Padding(16)
	if area.FileDragOver() {
		area.Background(theme.Accented).Border(2, theme.Primary).Radius(theme.Radius)
	}
	if dropped := area.DroppedFiles(); len(dropped) > 0 && options.OnDrop != nil {
		options.OnDrop(dropped)
	}
	choose := func() {
		button := nui.Button(c.Key("choose"), theme, locales.WorkspaceHttpRequestFileChoose(), nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Size: nui.SM})
		if options.OnChoose != nil {
			button.OnClick(options.OnChoose)
		}
		nui.Tooltip(c, theme, button, locales.WorkspaceHttpRequestFileChoose(), nui.TooltipOptions{})
	}
	area.Children(func() {
		chosen := options.File
		if chosen == nil {
			if options.Summary != nil {
				options.Summary()
			} else {
				ui.Icon(c, lucide.FileText()).Size(28, 28).TextColor(theme.Muted)
				ui.Text(c, locales.WorkspaceHttpRequestFileDropHint()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Muted)
			}
			choose()
			return
		}
		ui.Icon(c, lucide.FileText()).Size(28, 28).TextColor(theme.Primary)
		ui.Text(c, chosen.Name).FontSize(apptheme.TextSize(c, 14)).Bold().TextColor(theme.Text).Selectable()
		ui.Text(c, locales.WorkspaceHttpRequestFilePath()+": "+chosen.Path).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted).Selectable()
		ui.Text(c, locales.WorkspaceHttpRequestFileSize()+": "+logic.FormatFileSize(chosen.Size)).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted)
		ui.Row(c).Gap(8).Children(func() {
			choose()
			clearButton := nui.Button(c.Key("clear"), theme, locales.WorkspaceHttpRequestFileClear(), nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM})
			if options.OnClear != nil {
				clearButton.OnClick(options.OnClear)
			}
		})
	})
}
