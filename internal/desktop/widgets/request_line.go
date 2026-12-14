package widgets

import (
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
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
func RequestLineBox(theme nui.Theme) ui.Element {
	c := ui.Current()
	return ui.Row().Style(s.Height(func() float32 { return max(RequestLineHeight, apptheme.TextSize(c, 14)*1.5+8) }),
		s.NoShrink(true), s.Align(s.Center), s.Radius(4), s.Background(func() s.Color { return theme.Get().Background }), s.Overflow(s.Clip)).
		DrawOver(func(p *ui.Painter, r ui.Rect) { p.Border(r, theme.Peek().Border, 1, 4) })
}

// URLTextRanges colors the scheme, host, path, query and hash of a URL as it
// is edited.
func URLTextRanges(raw string, theme nui.Tokens) []ui.TextRange {
	colors := apptheme.URLPalette(theme.Dark)
	parsed := logic.ParseHighlightedURL(raw)
	offset := utf8.RuneCountInString(raw) - utf8.RuneCountInString(strings.TrimLeft(raw, " \t\r\n\v\f"))
	var ranges []ui.TextRange
	add := func(text string, color s.Color) {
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
func TargetTextRanges(origin, target string, theme nui.Tokens) []ui.TextRange {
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

// MethodSelect also offers custom verbs imported from a saved request.
func MethodSelect(theme nui.Theme, method *ui.Signal[string], methods []string, disabled func() bool) {
	extra := ui.NewMemo(func() string {
		value := method.Get()
		if !slices.Contains(methods, value) {
			return value
		}
		return ""
	})
	choices := func() []nui.Option[string] {
		items := make([]nui.Option[string], 0, len(methods)+1)
		for _, verb := range methods {
			items = append(items, nui.Option[string]{Value: verb, Label: verb})
		}
		if verb := extra.Get(); verb != "" {
			items = append(items, nui.Option[string]{Value: verb, Label: verb})
		}
		return items
	}
	color := func() s.Color { return apptheme.MethodColor(method.Get()) }
	requestLineSelect(theme, method, choices, func() string { return "Method" }, color, disabled).Style(s.Width(112))
}

// GRPCSchemeSelect occupies the same leading segment as an HTTP method.
func GRPCSchemeSelect(theme nui.Theme, scheme *ui.Signal[string]) ui.Element {
	choices := func() []nui.Option[string] {
		return []nui.Option[string]{{Value: "https", Label: locales.GrpcTLS()}, {Value: "http", Label: locales.GrpcPlain()}}
	}
	return requestLineSelect(theme, scheme, choices, locales.GrpcTLS, func() s.Color { return theme.Get().Primary }, nil)
}

func requestLineSelect(theme nui.Theme, value *ui.Signal[string], choices func() []nui.Option[string], label func() string, color func() s.Color, disabled func() bool) ui.Element {
	return ui.Row().Style(s.Height(s.Fill), s.NoShrink(true), s.Align(s.Center), s.BorderWidth(0, 1, 0, 0),
		theme.Style(func(t nui.Tokens) s.Attr {
			accent := color()
			return s.Of(s.Background(accent.Alpha(.05).Over(t.Background)), s.BorderColor(accent.Alpha(.22).Over(t.Border)))
		})).Children(func() {
		slots := nui.Slots{
			nui.Root:     s.Padding(0, 12),
			nui.Label:    s.Of(s.TextColor(color), s.FontWeight(700)),
			nui.Trailing: s.TextColor(color),
		}
		nui.Select(theme, value, choices, func() nui.SelectOptions {
			return nui.SelectOptions{Label: label(), Size: nui.MD, Variant: nui.None, Disabled: disabled != nil && disabled(), Decoration: nui.Decoration{Slots: slots}}
		}).Style(s.Width(s.Fill))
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
func FileDropArea(theme nui.Theme, options func() FileDropOptions) ui.Element {
	over := ui.NewSignal(false)
	model := ui.NewMemoFunc(options, nil)
	area := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(16),
		theme.Style(func(t nui.Tokens) s.Attr {
			if !over.Get() {
				return s.Attr{}
			}
			return s.Of(s.Background(t.Accented), s.BorderWidth(2), s.BorderColor(t.Primary), s.Radius(t.Radius))
		}))
	area.OnFileDragOver(over.Set).OnFileDrop(func(paths []string) {
		over.Set(false)
		if drop := model.Peek().OnDrop; drop != nil {
			drop(slices.Clone(paths))
		}
	})
	choose := func() {
		button := nui.Button(theme, locales.WorkspaceHttpRequestFileChoose, nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Size: nui.SM})
		button.OnClick(func() {
			if fn := model.Peek().OnChoose; fn != nil {
				fn()
			}
		})
		nui.Tooltip(theme, button, locales.WorkspaceHttpRequestFileChoose, nui.TooltipOptions{})
	}
	muted := s.TextColor(func() s.Color { return theme.Get().Muted })
	area.Children(func() {
		ui.DynamicOn(func() *logic.RequestFileValue { return model.Get().File }, func(file *logic.RequestFileValue) {
			if file == nil {
				if summary := model.Peek().Summary; summary != nil {
					summary()
				} else {
					ui.Icon(lucide.FileText()).Style(s.Width(28), s.Height(28), muted)
					ui.Text(locales.WorkspaceHttpRequestFileDropHint).Style(apptheme.FontSize(14), muted)
				}
				choose()
				return
			}
			ui.Icon(lucide.FileText()).Style(s.Width(28), s.Height(28), s.TextColor(func() s.Color { return theme.Get().Primary }))
			ui.Text(file.Name).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Text })).Selectable()
			ui.Text(func() string { return locales.WorkspaceHttpRequestFilePath() + ": " + file.Path }).Style(apptheme.FontSize(12), muted).Selectable()
			ui.Text(func() string { return locales.WorkspaceHttpRequestFileSize() + ": " + logic.FormatFileSize(file.Size) }).Style(apptheme.FontSize(12), muted)
			ui.Row().Style(s.Gap(8)).Children(func() {
				choose()
				nui.Button(theme, locales.WorkspaceHttpRequestFileClear, nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM}).
					OnClick(func() {
						if fn := model.Peek().OnClear; fn != nil {
							fn()
						}
					})
			})
		})
	})
	return area
}
