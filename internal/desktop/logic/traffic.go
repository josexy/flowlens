package logic

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"

	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

// TrafficEntry is one captured exchange.
type TrafficEntry = proxyservice.TrafficEntry

// BreakpointReason localizes a known skip reason. Other reasons are recorded
// errors and stay as they are.
func BreakpointReason(reason string) string {
	switch reason {
	case breakpointservice.SkipQueueFull:
		return locales.BreakpointsReasonQueueFull()
	case breakpointservice.SkipRequestTooLarge:
		return locales.BreakpointsReasonRequestTooLarge()
	case breakpointservice.SkipRequestTimedOut:
		return locales.BreakpointsReasonRequestTimedOut()
	}
	return reason
}

// BreakpointBodyReason localizes a known read-only or unavailable body reason.
// Other reasons are backend errors and stay as they are.
func BreakpointBodyReason(reason string) string {
	switch reason {
	case breakpointservice.BodyReasonTooLarge:
		return locales.BreakpointsBodyReasonTooLarge()
	case breakpointservice.BodyReasonDecodedTooLarge:
		return locales.BreakpointsBodyReasonDecodedTooLarge()
	case breakpointservice.BodyReasonTimedOut:
		return locales.BreakpointsBodyReasonTimedOut()
	case breakpointservice.BodyReasonStreaming, breakpointservice.BodyReasonStreamingType:
		return locales.BreakpointsBodyReasonStreaming()
	case breakpointservice.BodyReasonUnsupportedEncoding:
		return locales.BreakpointsBodyReasonUnsupportedEncoding()
	case breakpointservice.BodyReasonBinaryOrInvalidUTF8, breakpointservice.BodyReasonBinaryContentType:
		return locales.BreakpointsBodyReasonBinary()
	case breakpointservice.BodyReasonInvalidContentType:
		return locales.BreakpointsBodyReasonInvalidContentType()
	case breakpointservice.BodyReasonNonUTF8Charset:
		return locales.BreakpointsBodyReasonNonUTF8Charset()
	}
	return reason
}

// ProcessCategoryUnavailableKey groups traffic with no identified process.
const ProcessCategoryUnavailableKey = "process:unavailable"

// IsHARExportableHistoryFormat reports whether a history version can be
// exported as HAR.
func IsHARExportableHistoryFormat(version int) bool { return version >= 1 && version <= 3 }

// AdvanceEvictionWatermark returns the highest evicted ID seen.
func AdvanceEvictionWatermark(watermark uint64, evicted ...uint64) uint64 {
	for _, id := range evicted {
		if id > watermark {
			watermark = id
		}
	}
	return watermark
}

// IsTrafficEntryEvicted reports whether id left the bounded window.
func IsTrafficEntryEvicted(id, watermark uint64) bool {
	return id > 0 && watermark > 0 && id <= watermark
}

// HostPort is an address split into host and port.
type HostPort struct{ Host, Port string }

var (
	bracketedIPv6Pattern = regexp.MustCompile(`^\[([^\]]+)\](?::([^:]+))?$`)
	digitsPattern        = regexp.MustCompile(`^\d+$`)
)

// ParseHostPort splits an address, supporting bracketed IPv6.
func ParseHostPort(address string) HostPort {
	normalized := strings.TrimSpace(address)
	if normalized == "" {
		return HostPort{}
	}
	if match := bracketedIPv6Pattern.FindStringSubmatch(normalized); match != nil {
		return HostPort{Host: match[1], Port: match[2]}
	}
	last := strings.LastIndexByte(normalized, ':')
	if last > 0 && strings.IndexByte(normalized, ':') == last && digitsPattern.MatchString(normalized[last+1:]) {
		return HostPort{Host: normalized[:last], Port: normalized[last+1:]}
	}
	return HostPort{Host: normalized}
}

// SplitHostPortToIP returns an address's host.
func SplitHostPortToIP(address string) string { return ParseHostPort(address).Host }

// ProtocolLabel shortens an HTTP version for the table.
func ProtocolLabel(proto string) string {
	if proto == "HTTP/2.0" {
		return "h2"
	}
	return proto
}

// IsRawTCP reports whether entry is a raw TCP tunnel.
func IsRawTCP(entry *TrafficEntry) bool { return entry != nil && entry.Type == "tcp" }

// IsWebSocket reports whether entry is a WebSocket exchange.
func IsWebSocket(entry *TrafficEntry) bool {
	return entry != nil && (entry.Type == "ws" || entry.Type == "wss")
}

// IsHTTP reports whether entry is an HTTP exchange.
func IsHTTP(entry *TrafficEntry) bool {
	return entry != nil && (entry.Type == "http" || entry.Type == "https")
}

