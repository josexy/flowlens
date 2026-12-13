package inspect

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type headersPaneOptions struct {
	title      string
	fields     []logic.HeaderField
	sort       *logic.HeaderSortOrder
	warning    string
	jsonLabel  string
	sortLabel  string
	textLabel  string
	jsonCopied string
	textCopied string
	sorted     func(string) string
}

func nextHeaderSort(order logic.HeaderSortOrder) logic.HeaderSortOrder {
	switch order {
	case logic.HeaderSortDefault:
		return logic.HeaderSortAsc
	case logic.HeaderSortAsc:
		return logic.HeaderSortDesc
	default:
		return logic.HeaderSortDefault
	}
}

func headerSortLabel(order logic.HeaderSortOrder) string {
	switch order {
	case logic.HeaderSortAsc:
		return locales.DetailHeaderSortAsc()
	case logic.HeaderSortDesc:
		return locales.DetailHeaderSortDesc()
	default:
		return locales.DetailHeaderSortDefault()
	}
}

func iconButton(theme nui.Theme, key string, icon *ui.SVG, label string, disabled bool, run func()) ui.Element {
	button := nui.Button(theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: icon, AccessibleLabel: label, Disabled: disabled}).Key(key)
	if !disabled && run != nil {
		button.OnClick(run)
	}
	nui.Tooltip(theme, button, label, nui.TooltipOptions{})
	return button
}

func emptyState(theme nui.Theme, icon *ui.SVG, title string) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		widgets.EmptyState(theme, func() nui.EmptyOptions { return nui.EmptyOptions{Icon: icon, Title: title} })
	})
}

// fieldsTable shows fields in a compact grid, as 1.0.5's HeadersTable.
// trailing, when set, builds a control after a row's value.
func fieldsTable(theme nui.Theme, label string, fields []logic.HeaderField, trailing func(row int)) {
	rows := make([]widgets.KeyValue, len(fields))
	for index, field := range fields {
		rows[index] = widgets.KeyValue{Key: field.Name, Value: field.Value}
	}
	widgets.PaneContent(func() {
		widgets.FieldGrid(theme, func() []widgets.KeyValue { return rows }, widgets.FieldGridOptions{Label: label, ValueTrailing: trailing})
	})
}

func (p *Panel) headersPane(theme nui.Theme, options headersPaneOptions) {
	order := ui.NewSignal(*options.sort)
	display := ui.NewMemoFunc(func() []logic.HeaderField { return logic.SortHeaderFields(options.fields, order.Get()) }, nil)
	ui.Column().Key(options.title).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, options.title, func() {
			iconButton(theme, "copy-json", lucide.Code(), options.jsonLabel, false, func() { p.copyText(logic.FormatHeaderFieldsAsJSON(display.Get()), options.jsonCopied) })
			iconButton(theme, "sort", lucide.ArrowUpDown(), options.sortLabel, false, func() {
				*options.sort = nextHeaderSort(*options.sort)
				order.Set(*options.sort)
				p.deps.Notifier.Success(options.sorted(headerSortLabel(*options.sort)))
			})
			iconButton(theme, "copy-text", lucide.Copy(), options.textLabel, false, func() { p.copyText(logic.FormatHeaderFieldsAsText(display.Get()), options.textCopied) })
		})
		if len(options.fields) == 0 {
			widgets.PaneContent(func() { emptyState(theme, lucide.Rows3(), locales.DetailNoHeaders()) })
		} else {
			ui.Dynamic(func() { fieldsTable(theme, options.title, display.Get(), nil) })
		}
		widgets.PaneWarning(theme, func() string { return options.warning })
	})
}

