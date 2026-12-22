package inspect

import (
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/keytest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func timelineEntry() *logic.TrafficEntry {
	entry := httpEntry()
	const start = 1_797_400_000_000_000
	entry.Request.Metrics = &proxyservice.HTTPMessageMetrics{StartedAtMicros: start, EndedAtMicros: start + 123, State: proxyservice.HTTPMessageStateCompleted}
	entry.Response.Metrics = &proxyservice.HTTPMessageMetrics{StartedAtMicros: start + 456, EndedAtMicros: start + 999, State: proxyservice.HTTPMessageStateCompleted}
	return entry
}

func timelineConnection(entry *logic.TrafficEntry) {
	base := entry.Request.Metrics.StartedAtMicros - 25000
	entry.Metadata = &proxyservice.Metadata{
		LocalConnectionEstablishedAt: time.UnixMicro(base),
		RequestProcessedAt:           time.UnixMicro(base + 24000),
		SSLHandshakeCompletedAt:      time.UnixMicro(base + 22000),
		ConnectionTimings: &proxyservice.HTTPConnectionTimings{
			DNSStartedAtMicros: base + 1000, DNSEndedAtMicros: base + 3000,
			ConnectStartedAtMicros: base + 3000, ConnectEndedAtMicros: base + 9000,
			TLSStartedAtMicros: base + 10000, TLSEndedAtMicros: base + 22000,
		},
	}
}

func (f *fixture) hoverTimeline(label string, x float32, want ...string) {
	f.t.Helper()
	rect, ok := f.tester.Find(label)
	if !ok {
		f.t.Fatalf("missing row %q", label)
	}
	point := rect.Center()
	if x > 0 {
		point.X = x
	}
	f.tester.MoveTo(point)
	f.tester.Advance(time.Second)
	rendertest.SettleTheme(f.tester)
	for _, text := range f.tester.Texts() {
		if !strings.Contains(text, "\n") {
			continue
		}
		match := true
		for _, part := range want {
			match = match && strings.Contains(text, part)
		}
		if match {
			return
		}
	}
	f.t.Fatalf("hover over %s at %v: want %q in a tooltip, got %q", label, point, want, f.tester.Texts())
}

func timelineRGBA(c s.Color) color.RGBA {
	return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A}
}

// Rounded clips on macOS can blend the ends of a bar and even the center
// of a one-pixel marker.
func nearTimelineColor(a, b color.RGBA) bool {
	close := func(x, y uint8) bool { return max(x, y)-min(x, y) <= 2 }
	return close(a.R, b.R) && close(a.G, b.G) && close(a.B, b.B) && a.A == b.A
}

// Compare both halves independently so the same check covers a striped overlap.
func (f *fixture) checkTimelineRaised(label string, x int, raised bool) {
	f.t.Helper()
	row, ok := f.tester.Find(label)
	if !ok {
		f.t.Fatalf("missing row %q", label)
	}
	frame, y := f.tester.Image(), int(row.Center().Y)
	for _, side := range []int{-1, 1} {
		inner := frame.RGBAAt(x, y+side*2)
		outer := frame.RGBAAt(x, y+side*6)
		if nearTimelineColor(outer, inner) != raised {
			f.t.Fatalf("%s x=%d side=%d: want raised=%v, inner=%v outer=%v", label, x, side, raised, inner, outer)
		}
	}
}

