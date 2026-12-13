package inspect

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	desktoptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Direction filters of a message stream.
const (
	DirectionAll     = "all"
	DirectionSend    = "send"
	DirectionReceive = "receive"
)

// MessageStream lists WebSocket messages.
type MessageStream struct {
	// OnClear, when set, offers clearing the messages.
	OnClear func()
	deps    Dependencies

	filter   string
	source   []logic.WebSocketDisplayMessage
	filtered []logic.WebSocketDisplayMessage

	changed   *ui.Signal[uint64]
	open      *ui.Signal[bool]
	active    *logic.WebSocketDisplayMessage
	view      *widgets.CodeView
	wrap      widgets.DetailWrap
	exporting *ui.Signal[bool]
	hex       *HexView
}

// NewMessageStream returns an empty stream.
func NewMessageStream(deps Dependencies) *MessageStream {
	stream := &MessageStream{deps: deps, filter: DirectionAll, changed: ui.NewSignal(uint64(0)), open: ui.NewSignal(false), exporting: ui.NewSignal(false), view: widgets.NewCodeView("plaintext", true), hex: NewHexView(deps)}
	stream.hex.SelectionFilename = "websocket-selection.bin"
	stream.hex.Exporting = stream.exporting
	return stream
}

// SetMessages replaces the messages shown.
func (m *MessageStream) SetMessages(messages []logic.WebSocketDisplayMessage) {
	m.source = messages
	m.applyFilter()
	if m.active != nil && !slices.ContainsFunc(messages, func(message logic.WebSocketDisplayMessage) bool {
		return message == *m.active || message.Payload != nil && message.ID == m.active.ID
	}) {
		m.closeDetail()
	}
}

func (m *MessageStream) closeDetail() {
	if m.deps.Runtime.Jobs != nil {
		m.deps.Runtime.Jobs.Cancel(m.payloadJob())
	}
	if m.open.Peek() {
		m.open.Set(false)
	}
	if m.active != nil && m.active.MsgType != "binary" {
		m.view = widgets.NewCodeView("plaintext", true)
	}
	m.active = nil
	if m.hex.source != nil {
		m.hex = NewHexView(m.deps)
		m.hex.SelectionFilename = "websocket-selection.bin"
		m.hex.Exporting = m.exporting
	}
}

func (m *MessageStream) applyFilter() {
	defer m.changed.Set(m.changed.Peek() + 1)
	if m.filter == DirectionAll {
		m.filtered = m.source
		return
	}
	m.filtered = nil
	for _, message := range m.source {
		if message.Direction == m.filter {
			m.filtered = append(m.filtered, message)
		}
	}
}

func (m *MessageStream) cycleFilter() {
	switch m.filter {
	case DirectionAll:
		m.filter = DirectionSend
	case DirectionSend:
		m.filter = DirectionReceive
	default:
		m.filter = DirectionAll
	}
	m.applyFilter()
}

func (m *MessageStream) filterButton(theme nui.Theme) {
	icon, label := lucide.ArrowUpDown(), locales.WorkspaceWebsocketClientFilterAll()
	switch m.filter {
	case DirectionSend:
		icon, label = lucide.ArrowUp(), locales.WorkspaceWebsocketClientFilterSend()
	case DirectionReceive:
		icon, label = lucide.ArrowDown(), locales.WorkspaceWebsocketClientFilterReceive()
	}
	iconButton(theme, "filter", icon, label, false, m.cycleFilter)
}

// Build shows the stream. truncated tells that older messages were dropped.
func (m *MessageStream) Build(theme nui.Theme, truncated func() bool) {
	ui.OnCleanup(m.closeDetail)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneToolbar(nil, func() {
			filter := ui.NewMemo(func() string { m.changed.Get(); return m.filter })
			ui.Dynamic(func() { filter.Get(); m.filterButton(theme) })
			if m.OnClear != nil {
				empty := ui.NewMemo(func() bool { m.changed.Get(); return len(m.source) == 0 })
				ui.Dynamic(func() {
					iconButton(theme, "clear", lucide.Trash(), locales.WorkspaceWebsocketClientClearMessages(), empty.Get(), m.OnClear)
				})
			}
		})
		widgets.PaneContent(func() {
			rows := func() []logic.WebSocketDisplayMessage { m.changed.Get(); return m.filtered }
			ui.Show(func() bool { return len(rows()) == 0 }, func() {
				ui.Dynamic(func() { emptyState(theme, lucide.MessagesSquare(), locales.WorkspaceWebsocketClientNoMessages()) })
			}, func() {
				var height ui.Reader[ui.Size]
				list := ui.List(rows, func(msg logic.WebSocketDisplayMessage) string { return msg.ID }, func(msg logic.WebSocketDisplayMessage, row ui.ListRow) {
					ui.Dynamic(func() { m.row(theme, msg, row, height) })
				}).RowHeight(44).FollowEnd().Select(ui.NewSignal("")).OnActivate(m.open_)
				height = list.Size()
				list.Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }))
			})
		})
		if truncated != nil {
			ui.Show(truncated, func() { widgets.PaneWarning(theme, locales.TrafficWsMsgsTruncated) })
		}
	})
	m.detail(theme)
}