func (p *Panel) queryPane(theme nui.Theme, query logic.ParsedURLQuery) {
	fields := make([]logic.HeaderField, len(query.Fields))
	for index, field := range query.Fields {
		fields[index] = logic.HeaderField{Name: field.Name, Value: field.Value}
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, locales.DetailQueryList(), func() {
			iconButton(theme, "copy-query", lucide.Copy(), locales.DetailCopyQuery(), false, func() { p.copyText(query.RawQuery, locales.DetailQueryCopied()) })
		})
		if len(fields) == 0 {
			emptyState(theme, lucide.ListFilter(), locales.DetailNoQueryParameters())
			return
		}
		fieldsTable(theme, locales.DetailQueryList(), fields, nil)
	})
}

func (p *Panel) requestCookiesPane(theme nui.Theme, headers []logic.HeaderField) {
	cookies := logic.HeadersRecordToFields(logic.RequestCookiesRecord(headers))
	raw := logic.FormatHeaderFieldsAsText(logic.CookieHeaderFields(headers, "cookie"))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, locales.DetailCookieList(), func() {
			iconButton(theme, "copy-cookies", lucide.Copy(), locales.DetailCopyCookieHeader(), false, func() { p.copyText(raw, locales.DetailCookieHeaderCopied()) })
		})
		if len(cookies) == 0 {
			emptyState(theme, lucide.Cookie(), locales.DetailNoCookies())
			return
		}
		fieldsTable(theme, locales.DetailCookieList(), cookies, nil)
	})
}

func (p *Panel) responseCookiesPane(theme nui.Theme, headers []logic.HeaderField) {
	cookies := logic.ParseResponseCookies(headers)
	raw := logic.FormatHeaderFieldsAsText(logic.CookieHeaderFields(headers, "set-cookie"))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, locales.DetailCookieList(), func() {
			iconButton(theme, "copy-cookies", lucide.Copy(), locales.DetailCopySetCookieHeader(), false, func() { p.copyText(raw, locales.DetailSetCookieHeaderCopied()) })
		})
		if len(cookies) == 0 {
			widgets.PaneContent(func() { emptyState(theme, lucide.Cookie(), locales.DetailNoCookies()) })
		} else {
			fields := make([]logic.HeaderField, len(cookies))
			for index, cookie := range cookies {
				fields[index] = logic.HeaderField{Name: cookie.Name, Value: cookie.Value}
			}
			fieldsTable(theme, locales.DetailCookieList(), fields, func(index int) {
				p.cookieAttributes(theme, index, cookies[index])
			})
		}
	})
}

func cookieName(name string) string {
	if name == "" {
		return locales.DetailCookieUnnamed()
	}
	return name
}