// TrafficTarget returns an entry's host or tunnel address.
func TrafficTarget(entry *TrafficEntry) string {
	if IsRawTCP(entry) && entry.RawTCP != nil {
		if hostPort := strings.TrimSpace(entry.RawTCP.HostPort); hostPort != "" {
			return hostPort
		}
	}
	return strings.TrimSpace(entry.Host)
}

// TrafficCategoryHost returns the host an entry is grouped under.
func TrafficCategoryHost(entry *TrafficEntry) string {
	target := TrafficTarget(entry)
	if IsRawTCP(entry) {
		if host := ParseHostPort(target).Host; host != "" {
			return host
		}
	}
	return target
}

// TrafficTargetPort returns a raw tunnel's port.
func TrafficTargetPort(entry *TrafficEntry) string {
	if !IsRawTCP(entry) {
		return ""
	}
	return ParseHostPort(TrafficTarget(entry)).Port
}

// ProcessCategory identifies the process an entry belongs to.
type ProcessCategory struct {
	Resolved                                                             bool
	Key, Label, DisplayName, ProcessName, ExecutablePath, AppID, IconKey string
}

// Keeping the two parts separate lets aggregation count repeated identities
// without allocating a prefixed string for every row.
type processIdentity struct{ prefix, value string }

func (id processIdentity) key() string {
	if id.prefix == "" {
		return ProcessCategoryUnavailableKey
	}
	return id.prefix + id.value
}

func trafficProcessIdentity(entry *TrafficEntry) processIdentity {
	if entry.Metadata == nil || entry.Metadata.Process == nil || entry.Metadata.Process.Status != proxyservice.ProcessStatusResolved {
		return processIdentity{}
	}
	process := entry.Metadata.Process
	name := strings.TrimSpace(process.ProcessName)
	if name == "" && strings.TrimSpace(process.DisplayName) == "" {
		return processIdentity{}
	}
	if app := strings.TrimSpace(process.AppID); app != "" {
		return processIdentity{"app:", app}
	}
	if exe := strings.TrimSpace(process.ExecutablePath); exe != "" {
		return processIdentity{"exe:", exe}
	}
	if name != "" {
		return processIdentity{"name:", name}
	}
	return processIdentity{}
}

// TrafficProcessCategory groups an entry by stable process identity.
func TrafficProcessCategory(entry *TrafficEntry) ProcessCategory {
	return processCategory(entry, trafficProcessIdentity(entry).key())
}

func processCategory(entry *TrafficEntry, key string) ProcessCategory {
	if key == ProcessCategoryUnavailableKey {
		return ProcessCategory{Key: key}
	}
	process := entry.Metadata.Process
	name := strings.TrimSpace(process.ProcessName)
	displayName := strings.TrimSpace(process.DisplayName)
	return ProcessCategory{
		Resolved: true, Key: key, Label: cmp.Or(displayName, name), DisplayName: displayName, ProcessName: name,
		ExecutablePath: strings.TrimSpace(process.ExecutablePath), AppID: strings.TrimSpace(process.AppID), IconKey: strings.TrimSpace(process.IconKey),
	}
}

// TrafficMatchesCategoryFilters applies the host and process selections.
func TrafficMatchesCategoryFilters(entry *TrafficEntry, hosts, processes map[string]bool) bool {
	if len(hosts) > 0 && !hosts[TrafficCategoryHost(entry)] {
		return false
	}
	return len(processes) == 0 || processes[TrafficProcessCategory(entry).Key]
}

// TrafficProtocol returns the protocol label of an entry.
func TrafficProtocol(entry *TrafficEntry) string {
	if IsRawTCP(entry) {
		if entry.Metadata != nil && entry.Metadata.TLS != nil {
			if alpn := strings.TrimSpace(entry.Metadata.TLS.SelectedALPN); alpn != "" {
				return alpn
			}
		}
		if entry.RawTCP != nil && entry.RawTCP.TLS {
			return "TLS"
		}
		return "TCP"
	}
	proto := ""
	if entry.Response != nil {
		proto = entry.Response.Proto
	}
	if proto == "" && entry.Request != nil {
		proto = entry.Request.Proto
	}
	return ProtocolLabel(proto)
}

// TrafficTypeLabel returns an entry's type as the table shows it.
func TrafficTypeLabel(entry *TrafficEntry) string {
	if proxyservice.IsGRPC(entry) {
		return "gRPC"
	}
	if IsRawTCP(entry) {
		if entry.RawTCP != nil && entry.RawTCP.TLS {
			return "TCP/TLS"
		}
		return "TCP"
	}
	return strings.ToUpper(entry.Type)
}