// directionTag is a message's Send or Receive tag, in 1.0.5's direction
// colors.
func directionTag(theme nui.Theme, direction string) {
	colors := desktoptheme.WebSocketPalette(theme.Get().Dark)
	label, tint, text := locales.WorkspaceWebsocketClientFilterReceive(), colors.Receive, colors.ReceiveTag
	if direction == DirectionSend {
		label, tint, text = locales.WorkspaceWebsocketClientFilterSend(), colors.Send, colors.SendTag
	}
	ui.Row().Style(s.NoShrink(true), s.MinHeight(20), s.Align(s.Center), s.Padding(0, 8, 0, 8), s.Radius(999), s.Background(tint.Alpha(0.12))).Children(func() {
		ui.Text(label).Style(s.SingleLine(true), desktoptheme.FontSize(12), s.FontWeight(700), s.TextColor(text))
	})
}

func directionIcon(direction string) *ui.SVG {
	if direction == DirectionReceive {
		return lucide.ArrowDown()
	}
	return lucide.ArrowUp()
}

func (m *MessageStream) payloadJob() string { return fmt.Sprintf("inspect:message:%p", m) }

func (m *MessageStream) open_(message logic.WebSocketDisplayMessage) {
	if m.open.Peek() {
		return
	}
	if message.Payload != nil {
		runtime.Run(m.deps.Runtime.Jobs, m.payloadJob(), message.Payload.Read, func(data string, err error) {
			if err != nil {
				m.deps.Notifier.Error(locales.DetailBodyUnavailable())
				return
			}
			if !slices.ContainsFunc(m.source, func(row logic.WebSocketDisplayMessage) bool {
				return row.ID == message.ID && row.Payload == message.Payload
			}) {
				return
			}
			message.Data = data
			m.showMessage(message)
		})
		return
	}
	if m.deps.Runtime.Jobs != nil {
		m.deps.Runtime.Jobs.Cancel(m.payloadJob())
	}
	m.showMessage(message)
}

func (m *MessageStream) showMessage(message logic.WebSocketDisplayMessage) {
	active := message
	m.active = &active
	if active.MsgType != "binary" {
		m.view.SetText(active.Data)
	}
	m.open.Set(true)
}

func (m *MessageStream) preview(message logic.WebSocketDisplayMessage) string {
	if message.MsgType == "binary" {
		return locales.WorkspaceWebsocketClientBinarySize(strconv.Itoa(message.DataSize))
	}
	return message.Data
}

// row is a message of the list as 1.0.5 drew it: its direction's arrow and
// tag, then its text or its size, with a line under it but the last when the
// rows fill the list.
func (m *MessageStream) row(theme nui.Theme, message logic.WebSocketDisplayMessage, cell ui.ListRow, size ui.Reader[ui.Size]) {
	colors := desktoptheme.WebSocketPalette(theme.Get().Dark)
	color := colors.Receive
	if message.Direction == DirectionSend {
		color = colors.Send
	}
	row := ui.Row().Key(message.ID).Style(s.Width(s.Fill), s.Height(44), s.Gap(10), s.Padding(0, 12, 0, 12), s.Align(s.Center))
	row.Style(theme.Style(func(t nui.Tokens) s.Attr {
		m.changed.Get()
		var line float32
		if cell.Index() < len(m.filtered)-1 || float32(len(m.filtered)*44) < size.Get().Height {
			line = 1
		}
		return s.Of(s.BorderWidth(0, 0, line, 0), s.BorderColor(t.Border), s.Hover(s.Background(t.Elevated)))
	}))
	row.OnClick(func() { m.open_(message) })
	row.Children(func() {
		ui.Row().Style(s.Width(28), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
			ui.Icon(directionIcon(message.Direction)).Style(s.Width(16), s.Height(16), s.TextColor(color))
		})
		ui.Row().Style(s.Width(88), s.NoShrink(true)).Children(func() { directionTag(theme, message.Direction) })
		ui.Text(m.preview(message)).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true), desktoptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
	})
}

func (m *MessageStream) detailTitle() string {
	if m.active == nil {
		return locales.WorkspaceWebsocketClientMessageDetail()
	}
	if m.active.Direction == DirectionSend {
		return locales.WorkspaceWebsocketClientMessageDetailSend()
	}
	return locales.WorkspaceWebsocketClientMessageDetailReceive()
}