// cookieAttributes is a cookie's attributes button and popover, as 1.0.5's
// ResponseCookieTable: the name and count, a grid of attributes, and the raw
// Set-Cookie line with a copy button.
func (p *Panel) cookieAttributes(theme nui.Theme, index int, cookie logic.ResponseCookie) {
	name := cookieName(cookie.Name)
	count := strconv.Itoa(len(cookie.Attributes))
	open := ui.NewSignal(false)
	label := func() string { return locales.DetailCookieViewAttributes(count, name) }
	anchor := nui.Button(theme, count, func() nui.ButtonOptions {
		chevron := lucide.ChevronDown()
		if open.Get() {
			chevron = lucide.ChevronUp()
		}
		return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Trailing: chevron, AccessibleLabel: label()}
	})
	anchor.Style(s.FontFeatures("tnum")).OnClick(func() { open.Set(!open.Peek()) })
	nui.Tooltip(theme, anchor, locales.DetailCookieAttributes, nui.TooltipOptions{})
	nui.Popover(theme, anchor, open, func() nui.PopoverOptions {
		return nui.PopoverOptions{Label: label(), Placement: nui.BottomEnd, Width: nui.Set[float32](384), MaxHeight: nui.Set[float32](420), Disabled: p.retaining.Get()}
	}, func() {
		palette := theme
		// Shrinks with the panel, which is no taller than the room the window
		// has, so that the body scrolls within it.
		ui.Column().Style(s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Row().Key("head").Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Padding(10, 12), s.BorderColor(func() s.Color { return palette.Get().Border }), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(name).Style(apptheme.FontSize(14), s.FontWeight(500), s.TextColor(func() s.Color { return palette.Get().Text }), s.Grow(1), s.Basis(0), s.MinWidth(0)).Selectable()
				ui.Text(locales.DetailCookieAttributeCount(count)).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return palette.Get().Muted }), s.NoShrink(true))
			})
			ui.ScrollView().Key("body").Style(s.Width(s.Fill), s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(12)).Children(func() {
					cookieAttributeGrid(palette, cookie.Attributes)
					ui.Column().Key("raw").Style(s.Width(s.Fill), s.Margin(0, 0, 0, 0), s.Padding(8, 0, 0, 0), s.BorderColor(func() s.Color { return palette.Get().Border }), s.Gap(4), s.BorderWidth(1, 0, 0, 0)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							ui.Text(locales.DetailCookieRawHeader).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return palette.Get().Muted }))
							iconButton(palette, "copy-header", lucide.Copy(), locales.DetailCopySetCookieHeader(), false, func() {
								p.copyText(logic.FormatHeaderFieldsAsText([]logic.HeaderField{cookie.Header}), locales.DetailSetCookieHeaderCopied())
							})
						})
						ui.Text(logic.FormatHeaderFieldsAsText([]logic.HeaderField{cookie.Header})).Style(s.Width(s.Fill), apptheme.FontSize(12), s.Font(func() string { return palette.Get().MonoFont }), s.TextColor(func() s.Color { return palette.Get().Text })).Selectable()
					})
				})
			})
		})
	})
}

// How a cookie attribute's value is shown.
type attributeShown int

const (
	attributeValue attributeShown = iota
	attributeEmpty                // "Name=" with nothing after it
	attributeFlag                 // "Name" without "="
)

func cookieAttributeShown(attribute logic.CookieAttribute) attributeShown {
	switch {
	case !attribute.HasEquals:
		return attributeFlag
	case attribute.Value == "":
		return attributeEmpty
	default:
		return attributeValue
	}
}

// cookieAttributeGrid lists attributes by name and value. An attribute with
// "=" but no value shows "Empty value"; a flag without "=" shows a check.
func cookieAttributeGrid(theme nui.Theme, attributes []logic.CookieAttribute) {
	if len(attributes) == 0 {
		ui.Text(locales.DetailCookieNoAttributes).Key("no-attributes").Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Margin(0, 0, 0, 0))
		ui.Box().Style(s.Height(12))
		return
	}
	ui.Column().Key("attributes").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for position, attribute := range attributes {
			ui.Row().Key(position).Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Start)).Children(func() {
				ui.Text(cookieName(attribute.Name)).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted })).Selectable()
				ui.Row().Key("value").Style(s.Grow(2), s.Basis(0), s.MinWidth(0)).Children(func() {
					switch cookieAttributeShown(attribute) {
					case attributeFlag:
						ui.Icon(lucide.Check()).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color { return theme.Get().Text }))
					case attributeEmpty:
						ui.Text(locales.DetailCookieEmptyValue).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
					default:
						ui.Text(attribute.Value).Style(s.Width(s.Fill), apptheme.FontSize(12), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Text })).Selectable()
					}
				})
			})
		}
	})
	ui.Box().Style(s.Height(12))
}

// CookieList shows the cookies of Set-Cookie headers.
type CookieList struct{ panel Panel }

// NewCookieList returns an empty list.
func NewCookieList(deps Dependencies) *CookieList {
	return &CookieList{panel: Panel{deps: deps, retaining: ui.NewSignal(false)}}
}

// Build shows the cookies in headers.
func (l *CookieList) Build(theme nui.Theme, headers []logic.HeaderField) {
	ui.Dynamic(func() { l.panel.responseCookiesPane(theme, headers) })
}
