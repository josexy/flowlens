package inspect

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

func (f *fixture) mountDetailWindow(main *Panel, history bool) *Window {
	deps := f.panel.deps
	deps.Notifier = &widgets.Notifier{}
	w := NewWindow(f.data, deps, main, f.data.entry, history)
	w.Frame = widgets.WindowFrame{Custom: true, Title: w.Title}
	f.tester.Close()
	f.panel = w.panel
	f.tester = rendertest.New(f.t, w.Build, 1120, 760)
	f.tester.SetLocale("en")
	f.settle()
	return w
}

func TestRenderTrafficDetailWindow(t *testing.T) {
	e := httpEntry()
	e.ID, e.Method, e.Host, e.Path = 8, "POST", "api.example.com", "/v1/orders"
	e.URL = "https://api.example.com/v1/orders"
	e.StatusCode, e.Status = 201, "201 Created"
	e.Request.HeaderFields = []logic.HeaderField{
		{Name: ":method", Value: "POST"}, {Name: ":scheme", Value: "https"}, {Name: ":authority", Value: e.Host},
		{Name: ":path", Value: e.Path}, {Name: "accept", Value: "application/json"}, {Name: "content-type", Value: "application/json"},
		{Name: "origin", Value: "https://shop.example.com"}, {Name: "referer", Value: "https://shop.example.com/checkout"}, {Name: "content-length", Value: "100"},
	}
	e.Request.Metrics = &proxyservice.HTTPMessageMetrics{StartedAtMicros: 100, EndedAtMicros: 4100, HeaderSize: 250, BodySize: 100}
	e.Response.Metrics = &proxyservice.HTTPMessageMetrics{StartedAtMicros: 120100, EndedAtMicros: 128100, HeaderSize: 210, BodySize: 282}
	e.Response.HeaderFields = []logic.HeaderField{{Name: ":status", Value: "201"}, {Name: "content-type", Value: "application/json"}, {Name: "cache-control", Value: "no-store"}, {Name: "content-length", Value: "282"}}
	f := newFixture(t, e, &proxyservice.TrafficBodyView{ResponseBody: `{"order_id":"ORD-1042","status":"confirmed","summary":{"items":2,"subtotal":36,"shipping":5,"total":41,"currency":"USD"},"delivery":"express"}`})
	main := f.panel
	f.click(locales.DetailRequestHeaders() + "(9)")
	f.panel.responseTab = tabResponseBody
	f.data.publish()
	f.settle()
	f.click(locales.DetailFormatted())
	w := f.mountDetailWindow(main, false)
	if w.panel.requestTab != tabRequestHeaders || w.panel.responseTab != tabResponseBody || w.panel.responseBody.Active() != logic.BodyTabFormatted {
		t.Fatalf("main %s/%s/%s window %s/%s/%s", main.requestTab, main.responseTab, main.responseBody.Active(), w.panel.requestTab, w.panel.responseTab, w.panel.responseBody.Active())
	}
	if _, ok := f.tester.AccessNamed(locales.DetailClosePanel()); ok {
		t.Fatal("redundant close")
	}
	f.has("128 ms")
	f.has("842 B")
	f.has(e.URL)
	f.tester.SetLocale("zh-Hans")
	f.settle()
	rendertest.ShootThemes(t, f.tester, "traffic-detail-window", f.setDark)
	f.tester.SetLocale("en")
	f.settle()
	f.click(locales.DetailWindowStack())
	f.tester.Resize(760, 520)
	f.settle()
	if !w.panel.window.stacked.Peek() {
		t.Fatal("layout did not toggle")
	}
	rendertest.ShootThemes(t, f.tester, "traffic-detail-window-stacked", f.setDark)
	f.click(locales.DetailOverview())
	if main.requestTab != tabRequestHeaders || f.settings.SavingTrafficDetailConfig {
		t.Fatal("window changed another inspector")
	}
	f.data.entry = nil
	f.data.body = nil
	f.data.publish()
	w.Release()
	f.settle()
	f.has(locales.DetailWindowExpired())
	f.lacks(e.URL)
	f.lacks("ORD-1042")
}