// TrafficStatusLabel is a presentation value. Sorting and HTTP class filters
// continue using the numeric HTTP code.
func TrafficStatusLabel(entry *TrafficEntry) string {
	http := FormatStatusCode(entry.StatusCode)
	if !proxyservice.IsGRPC(entry) {
		if entry.Error != nil {
			return "ERR"
		}
		return http
	}
	if entry.Error != nil && entry.StatusCode == 0 {
		http = "ERR"
	}
	code, open := proxyservice.GRPCResult(entry)
	rpc := "?"
	switch {
	case open:
		rpc = "…"
	case code.Present && !code.Invalid:
		rpc = strconv.FormatUint(uint64(code.Value), 10)
	}
	return http + "/" + rpc
}

// TrafficMethodLabel returns an entry's method or a dash.
func TrafficMethodLabel(entry *TrafficEntry) string {
	if method := strings.TrimSpace(entry.Method); method != "" {
		return method
	}
	return UnknownValue
}

// TrafficPathLabel returns an entry's path or a dash.
func TrafficPathLabel(entry *TrafficEntry) string {
	if IsRawTCP(entry) {
		return UnknownValue
	}
	if path := strings.TrimSpace(entry.Path); path != "" {
		return path
	}
	return UnknownValue
}

func TrafficDurationLabel(entry *TrafficEntry) string {
	duration, known := TrafficTotalDurationMicros(entry)
	if !known {
		return FormatDurationMicros(0, -1)
	}
	return FormatDurationMicros(0, duration)
}

func TrafficSizeLabel(entry *TrafficEntry) string {
	size, known := TrafficTotalSizeBytes(entry)
	if !known {
		return FormatFileSize(UnknownSize)
	}
	return FormatFileSize(size)
}

// TrafficTotalDurationMicros returns the exchange duration, or false while it
// is unknown.
func TrafficTotalDurationMicros(entry *TrafficEntry) (int64, bool) {
	if entry.Request == nil || entry.Request.Metrics == nil || entry.Response == nil || entry.Response.Metrics == nil {
		return 0, false
	}
	started, ended := entry.Request.Metrics.StartedAtMicros, entry.Response.Metrics.EndedAtMicros
	if started < 0 || ended < started {
		return 0, false
	}
	return ended - started, true
}

func messageSize(message *proxyservice.HTTPMessage) int64 {
	if message == nil || message.Metrics == nil {
		return UnknownSize
	}
	return SummarizeHTTPMessageSize(message.Metrics.HeaderSize, message.Metrics.BodySize, message.HeadersTruncated).Total
}

// TrafficTotalSizeBytes returns the exchange size, or false while it is unknown.
func TrafficTotalSizeBytes(entry *TrafficEntry) (int64, bool) {
	total := SumKnownByteSizes(messageSize(entry.Request), messageSize(entry.Response))
	return total, total >= 0
}

// TrafficMatchesSearch reports whether entry matches a search query.
func TrafficMatchesSearch(entry *TrafficEntry, query string) bool {
	normalized := strings.ToLower(strings.TrimSpace(query))
	if normalized == "" {
		return true
	}
	contains := func(value string) bool { return strings.Contains(strings.ToLower(value), normalized) }
	if contains(entry.URL) || contains(entry.Host) || contains(entry.Path) {
		return true
	}
	if !IsRawTCP(entry) {
		return false
	}
	target := TrafficTarget(entry)
	parsed := ParseHostPort(target)
	return contains(target) || contains(parsed.Host) || contains(parsed.Port) ||
		entry.RawTCP != nil && contains(string(entry.RawTCP.Source))
}

// TrafficCapabilities says which actions an entry supports.
type TrafficCapabilities struct {
	CanLoadBody, CanSubscribeLiveDetail, CanEditRequest, CanResend, CanCopyCurl, CanSaveToCollection bool
}

// CapabilitiesOf returns what an entry supports.
func CapabilitiesOf(entry *TrafficEntry) TrafficCapabilities {
	if entry == nil || IsRawTCP(entry) {
		return TrafficCapabilities{}
	}
	http, websocket := IsHTTP(entry), IsWebSocket(entry)
	return TrafficCapabilities{
		CanLoadBody:            http || websocket,
		CanSubscribeLiveDetail: http || websocket,
		CanEditRequest:         http || websocket,
		CanResend:              http,
		CanCopyCurl:            http,
		CanSaveToCollection:    http || websocket,
	}
}

// FormatStatusCode shows a status code or a dash.
func FormatStatusCode(code int) string {
	if code == 0 {
		return UnknownValue
	}
	return strconv.Itoa(code)
}
