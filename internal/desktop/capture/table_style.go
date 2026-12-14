package capture

import (
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	desktoptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// cellPaddingX is the table's horizontal cell padding, Space(2.5).
const cellPaddingX float32 = 10

func trafficStripeColor(theme nui.Tokens) s.Color {
	return theme.Accented.Alpha(0.4)
}

// headerBackground is the header band's color, and its color under the
// pointer.
func headerBackground(theme nui.Tokens, hovered bool) s.Color {
	if hovered {
		return theme.Accented
	}
	return theme.Elevated
}

// headerCell draws the traffic header's band, title, and sort arrow. The
// overlay lets input through to MyGo's sorting, moving, and resizing controls.
func (t *Table) headerCell(theme nui.Theme, visible []columnDefinition, bindHeader func(ui.Element)) func(ui.Element, int) {
	return func(cell ui.Element, col int) {
		bindHeader(cell)
		background := s.Background(func() s.Color { return headerBackground(theme.Get(), false) })
		if col >= len(visible) {
			cell.Style(background).Role(ui.RoleNone)
			return
		}
		column := visible[col]
		hover := ui.NewSignal(false)
		cell.Label(column.title).OnHover(hover.Set)
		cell.Style(s.Background(func() s.Color { return headerBackground(theme.Get(), hover.Get()) }))
		ui.Row().Key("header-face").PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(1),
			s.Align(s.Center), s.Padding(0, cellPaddingX), s.Background(func() s.Color { return headerBackground(theme.Get(), hover.Get()) })).Children(func() {
			ui.Text(column.title).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), desktoptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Text }))
			ui.Dynamic(func() {
				order := t.sort.Get()
				if order.Column != string(column.key) {
					return
				}
				icon := lucide.ArrowUp()
				if order.Descending {
					icon = lucide.ArrowDown()
				}
				ui.Icon(icon).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.MarginStart(4), s.TextColor(func() s.Color { return theme.Get().Primary })).Label("sort-arrow")
			})
		})
	}
}

// displayOrder returns the visible columns' keys in the order the table shows
// them.
func (t *Table) displayOrder(visible []columnDefinition) []string {
	shown := make(map[string]bool, len(visible))
	for _, column := range visible {
		shown[string(column.key)] = true
	}
	order := make([]string, 0, len(visible))
	for _, key := range t.layout.Peek().Order {
		if shown[key] && !slices.Contains(order, key) {
			order = append(order, key)
		}
	}
	for _, column := range visible {
		if !slices.Contains(order, string(column.key)) {
			order = append(order, string(column.key))
		}
	}
	return order
}

// rowOutlineStyle is copied into a drawing method value. It owns only visual
// scalars, never a table, record, context, or frame element.
type rowOutlineStyle struct {
	line, marker        s.Color
	first, last         bool
	skipTop, skipBottom bool
}

// paint draws in the cell's DIPs, which the painter's scale already zooms.
// The outline is a 1 DIP border rounded to whole device pixels, as MyGo
// rounds BorderWidth; the marker is a 3 DIP bar.
func (s rowOutlineStyle) paint(p *ui.Painter, r ui.Rect) {
	p.Clip(r, 0, func() {
		scale := p.Scale()
		w := float32(max(math.Round(float64(scale)), 1)) / scale
		top, bottom := r.Y, r.Y+r.H
		if !s.skipTop {
			p.Fill(ui.Rect{X: r.X, Y: top, W: r.W, H: w}, s.line, 0)
			top += w
		}
		if !s.skipBottom {
			bottom -= w
			p.Fill(ui.Rect{X: r.X, Y: bottom, W: r.W, H: w}, s.line, 0)
		}
		if s.last {
			p.Fill(ui.Rect{X: r.X + r.W - w, Y: top, W: w, H: max(0, bottom-top)}, s.line, 0)
		}
		if s.first {
			// Snap the width independently of the splitter's fractional position.
			bar := float32(max(math.Round(float64(3*scale)), 1)) / scale
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: min(bar, r.W), H: r.H}, s.marker, 0)
		}
	})
}

// Badge tones of 1.0.5's badgeToneClass, by status class.
type badgeTone struct {
	text       s.Color
	background s.Color // over the panel; Transparent for the control color
}