func TestRenderTrafficDetailWindowWebSocket(t *testing.T) {
	e := httpEntry()
	e.ID, e.Type, e.Host, e.Path = 154, "wss", "stream.example.com:7826", "/sub"
	e.URL, e.StatusCode, e.Status = "wss://"+e.Host+e.Path, 101, "101 Switching Protocols"
	e.Request.Proto, e.Response.Proto = "HTTP/1.1", "HTTP/1.1"
	e.Request.HeaderFields = []logic.HeaderField{{Name: "Host", Value: e.Host}, {Name: "Upgrade", Value: "websocket"}, {Name: "Connection", Value: "Upgrade"}}
	e.Response.HeaderFields = []logic.HeaderField{{Name: "Connection", Value: "Upgrade"}, {Name: "Upgrade", Value: "websocket"}}
	start := time.Date(2026, 12, 16, 16, 46, 43, 940000000, time.Local)
	e.Metadata = &proxyservice.Metadata{
		LocalSourceAddr: "127.0.0.1:61072", LocalDestinationAddr: "127.0.0.1:8085",
		RemoteSourceAddr: "192.0.2.1:49753", RemoteDestinationAddr: "192.0.2.2:7826",
		LocalConnectionEstablishedAt: start, RemoteConnectionEstablishedAt: start.Add(35 * time.Millisecond),
		RequestProcessedAt: start.Add(45 * time.Millisecond), SSLHandshakeCompletedAt: start.Add(40 * time.Millisecond),
	}
	e.Request.Metrics = &proxyservice.HTTPMessageMetrics{StartedAtMicros: 1000, EndedAtMicros: 2000, HeaderSize: 1701, State: proxyservice.HTTPMessageStateCompleted}
	e.Response.Metrics = &proxyservice.HTTPMessageMetrics{StartedAtMicros: 32000, EndedAtMicros: 33000, HeaderSize: 255, State: proxyservice.HTTPMessageStateCompleted}
	body := &proxyservice.TrafficBodyView{}
	for i, n := range []int{136, 97, 157, 93} {
		direction := "send"
		if i%2 == 1 {
			direction = "receive"
		}
		body.WebSocketMessages = append(body.WebSocketMessages, &proxyservice.WebSocketMessage{Direction: direction, MsgType: "binary", DataSize: n, Data: strings.Repeat("x", n)})
	}
	f := newFixture(t, e, body)
	f.settings.BeginEdit()
	f.settings.Draft.CommonConfig.ThemePrimaryColor = "emerald"
	f.settings.Draft.CommonConfig.ThemeNeutralColor = "zinc"
	f.settings.PreviewDraftAppearance()
	f.tester.Resize(540, 704)
	f.tester.SetLocale("zh-Hans")
	f.settle()
	rendertest.ShootThemes(t, f.tester, "traffic-panel-websocket-zh", f.setDark)
	f.checkWebSocketSurfaces(t)

	f.mountDetailWindow(nil, true)
	f.tester.Resize(924, 620)
	f.tester.SetLocale("zh-Hans")
	f.settle()
	rendertest.ShootThemes(t, f.tester, "traffic-detail-websocket-zh", f.setDark)
	f.checkWebSocketSurfaces(t)
}

func (f *fixture) checkWebSocketSurfaces(t *testing.T) {
	t.Helper()
	for _, dark := range []bool{true, false} {
		f.setDark(dark)
		rendertest.SettleTheme(f.tester)
		config := f.settings.Theme().Config
		tokens := config.Light
		if dark {
			tokens = config.Dark
		}
		strip, ok := f.tester.Find("tab-strip")
		if !ok {
			t.Fatal("missing tab strip")
		}
		// Check the page padding, clear of text and borders, in both modes.
		img := f.tester.Image()
		check := func(name string, x, y int, want s.Color) {
			t.Helper()
			got := img.RGBAAt(x, y)
			if got.R != want.R || got.G != want.G || got.B != want.B {
				t.Errorf("%s (dark=%v): got %v, want %v", name, dark, got, want)
			}
		}
		if f.panel.window != nil {
			check("title bar", 3, 10, tokens.Background)
			check("address margin", 3, int(strip.Y)-10, tokens.MutedBackground)
			check("address field", img.Bounds().Max.X/2, int(strip.Y)-20, tokens.Background)
		}
		check("tabs", 3, int(strip.Center().Y), tokens.MutedBackground)
		check("overview", 3, int(strip.Y+strip.H)+10, tokens.MutedBackground)
		check("message list", img.Bounds().Max.X-20, img.Bounds().Max.Y-20, tokens.Background)
	}
	if f.panel.responseTab != tabWebSocket || len(f.panel.messages.source) != 4 {
		t.Fatal("appearance change lost stream")
	}
}

func TestDetailWindowInitialViews(t *testing.T) {
	for _, tc := range []struct{ name, request, response string }{
		{"http", tabOverview, tabResponseHeaders}, {"sse", tabOverview, tabResponseBody}, {"ws", tabOverview, tabWebSocket},
		{"grpc", tabRequestBody, tabResponseBody}, {"error", tabOverview, tabResponseError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := httpEntry()
			switch tc.name {
			case "sse":
				e.Response.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: "text/event-stream"}}
			case "ws":
				e.Type = "wss"
			case "grpc":
				e.Method = "POST"
				e.Request.HeaderFields = []logic.HeaderField{{Name: "content-type", Value: "application/grpc"}}
			case "error":
				e.Error = &proxyservice.TrafficError{Error: "failed"}
			}
			f := newFixture(t, e, &proxyservice.TrafficBodyView{})
			w := f.mountDetailWindow(nil, true)
			if w.panel.requestTab != tc.request || w.panel.responseTab != tc.response {
				t.Fatal(w.panel.requestTab, w.panel.responseTab)
			}
		})
	}
}

func TestDetailWindowWaitingAndFullAddress(t *testing.T) {
	e := httpEntry()
	e.StatusCode, e.Status, e.Response = 0, "", nil
	e.URL += strings.Repeat("abcd", 400)
	f := newFixture(t, e, nil)
	w := f.mountDetailWindow(nil, false)
	f.has(locales.DetailRawHttpWaiting())
	f.click(locales.ToolbarCopyAddress())
	if f.tester.Clipboard() != e.URL {
		t.Fatal("copied the preview")
	}
	next := *e
	next.Revision++
	next.StatusCode = 200
	next.Response = &proxyservice.HTTPMessage{Proto: "HTTP/2.0", HeaderFields: []logic.HeaderField{{Name: "Content-Type", Value: "text/event-stream"}}}
	f.data.entry = &next
	f.data.body = &proxyservice.TrafficBodyView{ResponseBody: "data: latest\n\n"}
	f.data.publish()
	f.settle()
	if w.panel.responseTab != tabResponseBody || w.panel.responseBody.Active() != logic.BodyTabSSE {
		t.Fatal("did not follow the arriving stream")
	}
	f.has("latest")
}
