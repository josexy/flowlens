package inspect

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// sseRowHeight matches the shared compact table at the default font size.
const sseRowHeight = 28

// sseColumnIDs are the message list's columns in the order columns gives
// them.
var sseColumnIDs = []string{"id", "event", "preview"}

// columns use the same native resize grips as the console. The preview
// takes the remaining width and the table scrolls if the columns overflow.
func (s *SSEView) columns(theme nui.Theme) []nui.TableColumn[*logic.SSEEvent] {
	columns := []nui.TableColumn[*logic.SSEEvent]{
		{ID: sseColumnIDs[0], Title: locales.DetailSseId(), Width: 68, MinWidth: 48, MaxWidth: 360},
		{ID: sseColumnIDs[1], Title: locales.DetailSseEventType(), Width: 116, MinWidth: 96, MaxWidth: 420},
		{ID: sseColumnIDs[2], Title: locales.DetailSsePreview(), MinWidth: 296},
	}
	columns[0].Value = func(event *logic.SSEEvent) string { return locales.DetailSseOpenMessage(strconv.Itoa(event.Sequence)) }
	for index := range columns {
		columns[index].Cell = func(event *logic.SSEEvent) { s.cellBuilds++; s.cell(theme, event, index) }
	}
	return columns
}

// SSEView lists the events of a stream.
type SSEView struct {
	deps Dependencies

	identity uint64
	body     string
	binary   bool
	parsed   int
	parser   *logic.SSEParser
	events   []*logic.SSEEvent
	parsing  bool
	sequence uint64

	columnsLayout *ui.Signal[ui.TableLayout]
	changed       *ui.Signal[uint64]
	// rows is valid only while this list is mounted.
	rows       *ui.ListElement[*logic.SSEEvent, string]
	cellBuilds int
	open       *ui.Signal[bool]
	choice     *ui.Signal[string]
	selected   *logic.SSEMessageDetail
	detailTab  string
	formatted  string
	detailView *widgets.CodeView
	wrap       widgets.DetailWrap
	exporting  *ui.Signal[bool]
}

// NewSSEView returns an empty view.
func NewSSEView(deps Dependencies) *SSEView {
	return &SSEView{deps: deps, parser: &logic.SSEParser{}, detailTab: "data", detailView: widgets.NewCodeView("plaintext", true),
		columnsLayout: ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal), changed: ui.NewSignal(uint64(0)),
		open: ui.NewSignal(false), choice: ui.NewSignal("data"), exporting: ui.NewSignal(false)}
}

func (s *SSEView) publish() { s.changed.Set(s.changed.Peek() + 1) }

func (s *SSEView) reset() {
	s.parser, s.events, s.parsed, s.parsing = &logic.SSEParser{}, nil, 0, false
	s.sequence++
	s.closeDetail()
}

// closeDetail drops all derived text, including when a stream was reset.
func (s *SSEView) closeDetail() {
	if s.open.Peek() {
		s.open.Set(false)
	}
	s.selected = nil
	s.formatted = ""
	if s.detailView.Text() != "" {
		s.detailView = widgets.NewCodeView("plaintext", true)
	}
}

// update parses what arrived since the last call.
func (s *SSEView) update(content BodyContent) {
	identityChanged := content.Identity != s.identity || content.Binary != s.binary
	grew := !identityChanged && len(content.Body) >= s.parsed && strings.HasPrefix(content.Body, s.body)
	if !grew {
		s.reset()
	}
	s.identity, s.body, s.binary = content.Identity, content.Body, content.Binary
	if content.Binary || s.parsing || len(content.Body) == s.parsed {
		return
	}
	chunk := content.Body[s.parsed:]
	end := len(content.Body)
	if len(chunk) < asyncParseThreshold {
		s.events = append(s.events, s.parser.Append(chunk)...)
		s.parsed = end
		return
	}
	s.parsing = true
	parser, sequence := s.parser, s.sequence
	runtime.Run(s.deps.Runtime.Jobs, fmt.Sprintf("inspect:sse:%p", s), func(context.Context) ([]*logic.SSEEvent, error) {
		return parser.Append(chunk), nil
	}, func(events []*logic.SSEEvent, _ error) {
		if sequence != s.sequence {
			return
		}
		s.parsing, s.parsed = false, end
		s.events = append(s.events, events...)
		// A chunk may have arrived while the worker owned this parser.
		if len(s.body) > end {
			s.update(BodyContent{Identity: s.identity, Body: s.body, Binary: s.binary})
		}
		s.publish()
	})
}

