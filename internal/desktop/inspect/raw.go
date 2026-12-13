package inspect

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type rawPane struct {
	view     *widgets.CodeView
	identity uint64
	text     string
	// Keep the exact SSE body borrowed from the store. Only a clipboard
	// operation needs a contiguous copy of the headers and stream.
	stream string
}

func newRawPane() *rawPane { return &rawPane{view: widgets.NewCodeView("http", true)} }

func (r *rawPane) set(text string) {
	if text != r.text || r.stream != "" {
		r.text = text
		r.stream = ""
		r.view.SetText(text)
	}
}

func (r *rawPane) setResponse(entry *logic.TrafficEntry, body *proxyservice.TrafficBodyView) {
	if body == nil || body.ResponseBodyBinary || entry.Response == nil {
		r.set(responseRawText(entry, body))
		return
	}
	ct, _ := logic.FirstHeaderValue(entry.Response.HeaderFields, "Content-Type")
	if !logic.IsEventStream(ct) {
		r.set(responseRawText(entry, body))
		return
	}
	header := responseRawText(entry, nil)
	if header != r.text || !strings.HasPrefix(body.ResponseBody, r.stream) {
		r.set(header)
	}
	appendStreamText(r.view, r.stream, body.ResponseBody)
	r.stream = body.ResponseBody
}

// loadedBody returns the panel's body view when it belongs to entry.
func (p *Panel) loadedBody(entry *logic.TrafficEntry) *proxyservice.TrafficBodyView {
	if p.displayData().SelectedEntry() != entry {
		return nil
	}
	return p.displayData().BodyView()
}

func requestRawText(entry *logic.TrafficEntry, body *proxyservice.TrafficBodyView) string {
	input := logic.RawHTTPRequestInput{Method: entry.Method, URL: entry.URL, Host: entry.Host}
	if entry.Request != nil {
		input.Protocol, input.HeaderFields = entry.Request.Proto, entry.Request.HeaderFields
	}
	if body != nil {
		input.Body, input.BodyBinary = &body.RequestBody, body.RequestBodyBinary
	}
	return logic.FormatRawHTTPRequest(input)
}

func hasRawResponse(entry *logic.TrafficEntry) bool {
	if entry.Response == nil {
		return false
	}
	_, status := logic.FirstHeaderValue(entry.Response.HeaderFields, ":status")
	return entry.Response.Proto != "" || entry.StatusCode > 0 || status
}

func responseRawText(entry *logic.TrafficEntry, body *proxyservice.TrafficBodyView) string {
	input := logic.RawHTTPResponseInput{Status: entry.Status, StatusCode: entry.StatusCode}
	if entry.Response != nil {
		input.Protocol, input.HeaderFields = entry.Response.Proto, entry.Response.HeaderFields
	}
	if body != nil {
		input.Body, input.BodyBinary = &body.ResponseBody, body.ResponseBodyBinary
	}
	return logic.FormatRawHTTPResponse(input)
}

func wrapButton(theme nui.Theme, view *widgets.CodeView) {
	button := nui.Button(theme, "", func() nui.ButtonOptions {
		color := nui.Neutral
		if view.WordWrap() {
			color = nui.Primary
		}
		return nui.ButtonOptions{Variant: nui.Ghost, Color: color, Size: nui.SM, Square: true, Leading: lucide.TextWrap(), AccessibleLabel: locales.DetailWrapBody()}
	}).OnClick(func() { view.SetWordWrap(!view.WordWrap()) })
	nui.Tooltip(theme, button, locales.DetailWrapBody, nui.TooltipOptions{})
}

func (p *Panel) buildRaw(theme nui.Theme, read func() *logic.TrafficEntry, pane *rawPane, response bool) {
	unavailable := ui.NewSignal(false)
	canCopy := ui.NewSignal(false)
	type document struct {
		record detailRevision
		body   bodyRevision
	}
	ui.Watch(func() document {
		entry := read()
		return document{detailRevision{entry, entry.Revision}, p.payload.Get()}
	}, func(current, _ document) {
		entry := current.record.entry
		if pane.identity != entry.ID {
			// Identical text in a different record still starts a new
			// document, with its own selection and stream prefix.
			pane.identity, pane.text, pane.stream = entry.ID, "", ""
		}
		body := p.loadedBody(entry)
		if response {
			pane.setResponse(entry, body)
			unavailable.Set(body != nil && body.ResponseBodyUnavailable)
		} else {
			pane.set(requestRawText(entry, body))
			unavailable.Set(body != nil && body.RequestBodyUnavailable)
		}
		canCopy.Set(body != nil && pane.text != "" && !unavailable.Peek())
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneToolbar(func() {
			ui.Show(func() bool { return p.payload.Get().loading }, func() { p.bodyWait.indicator(theme, 16) })
		}, func() {
			wrapButton(theme, pane.view)
			ui.Dynamic(func() {
				iconButton(theme, "copy", lucide.Copy(), locales.DetailCopyRawHttp(), !canCopy.Get(), func() { p.copyText(pane.text+pane.stream, locales.DetailRawHttpCopied()) })
			})
		})
		widgets.PaneContent(func() { pane.view.Build(theme, p.deps.Settings.CodeFont) })
		ui.Show(unavailable, func() { widgets.PaneWarning(theme, locales.DetailBodyUnavailable) })
	})
}