func TestRenderOverviewTimelineHover(t *testing.T) {
	entry := timelineEntry()
	timelineConnection(entry)
	f := newFixture(t, entry, nil)
	f.settings.ToggleTrafficDetailLayout(nil)
	f.tester.Resize(1050, 840)
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f.tester.SetLocale("zh-Hans")
	f.setDark(false)
	rendertest.SettleTheme(f.tester)
	label := locales.DetailTimelineSetup()
	row, ok := f.tester.Find(label)
	if !ok {
		t.Fatal("no setup bar")
	}
	f.checkTimelineRaised(label, 190, false)
	f.tester.MoveTo(ui.Point{X: 190, Y: row.Center().Y})
	rendertest.SettleTheme(f.tester)
	f.checkTimelineRaised(label, 190, true)
	f.checkTimelineRaised("TCP 连接", 190, true)
	f.checkTimelineRaised(label, 230, false)
	f.checkTimelineRaised(label, 320, false)
	f.checkTimelineRaised("TLS 握手", 320, false)
	f.checkTimelineRaised("HTTP 总计", 190, false)
	f.checkTimelineBar(label, 1,
		[]s.Color{nui.VioletPalette().Shade(500), nui.CyanPalette().Shade(500), f.settings.Theme().Config.Light.Dimmed, nui.PinkPalette().Shade(500)},
		[]float64{2, 8, 9, 21})
	if after, _ := f.tester.Find(label); after != row {
		t.Fatalf("hover moved the row: %v -> %v", row, after)
	}
	rendertest.Shoot(t, f.tester, "overview-hover-tcp-light")
	f.tester.MoveTo(ui.Point{})
	rendertest.SettleTheme(f.tester)
	f.checkTimelineRaised(label, 190, false)
	f.checkTimelineRaised("TCP 连接", 190, false)

	// In the opposite direction both bars follow reduced motion immediately.
	f.tester.SetReduceMotion(true)
	tcp, _ := f.tester.Find(locales.DetailTimelineTcp())
	f.tester.MoveTo(ui.Point{X: 190, Y: tcp.Center().Y})
	f.checkTimelineRaised(locales.DetailTimelineTcp(), 190, true)
	f.checkTimelineRaised(label, 190, true)
	f.tester.MoveTo(ui.Point{X: 320, Y: tcp.Center().Y})
	f.checkTimelineRaised(locales.DetailTimelineTcp(), 190, false)
	f.checkTimelineRaised(label, 190, false)
}

