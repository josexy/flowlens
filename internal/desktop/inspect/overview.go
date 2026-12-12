package inspect

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	desktoptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type overviewState struct {
	timing, size, process, tls, cert bool
}

const labelColumnWidth = 120

// overviewRow is a label and its value, tinted with the accent under the
// pointer.
func overviewRow(theme nui.Theme, key string) ui.Element {
	row := ui.Row().Key(key).Style(s.Width(s.Fill), s.Gap(10), s.Padding(4, 8, 4, 8), s.Radius(6))
	row.Style(s.BorderWidth(1), s.BorderColor(s.Transparent), theme.Style(func(t nui.Tokens) s.Attr {
		return s.Hover(s.Background(t.Primary.Alpha(.12)), s.BorderColor(t.Primary.Alpha(.22)))
	}))
	return row
}

// overviewLabel is the label column of an overview row.
func overviewLabel(theme nui.Theme, label string) ui.Element {
	return ui.Text(strings.ToUpper(label)).Style(s.Width(labelColumnWidth), s.NoShrink(true), desktoptheme.FontSize(14), s.FontWeight(600), s.LetterSpacing(0.5), s.TextColor(func() s.Color { return theme.Get().Toned })).Selectable()
}

// overviewValue is the value column of an overview row.
func overviewValue(theme nui.Theme, value string) ui.Element {
	return ui.Text(value).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), desktoptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text })).Selectable()
}

func detailRow(theme nui.Theme, key, label, value string) {
	overviewRow(theme, key).Children(func() {
		overviewLabel(theme, label)
		overviewValue(theme, value)
	})
}

// urlRow shows a URL with its parts in their own colors.
func urlRow(theme nui.Theme, key, label, raw string) {
	c := ui.Current()
	ranges := func() []ui.Span {
		t := theme.Get()
		colors := desktoptheme.URLPalette(t.Dark)
		parsed := logic.ParseHighlightedURL(raw)
		span := func(text string, color s.Color, weight int) ui.Span {
			return ui.Span{Text: text, Style: s.Of(s.TextColor(color), s.FontWeight(s.Weight(weight)), s.FontSize(desktoptheme.TextSize(c, 14)))}
		}
		spans := []ui.Span{span(parsed.Scheme, t.Muted, 0), span(parsed.Host, colors.Host, 600), span(parsed.Path, colors.Path, 0)}
		if parsed.HasQuery {
			spans = append(spans, span("?", colors.QueryPunct, 0))
			for index, item := range parsed.QueryItems {
				if index > 0 {
					spans = append(spans, span("&", colors.QueryPunct, 0))
				}
				spans = append(spans, span(item.Key, colors.QueryKey, 0))
				if item.HasEquals {
					spans = append(spans, span("=", colors.QueryPunct, 0), span(item.Value, colors.QueryValue, 0))
				}
			}
		}
		spans = append(spans, span(parsed.Hash, colors.Hash, 0))
		return spans
	}
	overviewRow(theme, key).Children(func() {
		overviewLabel(theme, label)
		ui.Spans(ranges).Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Selectable()
	})
}

func optionalRow(theme nui.Theme, key, label, value string) {
	if value != "" {
		detailRow(theme, key, label, value)
	}
}

// listRow shows values one per line, as 1.0.5 listed supported TLS values.
func listRow(theme nui.Theme, key, label string, values []string) {
	if len(values) == 0 {
		return
	}
	overviewRow(theme, key).Style(s.Align(s.Start)).Children(func() {
		overviewLabel(theme, label)
		ui.Column().Key("values").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
			for index, value := range values {
				// These flex along the vertical axis: keep the text's natural
				// height, including wrapped lines, instead of a zero basis.
				ui.Text(value).Key(index).Style(s.Width(s.Fill), s.NoShrink(true), desktoptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }), s.LineHeight(1.45)).Selectable()
			}
		})
	})
}

func timeRow(theme nui.Theme, key, label string, value time.Time) {
	if !value.IsZero() {
		detailRow(theme, key, label, logic.FormatTimeLocal(value))
	}
}