var (
	toneSuccess = badgeTone{s.Hex("#16a34a"), s.RGBA(34, 197, 94, 0.14)}
	toneInfo    = badgeTone{s.Hex("#0284c7"), s.RGBA(14, 165, 233, 0.14)}
	toneWarning = badgeTone{s.Hex("#b45309"), s.RGBA(245, 158, 11, 0.16)}
	toneError   = badgeTone{s.Hex("#dc2626"), s.RGBA(239, 68, 68, 0.14)}
)

func statusTone(status int) (badgeTone, bool) {
	switch {
	case status >= 500:
		return toneError, true
	case status >= 400:
		return toneWarning, true
	case status >= 300:
		return toneInfo, true
	case status >= 200:
		return toneSuccess, true
	default:
		return badgeTone{}, false
	}
}

// methodTone is a method's color on a 13% tint of it over the panel, as
// 1.0.5's color-mix(in srgb, color 13%, var(--app-panel-bg)).
func methodTone(method string) badgeTone {
	color := desktoptheme.MethodColor(method)
	return badgeTone{text: color, background: color.Alpha(0.13)}
}

type badgeValue struct {
	text string
	tone badgeTone
}

// badge draws a pill whose colors are opaque against the panel, so a chosen,
// inspected, highlighted, or striped row does not change them.
func badge(theme nui.Theme, read func() badgeValue) ui.Element {
	background := func() s.Color {
		tk := theme.Get()
		tone := read().tone
		if tone.background != s.Transparent {
			return tone.background.Over(tk.Background)
		}
		return tk.Elevated
	}
	color := func() s.Color {
		tone := read().tone
		if tone.text != s.Transparent {
			return tone.text
		}
		return theme.Get().Muted
	}
	pill := ui.Box().Style(s.NoShrink(true), s.Padding(0, 8), s.MinWidth(36), s.MinHeight(20), s.Radius(10), s.Align(s.Center), s.Justify(s.Center),
		s.Background(background), s.BorderWidth(1), s.BorderColor(func() s.Color { return color().Alpha(0.1).Over(background()) }))
	pill.Children(func() {
		ui.Text(func() string { return read().text }).Style(s.SingleLine(true), desktoptheme.FontSize(12), s.FontWeight(700), s.TextColor(color))
	})
	return pill
}

type rowPaint struct {
	background s.Color
	outline    rowOutlineStyle
}