func TestRenderOverviewTimelineConnection(t *testing.T) {
	first, next := timelineEntry(), timelineEntry()
	next.ID = 2
	timelineConnection(first)
	timelineConnection(next)
	f := newFixture(t, nil, nil)
	history := store.NewHistoryStore(f.rt, nil)
	history.Traffic.Load("session", []*logic.TrafficEntry{next, first})
	f.panel.data = store.HistoryDetailData{History: history}
	open := func(entry *logic.TrafficEntry) {
		history.Traffic.Selected, history.Traffic.DetailEntry, history.Traffic.ShowDetailPanel = entry, entry, true
		f.remount(t)
		f.tester.Resize(1050, 840)
		f.settle()
	}
	f.settings.ToggleTrafficDetailLayout(nil)
	open(first)
	f.lacks(locales.DetailTimelineReused())
	f.lacks("Separate Scale")
	for _, label := range []string{"Request Time", "SSL Handshake", "Upstream Connection", "HTTP Total"} {
		f.has(label)
	}
	for _, text := range []string{"DNS", "TCP", "TLS", "2 ms", "6 ms", "12 ms", "21 ms", "999 μs"} {
		f.has(text)
	}
	f.setDark(false)
	rendertest.SettleTheme(f.tester)
	f.checkTimelineBar(locales.DetailTimelineSetup(), 1,
		[]s.Color{nui.VioletPalette().Shade(500), nui.CyanPalette().Shade(500), f.settings.Theme().Config.Light.Dimmed, nui.PinkPalette().Shade(500)},
		[]float64{2, 8, 9, 21})
	rendertest.ShootThemes(t, f.tester, "overview-connection-en", f.setDark)
	times := first.Metadata.ConnectionTimings
	f.hoverTimeline("TCP", 0, "6 ms", logic.FormatUnixMicrosLocal(times.ConnectStartedAtMicros), logic.FormatUnixMicrosLocal(times.ConnectEndedAtMicros), "+2 ms")
	rendertest.Shoot(t, f.tester, "overview-tooltip-en")
	f.tester.MoveTo(ui.Point{})
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f.tester.SetLocale("zh-Hans")
	f.settle()
	f.lacks("单独计时")
	for _, text := range []string{"上游连接", "DNS 解析", "TCP 连接", "TLS 握手", "建连耗时", "HTTP 总计"} {
		f.has(text)
	}
	rendertest.ShootThemes(t, f.tester, "overview-connection-zh", f.setDark)
	f.setDark(true)
	rendertest.SettleTheme(f.tester)
	f.hoverTimeline("建连耗时", 0, "21 ms", "灰色", logic.FormatUnixMicrosLocal(times.DNSStartedAtMicros), logic.FormatUnixMicrosLocal(times.TLSEndedAtMicros))
	f.hoverTimeline("建连耗时", 190, "TCP 连接", "6 ms", "+2 ms")
	f.checkTimelineRaised("TCP 连接", 190, true)
	f.hoverTimeline("建连耗时", 230, "TCP 连接 → TLS 握手", "1 ms", logic.FormatUnixMicrosLocal(times.ConnectEndedAtMicros), logic.FormatUnixMicrosLocal(times.TLSStartedAtMicros))
	f.checkTimelineRaised("建连耗时", 190, false)
	f.checkTimelineRaised("建连耗时", 230, true)
	f.checkTimelineRaised("TCP 连接", 190, false)
	f.checkTimelineRaised("TLS 握手", 320, false)
	rendertest.Shoot(t, f.tester, "overview-tooltip-gap-zh")
	f.hoverTimeline("建连耗时", 320, "TLS 握手", "12 ms", "+9 ms")
	f.checkTimelineRaised("TLS 握手", 320, true)
	f.hoverTimeline("HTTP 总计", 180, "等待响应", "333 μs", "+123 μs")
	f.checkTimelineRaised("HTTP 总计", 180, true)
	f.checkTimelineRaised("等待响应", 180, true)
	rendertest.Shoot(t, f.tester, "overview-hover-wait-dark")
	f.hoverTimeline("响应", 320, "543 μs", "+456 μs")
	f.checkTimelineRaised("HTTP 总计", 320, true)
	f.checkTimelineRaised("HTTP 总计", 180, false)
	f.checkTimelineRaised("响应", 320, true)
	rendertest.Shoot(t, f.tester, "overview-hover-response-dark")
	f.hoverTimeline("HTTP 总计", 0, "999 μs", logic.FormatUnixMicrosLocal(first.Request.Metrics.StartedAtMicros), logic.FormatUnixMicrosLocal(first.Response.Metrics.EndedAtMicros))
	open(next)
	f.tester.SetLocale("zh-Hans")
	f.settle()
	for _, text := range []string{"已复用", "DNS 解析", "TCP 连接", "TLS 握手", "2 ms", "6 ms", "12 ms", "21 ms", "999 μs"} {
		f.has(text)
	}
	f.lacks("单独计时")
	rendertest.ShootThemes(t, f.tester, "overview-reused-zh", f.setDark)
	for _, dark := range []bool{false, true} {
		f.setDark(dark)
		rendertest.SettleTheme(f.tester)
		tokens := f.settings.Theme().Config.Resolve(dark, ui.Preferences{})
		f.checkTimelineBar("建连耗时", 1, []s.Color{tokens.Dimmed, tokens.Muted, tokens.BorderAccented, tokens.Toned}, []float64{2, 8, 9, 21})
		f.checkTimelineBar("HTTP 总计", 1, []s.Color{tokens.Info, tokens.Warning, tokens.Success}, []float64{123, 456, 999})
	}
	f.hoverTimeline("建连耗时", 0, "21 ms", "TCP 连接 → TLS 握手", "1 ms")
	f.lacks(locales.DetailTimelineSetupHint())
	f.hoverTimeline("建连耗时", 190, "TCP 连接", "6 ms", logic.FormatUnixMicrosLocal(times.ConnectStartedAtMicros))
	f.checkTimelineRaised("TCP 连接", 190, true)
	f.checkTimelineRaised("建连耗时", 190, true)
	rendertest.Shoot(t, f.tester, "overview-reused-tcp-zh")
	f.hoverTimeline("TLS 握手", 320, "12 ms", "+9 ms")
	f.checkTimelineRaised("建连耗时", 320, true)
	if f.tester.HasExactText("时间") {
		t.Fatal("unexpected standalone timing section")
	}
	f.hoverTimeline("已复用", 0, "原始建连信息", "DNS 解析", "2 ms", "6 ms", "12 ms", "21 ms")
	rendertest.Shoot(t, f.tester, "overview-tooltip-reused-zh")
}