func section(theme nui.Theme, key, title string, open *bool, body func()) {
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Margin(4, 0, 0, 0)).Children(func() {
		header := ui.ButtonBase().Key("header").Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12), s.Padding(7, 8, 7, 8), s.Radius(6)).Label(title)
		expanded := ui.NewSignal(*open)
		header.Style(s.BorderWidth(1), theme.Style(func(t nui.Tokens) s.Attr {
			if expanded.Get() {
				return s.Of(s.Background(t.Primary.Alpha(.14)), s.BorderColor(t.Primary.Alpha(.22)), s.TextColor(t.Primary))
			}
			highlight := s.Of(s.TextColor(t.Text), s.Background(t.Primary.Alpha(.12)))
			return s.Of(s.TextColor(t.Toned), s.BorderColor(s.Transparent), s.Hover(highlight), s.FocusVisible(highlight))
		})).Expanded(expanded).OnClick(func() { *open = !*open; expanded.Set(*open) })
		header.Children(func() {
			ui.Text(title).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), desktoptheme.FontSize(14), s.FontWeight(600))
			ui.Icon(func() *ui.SVG {
				if expanded.Get() {
					return lucide.ChevronDown()
				}
				return lucide.ChevronRight()
			}).Style(s.Width(15), s.Height(15))
		})
		ui.Show(expanded, func() { ui.Column().Key("body").Style(s.Width(s.Fill), s.Gap(2)).Children(func() { ui.Dynamic(body) }) })
	})
}

func (p *Panel) overviewPane(theme nui.Theme, entry *logic.TrafficEntry) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, locales.DetailOverview(), nil)
		widgets.PaneContent(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					p.basicRows(theme, entry)
					p.processSection(theme, entry)
					p.tlsSection(theme, entry)
					p.certificateSection(theme, entry)
					p.metricsSections(theme, entry)
				})
			})
		})
	})
}

func proto(message *proxyservice.HTTPMessage) string {
	if message == nil {
		return "-"
	}
	return message.Proto
}

func (p *Panel) basicRows(theme nui.Theme, entry *logic.TrafficEntry) {
	overviewRow(theme, "method").Children(func() {
		overviewLabel(theme, locales.DetailMethod())
		color := desktoptheme.MethodColor(entry.Method)
		ui.Box().Style(s.MinHeight(20), s.Padding(0, 8, 0, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color { return color.Alpha(0.13).Over(theme.Get().Background) })).Children(func() {
			ui.Text(entry.Method).Style(s.SingleLine(true), desktoptheme.FontSize(14), s.FontWeight(s.Bold), s.TextColor(color))
		})
	})
	urlRow(theme, "url", locales.DetailUrl(), entry.URL)
	detailRow(theme, "path", locales.DetailPath(), entry.Path)
	status := "-"
	if entry.StatusCode != 0 {
		status = strconv.Itoa(entry.StatusCode)
	}
	detailRow(theme, "status", locales.DetailStatusCode(), status)
	detailRow(theme, "proto-req", locales.DetailProtocol()+" (Req)", proto(entry.Request))
	detailRow(theme, "proto-res", locales.DetailProtocol()+" (Res)", proto(entry.Response))
	detailRow(theme, "server", locales.DetailServerAddress(), entry.Host)
	if metadata := entry.Metadata; metadata != nil {
		optionalRow(theme, "local-src", locales.DetailLocalSourceAddress(), metadata.LocalSourceAddr)
		optionalRow(theme, "local-dst", locales.DetailLocalDestinationAddress(), metadata.LocalDestinationAddr)
		optionalRow(theme, "remote-src", locales.DetailRemoteSourceAddress(), metadata.RemoteSourceAddr)
		optionalRow(theme, "remote-dst", locales.DetailRemoteDestinationAddress(), metadata.RemoteDestinationAddr)
		timeRow(theme, "local-time", locales.DetailLocalConnectionTime(), metadata.LocalConnectionEstablishedAt)
		timeRow(theme, "remote-time", locales.DetailRemoteConnectionTime(), metadata.RemoteConnectionEstablishedAt)
		timeRow(theme, "request-time", locales.DetailRequestTime(), metadata.RequestProcessedAt)
		timeRow(theme, "tls-time", locales.DetailSslHandshake(), metadata.SSLHandshakeCompletedAt)
	}
}