func (t *Table) buildCell(theme nui.Theme, key logic.TrafficColumnKey, id uint64, record *visibleRecord, order *ui.Memo[[]string], fill bool) {
	row := record.value
	paint := ui.NewMemo(func() rowPaint {
		tk := theme.Get()
		t.source.ObserveMarks()
		chosen, highlight := t.selection.Has(id), t.source.Highlight(id)
		bg := tk.Background
		switch {
		case chosen:
			bg = selectionBackground(tk)
		case highlight != "":
			alpha := float32(0.15)
			if tk.Dark {
				alpha = 0.35
			}
			bg = s.Hex(highlight).Alpha(alpha).Over(bg)
		case record.index.Get()%2 == 0:
			bg = trafficStripeColor(tk).Over(bg)
		}
		result := rowPaint{background: bg}
		var bar s.Color
		var alpha float32
		inspected := t.inspected.Get()
		switch {
		case inspected == id:
			bar, alpha = tk.Primary, 0.22
			if tk.Dark {
				alpha = 0.35
			}
		case !chosen && highlight != "":
			bar, alpha = s.Hex(highlight), 0.25
			if tk.Dark {
				alpha = 0.45
			}
			// Adjacent highlights share one edge. The inspected row always
			// owns its outline, otherwise the lower row paints the divider.
			items, i := t.items.Get(), record.index.Get()
			if i >= 0 && i < len(items) && items[i] == id {
				result.outline.skipTop = i > 0 && items[i-1] == inspected
				if i+1 < len(items) {
					next := items[i+1]
					result.outline.skipBottom = next == inspected || t.source.Highlight(next) != "" && !t.selection.Has(next)
				}
			}
		default:
			return result
		}
		keys := order.Get()
		result.outline.first = len(keys) == 0 || keys[0] == string(key)
		result.outline.last = key == "" || !fill && len(keys) > 0 && keys[len(keys)-1] == string(key)
		result.outline.line, result.outline.marker = bar.Alpha(alpha), bar
		return result
	})
	// The Nuxt Item slot provides the cell inset. Extend the colored
	// surface to the native cell edges, keeping the same content inset.
	inset := func() float32 { n := theme.Get().Native(); return max(n.Spacing, n.FontSize*4/14) * 2.5 }
	cell := ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.AlignSelf(s.Stretch), s.Align(s.Center), s.Overflow(s.Clip),
		s.Dynamic(func() s.Attr { x := inset(); return s.Of(s.Margin(0, -x), s.Padding(0, x)) }),
		s.Background(func() s.Color { return paint.Get().background }))

	// Moving focus within a selected range changes only the outline. DrawOver
	// does not track signals, and the unchanged background won't repaint it.
	ui.Watch(func() rowOutlineStyle { return paint.Get().outline }, func(_, _ rowOutlineStyle) { cell.Repaint() })
	cell.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if o := paint.Peek().outline; o.marker != s.Transparent {
			o.paint(p, r)
		}
	})
	cell.Children(func() {
		switch key {
		case "":
			return
		case logic.ColumnProcess:
			ui.DynamicOn(func() *proxyservice.ProcessInfo {
				entry := row.Get()
				if entry != nil && entry.Metadata != nil {
					return entry.Metadata.Process
				}
				return nil
			}, func(process *proxyservice.ProcessInfo) { t.processCell(theme, process) })
		case logic.ColumnStatusCode, logic.ColumnMethod:
			read := func() badgeValue {
				entry := row.Get()
				if entry == nil {
					return badgeValue{}
				}
				if key == logic.ColumnMethod {
					if entry.Method == "" {
						return badgeValue{}
					}
					return badgeValue{logic.TrafficCellPreview(logic.TrafficMethodLabel(entry)), methodTone(entry.Method)}
				}
				switch {
				case entry.BreakpointState != "":
					return badgeValue{locales.BreakpointsPaused(), toneWarning}
				case proxyservice.IsGRPC(entry):
					code, open := proxyservice.GRPCResult(entry)
					tone, _ := statusTone(entry.StatusCode)
					switch {
					case entry.Error != nil || !open && code.Present && !code.Invalid && code.Value != 0:
						tone = toneError
					case open || !code.Present || code.Invalid:
						tone = toneWarning
					}
					return badgeValue{logic.TrafficStatusLabel(entry), tone}
				case entry.Error != nil:
					return badgeValue{"ERR", toneError}
				case entry.StatusCode != 0:
					tone, _ := statusTone(entry.StatusCode)
					return badgeValue{logic.TrafficStatusLabel(entry), tone}
				}
				return badgeValue{}
			}
			current := ui.NewMemo(read)
			ui.Show(func() bool { return current.Get().text != "" }, func() { badge(theme, current.Get) }, func() { cellText(theme, func() string { return logic.UnknownValue }, true) })
		default:
			text := cellText(theme, func() string {
				if entry := row.Get(); entry != nil {
					return t.columnText(entry, key)
				}
				return ""
			}, false)
			if key == logic.ColumnDuration || key == logic.ColumnSize {
				text.Style(s.FontFeatures("tnum"))
			}
		}
	})
}

func cellText(theme nui.Theme, value func() string, muted bool) ui.Element {
	return ui.Text(func() string { return logic.TrafficCellPreview(value()) }).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), desktoptheme.FontSize(14), s.TextColor(func() s.Color {
		if muted {
			return theme.Get().Muted
		}
		return theme.Get().Text
	}))
}

func (t *Table) processCell(theme nui.Theme, process *proxyservice.ProcessInfo) {
	if process != nil {
		switch process.Status {
		case proxyservice.ProcessStatusPending:
			widgets.Spinner(theme).Style(s.Width(14), s.Height(14), s.Margin(0, 6, 0, 0), s.TextColor(func() s.Color { return theme.Get().Muted }))
			cellText(theme, locales.TrafficProcessIdentifying, true)
			return
		case proxyservice.ProcessStatusResolved:
			if t.deps.Icons != nil {
				widgets.ProcessIcon(t.deps.Icons, func() string { return process.IconKey }, 16, theme).Style(s.NoShrink(true), s.Margin(0, 6, 0, 0))
			}
			cellText(theme, func() string { return processName(process) }, false)
			return
		case proxyservice.ProcessStatusRemote:
			cellText(theme, locales.TrafficProcessRemote, true)
			return
		}
	}
	cellText(theme, func() string { return logic.UnknownValue }, true)
}