func TestTimelineConnectionIncompleteAndZeroDNS(t *testing.T) {
	entry := timelineEntry()
	timelineConnection(entry)
	entry.Type = "http"
	times := entry.Metadata.ConnectionTimings
	times.DNSEndedAtMicros = times.DNSStartedAtMicros
	times.ConnectEndedAtMicros = -1
	times.TLSStartedAtMicros, times.TLSEndedAtMicros = -1, -1
	f := newFixture(t, entry, nil)
	f.has("0 μs")
	f.has(logic.UnknownValue)
	f.has("TCP")
	f.lacks("TLS")
	f.lacks(locales.DetailTimelineSetup())
	f.lacks(locales.DetailTimelineReused())
	f.hoverTimeline("DNS", 0, "0 μs")
	f.hoverTimeline("TCP", 0, logic.FormatUnixMicrosLocal(times.ConnectStartedAtMicros), logic.UnknownValue)
}

func TestRenderOverviewTimelineSetupHint(t *testing.T) {
	entry := timelineEntry()
	timelineConnection(entry)
	times := entry.Metadata.ConnectionTimings
	times.TLSStartedAtMicros = times.ConnectEndedAtMicros
	f := newFixture(t, entry, nil)
	f.settings.ToggleTrafficDetailLayout(nil)
	f.tester.Resize(1050, 840)
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f.tester.SetLocale("zh-Hans")
	f.settle()
	for _, dark := range []bool{false, true} {
		f.setDark(dark)
		rendertest.SettleTheme(f.tester)
		f.hoverTimeline("建连耗时", 0, "21 ms", logic.FormatUnixMicrosLocal(times.TLSEndedAtMicros))
		f.lacks(locales.DetailTimelineSetupHint())
		f.lacks("→")
		if dark {
			rendertest.Shoot(t, f.tester, "overview-tooltip-contiguous-dark")
		} else {
			rendertest.Shoot(t, f.tester, "overview-tooltip-contiguous-light")
		}
		f.tester.MoveTo(ui.Point{})
	}
	// A measured gap can round to zero pixels. Keep the duration without
	// describing a color that is absent from the bar.
	next := timelineEntry()
	timelineConnection(next)
	next.Revision++
	next.Metadata.ConnectionTimings.TLSStartedAtMicros = times.ConnectEndedAtMicros + 1
	f.data.entry = next
	f.data.publish()
	f.settle()
	f.hoverTimeline("建连耗时", 0, "TCP 连接 → TLS 握手", "1 μs")
	f.lacks(locales.DetailTimelineSetupHint())
	visible := timelineEntry()
	timelineConnection(visible)
	visible.Revision = next.Revision + 1
	f.data.entry = visible
	f.data.publish()
	f.settle()
	f.has(locales.DetailTimelineSetupHint())
}