func processStatusMessage(process *proxyservice.ProcessInfo) string {
	reasons := map[string]func() string{
		"remote_client": locales.DetailProcessReasonRemoteClient, "queue_full": locales.DetailProcessReasonQueueFull,
		"lookup_timeout": locales.DetailProcessReasonLookupTimeout, "socket_owner_not_found": locales.DetailProcessStatusNotFound,
		"socket_scan_restricted": locales.DetailProcessStatusPermissionDenied, "process_scan_restricted": locales.DetailProcessStatusPermissionDenied,
		"multiple_socket_owners": locales.DetailProcessStatusAmbiguous, "metadata_denied": locales.DetailProcessReasonMetadataDenied,
	}
	if reason, ok := reasons[process.UnavailableReason]; ok {
		return reason()
	}
	switch process.Status {
	case proxyservice.ProcessStatusPending:
		return locales.DetailProcessStatusPending()
	case proxyservice.ProcessStatusResolved:
		if process.UnavailableReason != "" {
			return locales.DetailProcessStatusUnavailable()
		}
		return ""
	case proxyservice.ProcessStatusRemote:
		return locales.DetailProcessStatusRemote()
	case proxyservice.ProcessStatusNotFound:
		return locales.DetailProcessStatusNotFound()
	case proxyservice.ProcessStatusPermissionDenied:
		return locales.DetailProcessStatusPermissionDenied()
	case proxyservice.ProcessStatusUnsupported:
		return locales.DetailProcessStatusUnsupported()
	case proxyservice.ProcessStatusAmbiguous:
		return locales.DetailProcessStatusAmbiguous()
	default:
		return locales.DetailProcessStatusUnavailable()
	}
}

func processDisplayName(process *proxyservice.ProcessInfo) string {
	switch {
	case process.DisplayName != "":
		return process.DisplayName
	case process.ProcessName != "":
		return process.ProcessName
	case process.PID != 0:
		return locales.TrafficProcessPid(strconv.FormatUint(uint64(process.PID), 10))
	default:
		return locales.DetailProcessUnknown()
	}
}

func orDash(value string) string {
	if value == "" {
		return logic.UnknownValue
	}
	return value
}

func (p *Panel) processSection(theme nui.Theme, entry *logic.TrafficEntry) {
	if entry.Metadata == nil || entry.Metadata.Process == nil {
		return
	}
	process := entry.Metadata.Process
	section(theme, "process", locales.DetailProcess(), &p.overview.process, func() {
		overviewRow(theme, "app").Style(s.Align(s.Center)).Children(func() {
			overviewLabel(theme, locales.DetailProcessApplicationName())
			if process.Status == proxyservice.ProcessStatusResolved && p.deps.Icons != nil {
				widgets.ProcessIcon(p.deps.Icons, func() string { return process.IconKey }, 24, theme).Style(s.NoShrink(true))
			}
			overviewValue(theme, processDisplayName(process))
		})
		if message := processStatusMessage(process); message != "" {
			ui.Text(message).Key("status").Style(desktoptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Padding(4, 8, 4, 8))
		}
		detailRow(theme, "name", locales.DetailProcessName(), orDash(process.ProcessName))
		pid := logic.UnknownValue
		if process.PID != 0 {
			pid = strconv.FormatUint(uint64(process.PID), 10)
		}
		detailRow(theme, "pid", locales.DetailProcessPid(), pid)
		optionalRow(theme, "app-id", locales.DetailProcessAppId(), process.AppID)
		overviewRow(theme, "path").Style(s.Align(s.Center)).Children(func() {
			overviewLabel(theme, locales.DetailProcessExecutablePath())
			overviewValue(theme, orDash(process.ExecutablePath))
			if process.ExecutablePath != "" {
				iconButton(theme, "copy-path", lucide.Copy(), locales.DetailCopyProcessPath(), false, func() { p.copyText(process.ExecutablePath, locales.DetailProcessPathCopied()) })
			}
		})
	})
}

func (p *Panel) tlsSection(theme nui.Theme, entry *logic.TrafficEntry) {
	if entry.Metadata == nil || entry.Metadata.TLS == nil {
		return
	}
	tls := entry.Metadata.TLS
	section(theme, "tls", locales.DetailTlsInfo(), &p.overview.tls, func() {
		optionalRow(theme, "sni", locales.DetailTlsServerName(), tls.ServerName)
		optionalRow(theme, "version", locales.DetailTlsVersion(), tls.SelectedVersion)
		optionalRow(theme, "alpn", locales.DetailAlpn(), tls.SelectedALPN)
		optionalRow(theme, "cipher", locales.DetailCipherSuite(), tls.SelectedCipherSuite)
		listRow(theme, "supported-versions", locales.DetailSupportedTlsVersions(), tls.SupportedVersion)
		listRow(theme, "supported-alpn", locales.DetailSupportedAlpns(), tls.SupportedALPN)
		listRow(theme, "supported-ciphers", locales.DetailSupportedCipherSuites(), tls.SupportedCipherSuites)
	})
}