func tcpSourceLabel(source proxyservice.RawTCPTunnelSource) string {
	switch source {
	case proxyservice.RawTCPTunnelSourceDirect:
		return locales.DetailRawTcpSourceDirect()
	case proxyservice.RawTCPTunnelSourceHTTPConnect:
		return locales.DetailRawTcpSourceHttpConnect()
	case proxyservice.RawTCPTunnelSourceSOCKS5:
		return locales.DetailRawTcpSourceSocks5()
	default:
		return locales.DetailRawTcpSourceUnknown()
	}
}

func (p *Panel) rawTCP(theme nui.Theme, entry *logic.TrafficEntry) {
	source := proxyservice.RawTCPTunnelSourceUnknown
	tls := false
	if entry.RawTCP != nil {
		source, tls = entry.RawTCP.Source, entry.RawTCP.TLS
		if source == "" {
			source = proxyservice.RawTCPTunnelSourceUnknown
		}
	}
	metadata := entry.Metadata
	if metadata == nil {
		metadata = &proxyservice.Metadata{}
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(14, 12, 14, 12), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0, 8, 4, 8), s.Align(s.Center)).Children(func() {
				ui.Icon(lucide.Network()).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color { return theme.Get().Primary }))
				ui.Text(locales.DetailRawTcpTunnelInfo).Style(apptheme.FontSize(14), s.FontWeight(s.Bold))
				label, color := "TCP", nui.Neutral
				if tls {
					label, color = "TCP/TLS", nui.Info
				}
				nui.Badge(theme, label, nui.BadgeOptions{Color: color, Variant: nui.Subtle, Size: nui.SM})
				ui.Box().Style(s.Grow(1))
				p.closeButton(theme)
			})
			ui.Column().Key("tunnel-content").Style(s.Width(s.Fill), s.Gap(2)).Disabled(p.retaining).DimDisabled(false).Busy(p.retaining).Children(func() {
				detailRow(theme, "target", locales.DetailRawTcpTarget(), orDash(logic.TrafficTarget(entry)))
				detailRow(theme, "source", locales.DetailRawTcpSource(), tcpSourceLabel(source))
				detailRow(theme, "protocol", locales.DetailProtocol(), orDash(logic.TrafficProtocol(entry)))
				if source == proxyservice.RawTCPTunnelSourceHTTPConnect && entry.Request != nil && entry.Request.Proto != "" {
					detailRow(theme, "outer", locales.DetailRawTcpOuterConnectProtocol(), entry.Request.Proto)
				}
				optionalRow(theme, "local-src", locales.DetailLocalSourceAddress(), metadata.LocalSourceAddr)
				optionalRow(theme, "local-dst", locales.DetailLocalDestinationAddress(), metadata.LocalDestinationAddr)
				optionalRow(theme, "remote-src", locales.DetailRemoteSourceAddress(), metadata.RemoteSourceAddr)
				optionalRow(theme, "remote-dst", locales.DetailRemoteDestinationAddress(), metadata.RemoteDestinationAddr)
				timeRow(theme, "observed", locales.DetailRawTcpObservedAt(), entry.StartedAt)
				timeRow(theme, "local-time", locales.DetailLocalConnectionTime(), metadata.LocalConnectionEstablishedAt)
				timeRow(theme, "remote-time", locales.DetailRemoteConnectionTime(), metadata.RemoteConnectionEstablishedAt)
				timeRow(theme, "tls-time", locales.DetailSslHandshake(), metadata.SSLHandshakeCompletedAt)
				p.processSection(theme, entry)
				p.tlsSection(theme, entry)
				p.certificateSection(theme, entry)
				if source == proxyservice.RawTCPTunnelSourceHTTPConnect {
					p.connectHeaders(theme, entry)
				}
			})
		})
	})
}

func (p *Panel) connectHeaders(theme nui.Theme, entry *logic.TrafficEntry) {
	ui.Column().Key("connect").Style(s.Width(s.Fill), s.Gap(8), s.Padding(4, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Padding(0, 8, 0, 8), s.Align(s.Center)).Children(func() {
			ui.Icon(lucide.Rows3()).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color { return theme.Get().Primary }))
			ui.Text(locales.DetailRawTcpOuterConnectHeaders).Style(apptheme.FontSize(14), s.FontWeight(s.Bold))
		})
		if entry.Request == nil || len(entry.Request.HeaderFields) == 0 {
			ui.Text(locales.DetailNoHeaders).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
			return
		}
		rows := make([]widgets.KeyValue, len(entry.Request.HeaderFields))
		for index, field := range entry.Request.HeaderFields {
			rows[index] = widgets.KeyValue{Key: field.Name, Value: field.Value}
		}
		widgets.KeyValueTable(theme, rows)
	})
}