func TestRenderOverviewTimelineNarrowTooltip(t *testing.T) {
	entry := timelineEntry()
	timelineConnection(entry)
	times := entry.Metadata.ConnectionTimings
	times.TLSStartedAtMicros = times.ConnectEndedAtMicros + 125
	f := newFixture(t, entry, nil)
	f.tester.Resize(330, 1500)
	f.setDark(false)
	rendertest.SettleTheme(f.tester)
	keytest.TabTo(t, f.tester, locales.DetailTimeline())
	f.tester.Key(0, ui.KeyTab)
	rendertest.SettleTheme(f.tester)
	f.has(logic.FormatUnixMicrosLocal(times.DNSStartedAtMicros))
	for _, scale := range []float32{1.25, 1.5, 2} {
		f.tester.MoveTo(ui.Point{})
		f.tester.SetScale(scale)
		f.settle()
		// Hit the actual gray pixels, even if only a single pixel was painted.
		bar, ok := f.tester.Find("Setup")
		if !ok {
			t.Fatal("no setup row")
		}
		frame := f.tester.Image()
		gray := f.settings.Theme().Config.Light.Dimmed
		x, y := frame.Bounds().Dx()/3, int(bar.Center().Y*scale)
		for ; x < frame.Bounds().Dx()*2/3; x++ {
			c := frame.RGBAAt(x, y)
			if c.R == gray.R && c.G == gray.G && c.B == gray.B {
				break
			}
		}
		if x >= frame.Bounds().Dx()*2/3 {
			t.Fatalf("no gray interval at scale %g", scale)
		}
		f.hoverTimeline("Setup", (float32(x)+0.5)/scale, "TCP → TLS", "125 μs", logic.FormatUnixMicrosLocal(times.TLSStartedAtMicros))
	}
	f.hoverTimeline("Setup", 0, "125 μs", "21 ms", "Gray")
	rendertest.Shoot(t, f.tester, "overview-tooltip-narrow")
}

func TestTimelineConnectionLiveEarlierRequest(t *testing.T) {
	first, next := timelineEntry(), timelineEntry()
	next.ID++
	timelineConnection(first)
	timelineConnection(next)
	f := newFixture(t, nil, nil)
	f.tester.Close()
	var traffic *store.TrafficStore
	f.tester = rendertest.New(t, func() {
		traffic = store.NewTrafficStore(f.rt, nil, nil, ui.Current())
		traffic.Select(next)
		traffic.SetShowDetailPanel(true)
		f.panel.data = LiveData{Traffic: traffic}
		f.panel.Build(apptheme.Begin(func() nui.AppConfig { return f.settings.Theme().Config }))
	}, 760, 1500)
	t.Cleanup(traffic.Cleanup)
	f.tester.SetLocale("en")
	f.settle()
	f.has("21 ms")
	f.setDark(false)
	rendertest.SettleTheme(f.tester)
	f.checkTimelineBar("Setup", 1, []s.Color{nui.VioletPalette().Shade(500), nui.CyanPalette().Shade(500), f.settings.Theme().Config.Light.Dimmed, nui.PinkPalette().Shade(500)}, []float64{2, 8, 9, 21})
	traffic.AddOrUpdate(first)
	traffic.FlushPending()
	f.settle()
	f.has(locales.DetailTimelineReused())
	f.has("21 ms")
	tokens := f.settings.Theme().Config.Light
	f.checkTimelineBar("Setup", 1, []s.Color{tokens.Dimmed, tokens.Muted, tokens.BorderAccented, tokens.Toned}, []float64{2, 8, 9, 21})
	f.has("999 μs")
}