// Build shows the stream. Reads of parser state are confined to idle periods.
func (s *SSEView) Build(theme nui.Theme, read func() BodyContent) {
	ui.Watch(read, func(content, _ BodyContent) { s.update(content); s.publish() })
	s.detail(theme)
	ui.Show(func() bool { s.changed.Get(); return s.binary }, func() {
		ui.Dynamic(func() { emptyState(theme, lucide.Binary(), locales.DetailSseUnavailable()) })
	}, func() {
		ui.Column().Style(st.Width(st.Fill), st.Height(st.Fill), st.MinHeight(0)).Children(func() {
			ui.Column().Style(st.Width(st.Fill), st.Grow(1), st.Basis(0), st.MinHeight(0)).Children(func() {
				ui.Show(func() bool { s.changed.Get(); return len(s.events) == 0 && !s.parsing }, func() {
					ui.Dynamic(func() { emptyState(theme, lucide.Radio(), locales.DetailSseEmpty()) })
				}, func() {
					ui.Dynamic(func() {
						ui.Box().Style(st.Width(st.Fill), st.Height(st.Fill), st.BorderWidth(1), st.BorderColor(func() st.Color { return theme.Get().Border })).Children(func() {
							cols := s.columns(theme)
							table := widgets.ActionTable(theme, func() []*logic.SSEEvent { s.changed.Get(); return s.events },
								func(event *logic.SSEEvent) string { return strconv.Itoa(event.Sequence) }, cols,
								func() nui.TableOptions {
									return nui.TableOptions{Label: locales.DetailSseTab(), Columns: s.columnsLayout, BuildEmpty: func() {}}
								},
								func(id string) {
									n, err := strconv.Atoi(id)
									if err == nil && n > 0 && n <= len(s.events) && s.events[n-1].Sequence == n {
										s.openDetail(s.events[n-1])
									}
								})

							s.rows = table.Rows.FollowEnd()
							ui.OnCleanup(func() {
								if s.rows == table.Rows {
									s.rows = nil
								}
							})
						})
					})
				})
			})
			ui.Row().Style(st.Width(st.Fill), st.NoShrink(true), st.Align(st.Center), st.Gap(8), st.Padding(2, 0, 0, 0)).Children(func() {
				ui.Text(func() string {
					s.changed.Get()
					label := locales.DetailSseMessageCount(strconv.Itoa(len(s.events)))
					if s.parsing {
						label += " · " + locales.DetailSseParsing()
					}
					return label
				}).Style(st.Grow(1), st.Basis(0), st.MinWidth(0), st.SingleLine(true), apptheme.FontSize(12), st.TextColor(func() st.Color { return theme.Get().Muted }))
				empty := ui.NewMemo(func() bool { s.changed.Get(); return len(s.events) == 0 })
				ui.Dynamic(func() {
					iconButton(theme, "latest", lucide.ArrowDownToLine(), locales.DetailSseJumpToLatest(), empty.Get(), func() {
						if s.rows != nil && s.rows.Valid() {
							s.rows.ScrollToEnd()
						}
					})
				})
			})
			ui.Show(func() bool { s.changed.Get(); return !s.parsing && s.parser.HasPendingEvent() }, func() {
				ui.Text(locales.DetailSseIncomplete).Style(st.Width(st.Fill), st.NoShrink(true), st.Padding(6, 0, 0, 0), apptheme.FontSize(12), st.TextColor(func() st.Color { return theme.Get().Muted }))
			})
		})
	})
}

// cell builds a message row's column on one line, as 1.0.5 did: the ID in
// muted figures, the event type, and the data preview.
func (s *SSEView) cell(theme nui.Theme, event *logic.SSEEvent, col int) {
	ui.Row().Style(st.Width(st.Fill), st.MinWidth(0), st.Align(st.Center)).Children(func() {
		switch sseColumnIDs[col] {
		case "id":
			ui.Text(orDash(event.LastEventID)).Style(st.SingleLine(true), st.MinWidth(0), apptheme.FontSize(14), st.FontFeatures("tnum"), st.TextColor(func() st.Color { return theme.Get().Muted }))
		case "event":
			ui.Text(event.EventType).Style(st.SingleLine(true), st.MinWidth(0), apptheme.FontSize(14), st.TextColor(func() st.Color { return theme.Get().Text }))
		default:
			preview := func() string {
				if event.Preview == "" {
					return locales.DetailSseEmptyData()
				}
				return event.Preview
			}
			ui.Text(preview).Style(st.SingleLine(true), st.MinWidth(0), apptheme.FontSize(14), st.TextColor(func() st.Color { return theme.Get().Text }))
		}
	})
}