func pkixRows(theme nui.Theme, prefix string, name *proxyservice.PkixName, labels pkixLabels) {
	if name == nil {
		return
	}
	optionalRow(theme, prefix+"cn", labels.common, name.CommonName)
	optionalRow(theme, prefix+"org", labels.org, strings.Join(name.Organization, ", "))
	optionalRow(theme, prefix+"ou", labels.unit, strings.Join(name.OrganizationalUnit, ", "))
	optionalRow(theme, prefix+"country", labels.country, strings.Join(name.Country, ", "))
	optionalRow(theme, prefix+"locality", labels.locality, strings.Join(name.Locality, ", "))
	optionalRow(theme, prefix+"province", labels.province, strings.Join(name.Province, ", "))
	optionalRow(theme, prefix+"street", labels.street, strings.Join(name.StreetAddress, ", "))
	optionalRow(theme, prefix+"postal", labels.postal, strings.Join(name.PostalCode, ", "))
	optionalRow(theme, prefix+"serial", labels.serial, name.SerialNumber)
}

type pkixLabels struct {
	common, org, unit, country, locality, province, street, postal, serial string
}

func (p *Panel) certificateSection(theme nui.Theme, entry *logic.TrafficEntry) {
	if entry.Metadata == nil || entry.Metadata.Certificate == nil {
		return
	}
	cert := entry.Metadata.Certificate
	section(theme, "cert", locales.DetailCertInfo(), &p.overview.cert, func() {
		if cert.Version != 0 {
			detailRow(theme, "version", locales.DetailCertVersion(), strconv.Itoa(cert.Version))
		}
		if cert.NotBeforeMicros != 0 {
			detailRow(theme, "before", locales.DetailCertNotBefore(), logic.FormatUnixMicrosLocal(cert.NotBeforeMicros))
		}
		if cert.NotAfterMicros != 0 {
			detailRow(theme, "after", locales.DetailCertNotAfter(), logic.FormatUnixMicrosLocal(cert.NotAfterMicros))
		}
		pkixRows(theme, "subject-", cert.Subject, pkixLabels{
			locales.DetailCertSubject(), locales.DetailCertSubjectOrg(), locales.DetailCertSubjectOu(), locales.DetailCertSubjectCountry(),
			locales.DetailCertSubjectLocality(), locales.DetailCertSubjectProvince(), locales.DetailCertSubjectStreet(), locales.DetailCertSubjectPostal(), locales.DetailCertSubjectSerial(),
		})
		pkixRows(theme, "issuer-", cert.Issuer, pkixLabels{
			locales.DetailCertIssuer(), locales.DetailCertIssuerOrg(), locales.DetailCertIssuerOu(), locales.DetailCertIssuerCountry(),
			locales.DetailCertIssuerLocality(), locales.DetailCertIssuerProvince(), locales.DetailCertIssuerStreet(), locales.DetailCertIssuerPostal(), locales.DetailCertIssuerSerial(),
		})
		optionalRow(theme, "dns", locales.DetailCertDns(), strings.Join(cert.DNSNames, ", "))
		optionalRow(theme, "ips", locales.DetailCertIps(), strings.Join(cert.IPAddresses, ", "))
		optionalRow(theme, "serial", locales.DetailCertSerialNumber(), cert.SerialNumber)
		optionalRow(theme, "algorithm", locales.DetailCertSignatureAlgorithm(), cert.SignatureAlgorithm)
		optionalRow(theme, "sha1", locales.DetailCertSha1Fingerprint(), cert.Sha1Fingerprint)
		optionalRow(theme, "sha256", locales.DetailCertSha256Fingerprint(), cert.Sha256Fingerprint)
	})
}

func metricsOf(message *proxyservice.HTTPMessage) *proxyservice.HTTPMessageMetrics {
	if message == nil || message.Metrics == nil {
		return &proxyservice.HTTPMessageMetrics{StartedAtMicros: -1, EndedAtMicros: -1, HeaderSize: -1, BodySize: -1}
	}
	return message.Metrics
}

func hasMetrics(message *proxyservice.HTTPMessage) bool {
	return message != nil && message.Metrics != nil
}

func stateBadge(theme nui.Theme, metrics *proxyservice.HTTPMessageMetrics) {
	label, color := "", nui.Neutral
	switch metrics.State {
	case proxyservice.HTTPMessageStatePending:
		label, color = locales.DetailMetricStatePending(), nui.Warning
	case proxyservice.HTTPMessageStateFailed:
		label, color = locales.DetailMetricStateFailed(), nui.Error
	case proxyservice.HTTPMessageStateCanceled:
		label, color = locales.DetailMetricStateCanceled(), nui.Neutral
	}
	if label != "" {
		nui.Badge(theme, label, nui.BadgeOptions{Color: color, Variant: nui.Subtle, Size: nui.SM})
	}
}