func TestRenderOverviewTimelineUpstreamWait(t *testing.T) {
	written := timelineEntry()
	written.StatusCode, written.Status, written.Response = 0, "", nil
	f := newFixture(t, written, nil)
	// Missing response data alone does not make a saved record active.
	f.lacks(locales.DetailMetricStatePending())

	traffic := store.NewTrafficStore(f.rt, nil, nil, nil)
	t.Cleanup(traffic.Cleanup)
	sending := timelineEntry()
	sending.StatusCode, sending.Status, sending.Response = 0, "", nil
	sending.Request.Metrics.EndedAtMicros = -1
	sending.Request.Metrics.State = proxyservice.HTTPMessageStatePending
	registered := timelineEntry()
	registered.Revision = 0
	registered.StatusCode, registered.Status, registered.Response = 0, "", nil
	registered.Request.Metrics = &proxyservice.HTTPMessageMetrics{StartedAtMicros: -1, EndedAtMicros: -1, State: proxyservice.HTTPMessageStatePending}
	traffic.Select(registered)
	traffic.SetShowDetailPanel(true)
	f.panel.data = LiveData{Traffic: traffic}
	f.remount(t)
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f.tester.SetLocale("zh-Hans")
	f.tester.Resize(525, 1160)
	f.settle()
	f.lacks(locales.DetailMetricStatePending())
	checkPending := func(label string) {
		t.Helper()
		f.settle()
		phase, found := f.tester.Find(label)
		badge, shown := f.tester.Find(locales.DetailMetricStatePending())
		if !found || !shown || badge.Center().Y < phase.Y || badge.Center().Y > phase.Y+phase.H {
			t.Fatalf("expected pending badge on %q at %v, got %v, texts %v", label, phase, badge, f.tester.Texts())
		}
	}
	traffic.Select(sending)
	checkPending(locales.DetailRequestSize())
	written.Revision++
	traffic.Select(written)
	checkPending(locales.DetailTimelineWait())
	f.has("123 μs")
	f.lacks("333 μs")
	rendertest.Shoot(t, f.tester, "overview-upstream-wait")
	f.hoverTimeline(locales.DetailTimelineWait(), 0, logic.FormatUnixMicrosLocal(written.Request.Metrics.EndedAtMicros), logic.UnknownValue)

	receiving := timelineEntry()
	receiving.Revision = written.Revision + 1
	receiving.StatusCode, receiving.Status = 0, ""
	receiving.Response.Metrics.EndedAtMicros = -1
	receiving.Response.Metrics.State = proxyservice.HTTPMessageStatePending
	traffic.Select(receiving)
	checkPending(locales.DetailResponseSize())
	f.has("333 μs")
	f.lacks("999 μs")
	// The tooltip stays open and follows the first byte without a new hover.
	f.has(logic.FormatUnixMicrosLocal(receiving.Response.Metrics.StartedAtMicros))
}

func TestOverviewTimelineFollowsMetrics(t *testing.T) {
	entry := timelineEntry()
	entry.Response.Metrics.EndedAtMicros = -1
	entry.Response.Metrics.State = proxyservice.HTTPMessageStatePending
	f := newFixture(t, entry, nil)
	f.has(locales.DetailTimeline())
	f.has(locales.DetailMetricStatePending())
	f.has("333 μs")
	f.lacks("999 μs")
	f.tester.Resize(360, 1160)
	f.settle()
	rendertest.Shoot(t, f.tester, "overview-timeline-pending")
	f.data.entry = timelineEntry()
	f.data.entry.Revision++
	f.data.publish()
	f.settle()
	f.lacks(locales.DetailMetricStatePending())
	for _, text := range []string{"123 μs", "333 μs", "543 μs", "999 μs"} {
		f.has(text)
	}
	f.click(locales.DetailTimeline())
	f.lacks("333 μs")
	next := timelineEntry()
	next.ID++
	next.Request.Metrics.EndedAtMicros += 500
	f.data.entry = next
	f.data.publish()
	f.settle()
	f.lacks("623 μs")
	f.click(locales.DetailTimeline())
	f.has("623 μs")
	f.has(locales.DetailTimelineOverlap())
	f.has("167 μs")
	f.lacks(locales.DetailTimelineWait())
	f.has("999 μs")
	f.data.entry = httpEntry()
	f.data.publish()
	f.settle()
	f.lacks(locales.DetailTimeline())
	f.has(locales.DetailLegacyMetricsUnavailable())
}