func (s *SSEView) openDetail(event *logic.SSEEvent) {
	detail := logic.SSEEventDetail(s.body, *event)
	s.selected, s.detailTab, s.formatted = &detail, "data", formatSSEData(detail.Data)
	s.choice.Set("data")
	s.open.Set(true)
}

// formatSSEData returns indented JSON for small valid JSON data, else "".
func formatSSEData(data string) string {
	if data == "" || len(data) >= logic.LargeTextThreshold {
		return ""
	}
	formatted := logic.FormatBody(data, logic.BodyJSON)
	if !json.Valid([]byte(data)) || formatted == "" {
		return ""
	}
	return formatted
}

func (s *SSEView) detailContent() string {
	if s.selected == nil {
		return ""
	}
	switch s.detailTab {
	case "raw":
		return s.selected.Raw
	case "formatted":
		return s.formatted
	default:
		return s.selected.Data
	}
}

// detail shows the open message as 1.0.5 did: its sequence and event type
// as badges and its ID, then the Data, Formatted and Raw Event views.
func (s *SSEView) detail(theme nui.Theme) {
	ui.Watch(s.open.Get, func(on, was bool) {
		if !on && was {
			s.closeDetail()
		}
	})
	widgets.DetailDialog(theme, s.open, func() widgets.DetailDialogOptions {
		s.open.Get()
		selected := s.selected
		return widgets.DetailDialogOptions{
			Title: locales.DetailSseMessageDetail(),
			Lead: func(palette nui.Theme) {
				if selected == nil {
					return
				}
				nui.Badge(palette, "#"+strconv.Itoa(selected.Sequence), nui.BadgeOptions{Color: nui.Neutral}).Style(st.NoShrink(true))
				nui.Badge(palette, selected.EventType, nui.BadgeOptions{Color: nui.Info}).Style(st.MinWidth(0))
				ui.Text(func() string { return locales.DetailSseId() + ": " + orDash(selected.LastEventID) }).Style(apptheme.FontSize(14), st.MinWidth(0), st.TextColor(func() st.Color { return palette.Get().Muted }))
			},
			Header: func(palette nui.Theme) {
				widgets.PillTabs(palette, s.choice, func() []nui.TabItem {
					items := []nui.TabItem{{ID: "data", Label: locales.DetailSseData()}}
					if s.formatted != "" {
						items = append(items, nui.TabItem{ID: "formatted", Label: locales.DetailFormatted()})
					}
					return append(items, nui.TabItem{ID: "raw", Label: locales.DetailSseRawEvent()})
				}, locales.DetailSseMessageDetail).Style(st.NoShrink(true))
			},
			Actions: []widgets.DetailAction{
				s.wrap.Action(locales.DetailWrapBody()),
				{Key: "copy", Icon: lucide.Copy(), Label: locales.DetailSseCopyMessage(), Run: func() {
					ui.Current().WriteClipboard(s.detailContent())
					s.deps.Notifier.Success(locales.DetailBodyCopied())
				}},
				{Key: "save", Icon: lucide.Download(), Label: locales.DetailSseSaveMessage(), Disabled: s.exporting.Get(), Run: s.saveMessage},
			},
			Wrap: &s.wrap,
			Content: func(nui.Theme) {
				view := s.detailView
				ui.Watch(s.choice.Get, func(tab, _ string) {
					s.detailTab = tab
					language := "plaintext"
					if tab == "formatted" {
						language = "json"
					}
					view.SetLanguage(language)
					if text := s.detailContent(); view.Text() != text {
						view.SetText(text)
					}
				})
				ui.Watch(s.wrap.On, func(on, _ bool) { view.SetWordWrap(on) })
				view.BuildUnframed(s.deps.Settings.CodeFont)
			},
		}
	})
}

func (s *SSEView) saveMessage() {
	if s.selected == nil {
		return
	}
	name, contentType := "sse-message.txt", "text/plain"
	switch s.detailTab {
	case "raw":
		name = "sse-event.txt"
	case "formatted":
		name, contentType = "sse-message.json", "application/json"
	}
	saveToFile(s.deps, s.exporting, name, proxyservice.SaveBodyToFileRequest{Body: s.detailContent(), ContentType: contentType})
}