func metricRow(theme nui.Theme, key, label, value string, badge func()) {
	overviewRow(theme, key).Style(s.Align(s.Center)).Children(func() {
		overviewLabel(theme, label)
		if value != logic.UnknownValue || badge == nil {
			ui.Text(value).Style(desktoptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text })).Selectable()
		}
		if badge != nil {
			badge()
		}
	})
}

func (p *Panel) metricsSections(theme nui.Theme, entry *logic.TrafficEntry) {
	if !hasMetrics(entry.Request) && !hasMetrics(entry.Response) {
		if entry.Type != "tcp" {
			ui.Row().Key("no-metrics").Style(s.Width(s.Fill), s.Gap(8), s.Padding(8), s.Align(s.Center)).Children(func() {
				ui.Icon(lucide.Info()).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
				ui.Text(locales.DetailLegacyMetricsUnavailable).Style(desktoptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
		}
		return
	}
	request, response := metricsOf(entry.Request), metricsOf(entry.Response)
	timings := proxyservice.HTTPConnectionTimings{DNSStartedAtMicros: -1, DNSEndedAtMicros: -1, ConnectStartedAtMicros: -1, ConnectEndedAtMicros: -1, TLSStartedAtMicros: -1, TLSEndedAtMicros: -1}
	if entry.Metadata != nil && entry.Metadata.ConnectionTimings != nil {
		timings = *entry.Metadata.ConnectionTimings
	}
	section(theme, "timing", locales.DetailTiming(), &p.overview.timing, func() {
		metricRow(theme, "dns", locales.DetailUpstreamDns(), logic.FormatDurationMicros(timings.DNSStartedAtMicros, timings.DNSEndedAtMicros), nil)
		metricRow(theme, "connect", locales.DetailUpstreamConnect(), logic.FormatDurationMicros(timings.ConnectStartedAtMicros, timings.ConnectEndedAtMicros), nil)
		metricRow(theme, "tls", locales.DetailUpstreamTls(), logic.FormatDurationMicros(timings.TLSStartedAtMicros, timings.TLSEndedAtMicros), nil)
		metricRow(theme, "req-start", locales.DetailRequestStart(), logic.FormatUnixMicrosLocal(request.StartedAtMicros), nil)
		metricRow(theme, "req-end", locales.DetailRequestEnd(), logic.FormatUnixMicrosLocal(request.EndedAtMicros), nil)
		metricRow(theme, "req-duration", locales.DetailRequestDuration(), logic.FormatDurationMicros(request.StartedAtMicros, request.EndedAtMicros), func() { stateBadge(theme, request) })
		metricRow(theme, "res-start", locales.DetailResponseStart(), logic.FormatUnixMicrosLocal(response.StartedAtMicros), nil)
		metricRow(theme, "res-end", locales.DetailResponseEnd(), logic.FormatUnixMicrosLocal(response.EndedAtMicros), nil)
		metricRow(theme, "res-duration", locales.DetailResponseDuration(), logic.FormatDurationMicros(response.StartedAtMicros, response.EndedAtMicros), func() { stateBadge(theme, response) })
		metricRow(theme, "total", locales.DetailTotalDuration(), logic.FormatDurationMicros(request.StartedAtMicros, response.EndedAtMicros), nil)
	})
	requestSize := logic.SummarizeHTTPMessageSize(request.HeaderSize, request.BodySize, entry.Request != nil && entry.Request.HeadersTruncated)
	responseSize := logic.SummarizeHTTPMessageSize(response.HeaderSize, response.BodySize, entry.Response != nil && entry.Response.HeadersTruncated)
	section(theme, "size", locales.DetailMessageSize(), &p.overview.size, func() {
		size := func(key, label string, value int64) {
			metricRow(theme, key, label, logic.FormatFileSize(value), nil)
		}
		size("req-total", locales.DetailRequestSize(), requestSize.Total)
		size("req-header", locales.DetailRequestHeaderSize(), requestSize.Header)
		size("req-body", locales.DetailRequestBodySize(), requestSize.Body)
		size("res-total", locales.DetailResponseSize(), responseSize.Total)
		size("res-header", locales.DetailResponseHeaderSize(), responseSize.Header)
		size("res-body", locales.DetailResponseBodySize(), responseSize.Body)
		size("total", locales.DetailTotalSize(), logic.SumKnownByteSizes(requestSize.Total, responseSize.Total))
	})
}