func TestRenderOverviewTimelineOverlap(t *testing.T) {
	entry := timelineEntry()
	entry.Request.Metrics.EndedAtMicros += 500
	f := newFixture(t, entry, nil)
	f.tester.Resize(1050, 560)
	f.settings.ToggleTrafficDetailLayout(nil)
	f.settle()
	rendertest.ShootThemes(t, f.tester, "overview-timeline-overlap", f.setDark)
	rendertest.SettleTheme(f.tester)
	tokens := f.settings.Theme().Config.Light
	// At the midpoint the upload and response are both active.
	for _, label := range []string{locales.DetailTimelineOverlap(), locales.DetailTimelineHttpTotal()} {
		row, ok := f.tester.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		frame := f.tester.Image()
		x, y := frame.Bounds().Dx()/4, int(row.Center().Y)
		for offset, want := range map[int]s.Color{-2: tokens.Info, 2: tokens.Success} {
			got := frame.RGBAAt(x, y+offset)
			if got.R != want.R || got.G != want.G || got.B != want.B {
				t.Fatalf("%s at (%d,%d) = %v, want %v", label, x, y+offset, got, want)
			}
		}
	}
	f.hoverTimeline(locales.DetailTimelineHttpTotal(), 260, "Overlap", "167 μs", "+456 μs")
	f.checkTimelineRaised(locales.DetailTimelineHttpTotal(), 260, true)
	f.checkTimelineRaised(locales.DetailTimelineOverlap(), 260, true)
	f.checkTimelineRaised(locales.DetailRequestSize(), 260, false)
	f.checkTimelineRaised(locales.DetailResponseSize(), 260, false)
	f.checkTimelineRaised(locales.DetailTimelineHttpTotal(), 190, false)
	f.hoverTimeline(locales.DetailTimelineHttpTotal(), 190, "Request", "623 μs")
	f.checkTimelineRaised(locales.DetailTimelineHttpTotal(), 190, true)
	f.checkTimelineRaised(locales.DetailTimelineHttpTotal(), 260, false)
	f.hoverTimeline(locales.DetailTimelineOverlap(), 260, "167 μs", "+456 μs")
	f.checkTimelineRaised(locales.DetailTimelineHttpTotal(), 260, true)
	f.checkTimelineRaised(locales.DetailTimelineHttpTotal(), 190, false)
}

func TestRenderOverviewTimelineShortRequest(t *testing.T) {
	entry := timelineEntry()
	entry.Response.Metrics.StartedAtMicros += 5_000_000
	entry.Response.Metrics.EndedAtMicros = entry.Response.Metrics.StartedAtMicros
	f := newFixture(t, entry, nil)
	f.tester.Resize(360, 1160)
	f.setDark(false)
	rendertest.SettleTheme(f.tester)
	f.has("0 μs")
	f.has("123 μs")
	rendertest.Shoot(t, f.tester, "overview-timeline-short")
	frame, tokens := f.tester.Image(), f.settings.Theme().Config.Light
	markers := func(label string, want color.RGBA) []int {
		t.Helper()
		row, ok := f.tester.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		y := int(row.Center().Y)
		var columns []int
		for x := range frame.Bounds().Dx() {
			if nearTimelineColor(frame.RGBAAt(x, y), want) {
				columns = append(columns, x)
			}
		}
		return columns
	}
	info := timelineRGBA(tokens.Info)
	request := markers(locales.DetailRequestSize(), info)
	response := markers(locales.DetailResponseSize(), timelineRGBA(tokens.Success))
	summary := markers(locales.DetailTimelineHttpTotal(), info)
	if len(request) != 1 || len(response) != 0 || len(summary) != 0 {
		t.Fatalf("expected one marker pixel only on the request row, got columns request=%v response=%v summary=%v", request, response, summary)
	}
	// The short request is one pixel wide and must still respond to hover.
	x := request[0]
	f.hoverTimeline(locales.DetailRequestSize(), float32(x)+0.5, "123 μs")
	f.checkTimelineRaised(locales.DetailRequestSize(), x, true)
	total, _ := f.tester.Find(locales.DetailTimelineHttpTotal())
	linked := f.tester.Image()
	y := int(total.Center().Y)
	// The summary ticks are drawn outside the clip, at full color.
	if linked.RGBAAt(x, y) != frame.RGBAAt(x, y) || linked.RGBAAt(x, y-6) != info || linked.RGBAAt(x, y+6) != info {
		t.Fatal("short phase should mark its position without shifting the summary")
	}
	f.hoverTimeline(locales.DetailRequestSize(), 180, "123 μs")
	f.hoverTimeline(locales.DetailTimelineWait(), 0, "5000.333 ms")
}