// detail shows the open message as 1.0.5 did: its direction, type and size,
// then its text, or a hex view of a binary message.
func (m *MessageStream) detail(theme nui.Theme) {
	ui.Watch(m.open.Get, func(open, wasOpen bool) {
		if !open && wasOpen {
			m.closeDetail()
		}
	})
	widgets.DetailDialog(theme, m.open, func() widgets.DetailDialogOptions {
		m.open.Get()
		if m.active == nil {
			return widgets.DetailDialogOptions{Title: m.detailTitle(), Wrap: &m.wrap}
		}
		active := m.active
		binary := active != nil && active.MsgType == "binary"
		saving := m.exporting.Get()
		var actions []widgets.DetailAction
		if !binary {
			actions = append(actions, m.wrap.Action(locales.DetailWrapBody()), widgets.DetailAction{Key: "copy", Icon: lucide.Copy(), Label: locales.DetailCopyBody(), Run: func() {
				text := active.Data
				ui.Current().WriteClipboard(text)
				m.deps.Notifier.Success(locales.DetailBodyCopied())
			}})
		}
		actions = append(actions, widgets.DetailAction{Key: "save", Icon: lucide.Download(), Label: locales.DetailSaveBody(), Disabled: saving, Run: func() { m.save(active) }})
		options := widgets.DetailDialogOptions{
			Title:   m.detailTitle(),
			Actions: actions,
			Wrap:    &m.wrap,
			Header: func(palette nui.Theme) {
				ui.Dynamic(func() {
					direction, color := locales.WorkspaceWebsocketClientFilterReceive(), nui.Info
					if active.Direction == DirectionSend {
						direction, color = locales.WorkspaceWebsocketClientFilterSend(), nui.Warning
					}
					nui.Badge(palette, direction, nui.BadgeOptions{Color: color, Size: nui.LG}).Style(s.NoShrink(true))
					kind := locales.WorkspaceWebsocketClientDraftTypeText()
					if binary {
						kind = locales.WorkspaceWebsocketClientDraftTypeBinaryFile()
					}
					nui.Badge(palette, kind, nui.BadgeOptions{Color: nui.Neutral, Size: nui.LG}).Style(s.NoShrink(true))
					ui.Text(locales.WorkspaceWebsocketClientBinarySize(strconv.Itoa(active.DataSize))).Style(desktoptheme.FontSize(14), s.MinWidth(0), s.TextColor(func() s.Color { return palette.Get().Muted }))
				})
			},
			Content: func(palette nui.Theme) {
				if binary {
					m.hex.Build(palette, 1, active.Data, true)
					return
				}
				view := m.view
				ui.Watch(m.wrap.On, func(on, _ bool) { view.SetWordWrap(on) })
				c := ui.Current()
				view.BuildUnframed(func() ui.Font { return ui.Font{Family: palette.Get().Font, Size: desktoptheme.TextSize(c, 14)} })
			},
		}
		if active != nil && active.Error != "" {
			// Native messages carry their send error, which 1.0.5's had not.
			options.Lead = func(palette nui.Theme) {
				nui.Alert(palette, nui.AlertOptions{Description: active.Error, Color: nui.Warning, Variant: nui.Soft, Icon: lucide.TriangleAlert()}).Style(s.Width(s.Fill))
			}
		}
		return options
	})
}

func (m *MessageStream) save(message *logic.WebSocketDisplayMessage) {
	name, contentType := "websocket-message.txt", "text/plain"
	if message.MsgType == "binary" {
		name, contentType = "websocket-message.bin", "application/octet-stream"
	}
	saveToFile(m.deps, m.exporting, name, proxyservice.SaveBodyToFileRequest{Body: message.Data, ContentType: contentType})
}

// webSocketPane lists the entry's messages. Without a body view, once it is
// not loading, the stream shows its toolbar and "No messages", as in 1.0.5.
func (p *Panel) webSocketPane(theme nui.Theme) {
	stream := p.messages
	truncation := ui.NewSignal(false)
	ui.Watch(p.payload.Get, func(_, _ bodyRevision) {
		body := p.displayData().BodyView()
		var messages []logic.WebSocketDisplayMessage
		truncated := false
		if body != nil {
			messages = make([]logic.WebSocketDisplayMessage, 0, len(body.WebSocketMessages))
			for index, item := range body.WebSocketMessages {
				if item != nil {
					messages = append(messages, logic.ToWebSocketDisplayMessage(item, fmt.Sprintf("detail-ws-msg:%d:%d", p.entryID, index), time.Time{}))
				}
			}
			truncated = body.WsMsgsTruncated
		}
		stream.SetMessages(messages)
		truncation.Set(truncated)
	})
	ui.Show(func() bool { state := p.payload.Get(); return !state.ready && state.loading }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { p.bodyWait.spinner(theme) })
	}, func() { stream.Build(theme, truncation.Get) })
}