func TestRenderConditionOverview(t *testing.T) {
	entry := timelineEntry()
	f := newFixture(t, entry, nil)
	f.tester.Resize(525, 1050)
	f.settle()
	before, ok := f.tester.Find(locales.DetailMessageSize())
	if !ok {
		t.Fatal("missing Size section")
	}
	next := *entry
	next.NetworkConditions = &proxyservice.NetworkObservation{
		RuleName: "Mobile API",
		Download: proxyservice.ConditionWaits{DelayMicros: 77215, BandwidthMicros: 1234},
	}
	f.data.entry = &next
	f.data.publish()
	f.settle()
	if after, ok := f.tester.Find(locales.DetailMessageSize()); !ok || after.Y != before.Y {
		t.Fatalf("simulation moved Size from %v to %v", before, after)
	}
	check := func(name string) {
		t.Helper()
		f.has(locales.DetailTimeline())
		f.has("999 μs")
		f.has(locales.DetailMessageSize())
		f.lacks(locales.NetworkTitle())
		rendertest.ShootThemes(t, f.tester, name, f.setDark)
	}
	check("overview-conditions")
	f.mountDetailWindow(f.panel, false)
	f.tester.Resize(1080, 1050)
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f.tester.SetLocale("zh-Hans")
	f.settle()
	check("overview-conditions-window")
}

func TestRenderOverviewTimeline(t *testing.T) {
	f := newFixture(t, timelineEntry(), nil)
	f.tester.Resize(525, 1160)
	f.settle()
	f.lacks("Timing")
	timeline, hasTimeline := f.tester.Find(locales.DetailTimeline())
	size, hasSize := f.tester.Find(locales.DetailMessageSize())
	if !hasTimeline || !hasSize || timeline.Y >= size.Y {
		t.Fatalf("expected Timeline before Size, got %v, %v", timeline, size)
	}
	rendertest.ShootThemes(t, f.tester, "overview-timeline-en", f.setDark)
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f.tester.SetLocale("zh-Hans")
	f.settle()
	f.has("时间线")
	f.has("等待响应")
	rendertest.ShootThemes(t, f.tester, "overview-timeline-zh", f.setDark)
	for _, dark := range []bool{false, true} {
		f.setDark(dark)
		rendertest.SettleTheme(f.tester)
		tokens := f.settings.Theme().Config.Resolve(dark, ui.Preferences{})
		phases := []s.Color{tokens.Info, tokens.Warning, tokens.Success}
		for _, scale := range []float32{1, 1.25, 1.5, 2} {
			f.tester.SetScale(scale)
			for _, width := range []float32{319, 525} {
				f.tester.Resize(width, 1160)
				f.settle()
				f.checkTimelineBar(locales.DetailTimelineHttpTotal(), scale, phases, []float64{123, 456, 999})
			}
		}
	}
}

func (f *fixture) checkTimelineBar(label string, scale float32, phases []s.Color, elapsed []float64) {
	f.t.Helper()
	total, ok := f.tester.Find(label)
	if !ok {
		f.t.Fatalf("missing %s row", label)
	}
	frame := f.tester.Image()
	y := int(total.Center().Y * scale)
	x := 0
	for x < frame.Bounds().Dx() && !nearTimelineColor(frame.RGBAAt(x, y), timelineRGBA(phases[0])) {
		x++
	}
	start := x
	ends := make([]int, len(phases))
	for i, phase := range phases {
		before := x
		for x < frame.Bounds().Dx() && nearTimelineColor(frame.RGBAAt(x, y), timelineRGBA(phase)) {
			x++
		}
		if x == before {
			f.t.Fatalf("%s scale=%g: missing or separated phase %d at (%d, %d)", label, scale, i, x, y)
		}
		ends[i] = x - start
	}
	for i, end := range ends {
		if math.Abs(float64(end)-float64(x-start)*elapsed[i]/elapsed[len(elapsed)-1]) > 1 {
			f.t.Fatalf("%s: incorrect phase boundaries %v", label, ends)
		}
	}
}
