package inspect

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	apptheme "github.com/josexy/flowlens/internal/desktop/theme"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// beginRetainedSwitch mirrors HistoryTraffic.Select: it retains the shown
// view, including whether its body was loading, and cancels that read.
func beginRetainedSwitch(f *fixture, next *logic.TrafficEntry) {
	f.data.retained = &store.DetailSnapshot{Entry: f.data.entry, Body: f.data.body, Version: f.data.version, Loading: f.data.loading}
	f.data.release = f.panel.Release
	f.data.entry, f.data.body, f.data.pending, f.data.loading = nil, nil, next, false
	f.data.publish()
	f.tester.Frame()
}

func TestRenderHistoryRetainedTransition(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			for _, layout := range []settingservice.TrafficDetailLayout{settingservice.TrafficDetailLayoutHorizontal, settingservice.TrafficDetailLayoutVertical} {
				name := fmt.Sprintf("history-retained-%s-%t-%s", language, dark, layout)
				t.Run(name, func(t *testing.T) {
					f := newFixture(t, httpEntry(), &proxyservice.TrafficBodyView{ResponseBody: "old body"})
					i18n.SetLocaleFunc(func() string { return language })
					f.tester.SetLocale(language)
					f.tester.Resize(1200, 640)
					if f.settings.TrafficDetailLayout() != layout {
						f.settings.ToggleTrafficDetailLayout(nil)
					}
					f.setDark(dark)
					closed := false
					f.panel.OnClose = func() { closed = true }
					f.data.publish()
					rendertest.SettleTheme(f.tester)
					before := f.tester.Image()
					texts := f.tester.Texts()
					next := httpEntry()
					next.ID, next.StatusCode, next.Status = 200, 201, "201 Created"
					beginRetainedSwitch(f, next)
					if !slices.Equal(texts, f.tester.Texts()) {
						t.Fatal("pending selection replaced content, counts, or response chips")
					}
					if !bytes.Equal(before.Pix, f.tester.Image().Pix) {
						t.Fatal("pending selection changed the retained view's appearance")
					}
					assertLoadingIndicator(t, f, false)
					for _, label := range []string{locales.DetailOverview(), countLabel(locales.DetailResponseHeaders(), len(f.data.retained.Entry.Response.HeaderFields)), locales.DetailCopyResponseHeadersText()} {
						info, ok := f.tester.AccessNamed(label)
						if !ok || !info.Disabled {
							t.Fatalf("retained control %q is actionable: %+v", label, info)
						}
					}
					if info, ok := f.tester.AccessNamed(locales.DetailClosePanel()); !ok || info.Disabled {
						t.Fatal("retained view disabled close")
					}
					rendertest.Shoot(t, f.tester, name+"-pending")
					f.click(locales.DetailCopyResponseHeadersText())
					f.click(locales.DetailRequestBody())
					f.tester.Key(ui.Ctrl, ui.KeyC)
					if f.tester.Clipboard() != "" || f.panel.requestTab != tabOverview {
						t.Fatal("retained view accepted content input")
					}
					f.data.pending, f.data.entry = nil, next
					f.data.publish()
					f.tester.Frame()
					if f.panel.entryID != next.ID || f.data.retained != nil || f.panel.retained != nil {
						t.Fatal("ready metadata did not immediately replace the old view")
					}
					assertLoadingIndicator(t, f, false)
					f.has("201")
					rendertest.Shoot(t, f.tester, name+"-ready")
					beginRetainedSwitch(f, httpEntry())
					f.click(locales.DetailClosePanel())
					if !closed {
						t.Fatal("retained close action did not run")
					}
				})
			}
		}
	}
}

func TestHistoryTransitionWaitsForRequiredBody(t *testing.T) {
	for _, tab := range []string{tabResponseHeaders, tabRequestRaw, tabRequestBody, tabResponseRaw, tabResponseBody, tabWebSocket} {
		t.Run(tab, func(t *testing.T) {
			old, next := httpEntry(), httpEntry()
			next.ID = 200
			if tab == tabWebSocket {
				old.Type, next.Type = "wss", "wss"
			}
			body := &proxyservice.TrafficBodyView{RequestBody: "old request", ResponseBody: "old response"}
			f := newFixture(t, old, body)
			if tab == tabRequestBody || tab == tabRequestRaw {
				f.panel.requestTab = tab
			} else {
				f.panel.responseTab = tab
			}
			f.data.publish()
			f.settle()
			before := f.tester.Texts()
			beginRetainedSwitch(f, next)
			requested := false
			f.data.request = func() { requested, f.data.loading = true, true }
			f.data.pending, f.data.entry = nil, next
			f.data.publish()
			f.tester.Advance(60 * time.Millisecond)
			f.tester.Frame()
			if requested != (tab != tabResponseHeaders) {
				t.Fatal("body demand does not match the incoming tabs")
			}
			if requested {
				if f.data.retained == nil || !slices.Equal(before, f.tester.Texts()) {
					t.Fatal("metadata completion flashed an incomplete body view")
				}
				f.data.request = nil
				f.data.loading = false
				f.data.body = &proxyservice.TrafficBodyView{RequestBody: "new request", ResponseBody: "new response"}
				f.data.publish()
				f.tester.Advance(40 * time.Millisecond)
				f.tester.Frame()
			}
			if f.data.retained != nil || f.panel.entryID != next.ID {
				t.Fatal("ready panes did not commit the new detail")
			}
			assertLoadingIndicator(t, f, false)
			if tab == tabResponseBody && f.panel.responseBody.content.Body != "new response" {
				t.Fatal("new body was not displayed on the completion frame")
			}
			if tab == tabRequestRaw && f.panel.requestRaw.text != requestRawText(next, f.data.body) {
				t.Fatal("Raw mixed metadata and body from different selections")
			}
		})
	}
}

func TestTransitionWaitsForBothVisibleRepresentations(t *testing.T) {
	var pngBody bytes.Buffer
	if err := png.Encode(&pngBody, image.NewGray(image.Rect(0, 0, 36, 18))); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"image", "broken", "sse", "timeout", "superseded", "close"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, httpEntry(), &proxyservice.TrafficBodyView{RequestBody: "old request", ResponseBody: "old response"})
			f.panel.requestTab, f.panel.responseTab = tabRequestBody, tabResponseBody
			f.data.publish()
			f.settle()
			next := httpEntry()
			next.ID = 2
			next.Request.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: logic.FormURLEncodedType}}
			next.Response.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: "image/png"}}
			body := &proxyservice.TrafficBodyView{RequestBody: "new=field&long=" + strings.Repeat("x", asyncParseThreshold), ResponseBody: pngBody.String(), ResponseBodyBinary: true}
			switch mode {
			case "broken":
				body.ResponseBody = "bad image"
			case "sse":
				next.Response.HeaderFields[0].Value = "text/event-stream"
				body.ResponseBodyBinary = false
				body.ResponseBody = "data: first\n\ndata: " + strings.Repeat("x", asyncParseThreshold) + "\n\n"
			}
			beginRetainedSwitch(f, next)
			f.data.entry, f.data.pending, f.data.body = next, nil, body
			f.data.publish()
			f.tester.Frame()
			f.rt.Jobs.Wait() // Completed results are still queued.
			pending := f.panel.preparing.Peek()
			if pending.request == nil || pending.response == nil || !pending.busy() || f.data.retained == nil ||
				f.panel.requestBody.raw.Text() != "old request" || f.panel.responseBody.raw.Text() != "old response" {
				t.Fatal("the payload read exposed unprepared panes")
			}
			assertLoadingIndicator(t, f, false)
			switch mode {
			case "timeout":
				f.tester.Advance(loadingIndicatorDelay)
				f.data.ReleaseRetainedDetail()
				f.tester.Frame()
				assertPanelPayloadsReleased(t, f.panel)
				assertLoadingIndicator(t, f, true)
			case "sse":
				body.ResponseBody += "data: last\n\n"
				f.data.publish()
				f.tester.Frame()
			case "superseded", "close":
				f.data.entry, f.data.body = nil, nil
				if mode == "superseded" {
					f.data.pending = &logic.TrafficEntry{ID: 3}
				} else {
					f.data.ReleaseRetainedDetail()
				}
				f.data.publish()
				f.settle()
				if pending.request.form.result != nil || pending.response.image.image.bitmap != nil || f.panel.preparing.Peek() != (preparedPanes{}) {
					t.Fatal("obsolete work repopulated the detail")
				}
				return
			}
			f.window.Drain()
			f.tester.Frame()
			if f.data.retained != nil || f.panel.requestBody != pending.request || f.panel.responseBody != pending.response || pending.busy() {
				t.Fatal("the first ready frame did not adopt the prepared views")
			}
			assertLoadingIndicator(t, f, false)
			f.has("field")
			switch mode {
			case "broken":
				f.has(locales.DetailImageFormatUnsupported())
			case "sse":
				f.has("last")
			default:
				f.imageRects()
			}
		})
	}
}

func TestDetailSwitchReusesEditorsAndDropsHiddenPayloads(t *testing.T) {
	f := newFixture(t, httpEntry(), &proxyservice.TrafficBodyView{RequestBody: "request", ResponseBody: "identical"})
	p := f.panel
	p.requestTab, p.responseTab = tabRequestRaw, tabResponseBody
	f.data.publish()
	f.settle()
	p.requestBody.set(BodyContent{Identity: 1, Body: "hidden"})
	p.responseRaw.set("old raw")
	p.messages.SetMessages([]logic.WebSocketDisplayMessage{{Data: "hidden"}})
	old := p.responseBody.raw.State().Buffer
	p.responseBody.raw.State().Select(0, 3)
	raw, viewer := p.requestRaw, p.responseBody
	next := httpEntry()
	next.ID, next.URL = 2, "https://second.test/two"
	beginRetainedSwitch(f, next)
	f.data.entry, f.data.pending = next, nil
	f.data.body = &proxyservice.TrafficBodyView{RequestBody: "new request", ResponseBody: "identical"}
	f.data.publish()
	f.tester.Frame()
	if p.requestRaw != raw || p.responseBody != viewer || raw.view.Text() != strings.ReplaceAll(requestRawText(next, f.data.body), "\r\n", "\n") ||
		viewer.raw.State().Buffer == old || viewer.raw.State().SelectedText() != "" || viewer.raw.Text() != "identical" {
		t.Fatal("view identity, document replacement or selection reset failed")
	}
	if viewerHoldsPayload(p.requestBody) || p.responseRaw.view.Text() != "" || len(p.messages.source) != 0 {
		t.Fatal("hidden panes retained the previous record")
	}
}

func TestSwitchDuringInitialParseKeepsLoadingWithoutRestart(t *testing.T) {
	old := httpEntry()
	old.Response.HeaderFields = []logic.HeaderField{{Name: "Content-Type", Value: "text/event-stream"}}
	f := newFixture(t, old, nil)
	f.panel.responseTab = tabResponseBody
	f.data.loading = true
	f.data.publish()
	f.tester.Advance(loadingIndicatorDelay)
	f.data.loading = false
	f.data.body = &proxyservice.TrafficBodyView{ResponseBody: "data: " + strings.Repeat("x", asyncParseThreshold) + "\n\n"}
	f.data.publish()
	f.tester.Frame()
	f.rt.Jobs.Wait()
	pending := f.panel.preparing.Peek().response
	if pending == nil || !pending.sse.parsing {
		t.Fatal("no pending initial parse")
	}
	next := httpEntry()
	next.ID++
	beginRetainedSwitch(f, next)
	f.settle()
	assertLoadingIndicator(t, f, true)
	if len(pending.sse.events) != 0 || viewerHoldsPayload(f.panel.responseBody) || f.panel.preparing.Peek().response != nil {
		t.Fatal("retaining the loading pane restarted or accepted an obsolete parse")
	}
	f.data.entry, f.data.pending = next, nil
	f.data.body = &proxyservice.TrafficBodyView{ResponseBody: "new content"}
	f.data.publish()
	f.tester.Frame()
	assertLoadingIndicator(t, f, false)
	if f.panel.responseBody.raw.Text() != "new content" {
		t.Fatal("the new document did not replace the loading pane")
	}
}

func TestRetainedStreamReplacesRowsWithTheSameSequence(t *testing.T) {
	f := sseFixture(t, "data: old event\n\n")
	f.has("old event")
	next := *f.data.entry
	next.ID++
	beginRetainedSwitch(f, &next)
	f.data.entry, f.data.pending = &next, nil
	f.data.body = &proxyservice.TrafficBodyView{ResponseBody: "data: new event\n\n"}
	f.data.publish()
	f.tester.Frame()
	f.has("new event")
	f.lacks("old event")
}

func TestHistoryTransitionTimeoutKeepsLoadingDeadline(t *testing.T) {
	for _, bodyPending := range []bool{false, true} {
		t.Run(fmt.Sprintf("body=%t", bodyPending), func(t *testing.T) {
			f := newFixture(t, httpEntry(), &proxyservice.TrafficBodyView{ResponseBody: "old body"})
			f.panel.responseTab = tabResponseBody
			f.data.publish()
			f.settle()
			next := httpEntry()
			next.ID = 200
			beginRetainedSwitch(f, next)
			f.tester.Advance(100 * time.Millisecond)
			if bodyPending {
				f.data.pending, f.data.entry, f.data.loading = nil, next, true
			} else {
				// Further selections cannot extend retention of the original view.
				f.data.pending = &logic.TrafficEntry{ID: 201, Type: "https"}
			}
			f.data.publish()
			f.tester.Frame()
			if !bodyPending {
				// A later arrow can move the target without publishing a new
				// view while the original deadline continues to run.
				f.data.pending = &logic.TrafficEntry{ID: 202, Type: "https"}
			}
			f.tester.Advance(loadingIndicatorDelay - 100*time.Millisecond)
			// Store tests verify the deadline fires even without a panel frame.
			f.data.ReleaseRetainedDetail()
			assertPanelPayloadsReleased(t, f.panel)
			f.tester.Frame()
			assertLoadingIndicator(t, f, true)
			f.data.pending, f.data.loading = nil, false
			f.panel.Release()
			f.data.publish()
			f.tester.Advance(loadingIndicatorDelay)
			assertLoadingIndicator(t, f, false)
		})
	}
}

func TestRetainedTCPContentIsDisabledAndClosable(t *testing.T) {
	entry := &logic.TrafficEntry{ID: 1, Type: "tcp", Host: "old.test", URL: "old.test:443"}
	f := newFixture(t, entry, nil)
	closed := false
	f.panel.OnClose = func() { closed = true }
	f.data.publish()
	f.settle()
	before := f.tester.Texts()
	beginRetainedSwitch(f, &logic.TrafficEntry{ID: 2, Type: "https"})
	if !slices.Equal(before, f.tester.Texts()) {
		t.Fatal("TCP transition cleared the previous content")
	}
	if info, ok := f.tester.AccessNamed(logic.TrafficTarget(entry)); !ok || !info.Disabled {
		t.Fatalf("retained TCP value remains selectable: %+v found=%t texts=%v", info, ok, f.tester.Texts())
	}
	f.click(locales.DetailClosePanel())
	if !closed {
		t.Fatal("retained TCP lost its close action")
	}
}

func TestRetainedCookiePopoverCannotCopy(t *testing.T) {
	f := cookieFixture(t, "sid=old-value; Path=/")
	f.openAttributes("sid", "1")
	raw, _ := f.tester.Find(locales.DetailCookieRawHeader())
	head, _ := f.tester.Find(locales.DetailCookieAttributeCount("1"))
	next := httpEntry()
	next.ID = 200
	beginRetainedSwitch(f, next)
	f.tester.ClickAt(ui.Point{X: head.X + head.W - 12, Y: raw.Y + raw.H/2})
	f.tester.Frame()
	if f.tester.Clipboard() != "" {
		t.Fatal("an existing popover copied stale content during replacement")
	}
}

func TestRetainedBodyBlocksKeyboardCopy(t *testing.T) {
	f := newFixture(t, httpEntry(), &proxyservice.TrafficBodyView{ResponseBody: "previous selected text"})
	f.panel.OnClose = func() {}
	f.panel.responseTab = tabResponseBody
	f.data.publish()
	f.settle()
	editor, ok := f.tester.AccessByRole(ui.RoleTextField, "")
	if !ok || editor.Value != "previous selected text" {
		t.Fatalf("body editor missing: %+v", editor)
	}
	f.tester.ClickAt(ui.Point{X: editor.Bounds.X + 30, Y: editor.Bounds.Y + 10})
	f.tester.Key(ui.Ctrl, ui.KeyA)
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.SetClipboard("unchanged")
	next := httpEntry()
	next.ID = 200
	beginRetainedSwitch(f, next)
	editor, ok = f.tester.AccessByRole(ui.RoleTextField, "")
	if !ok || !editor.Disabled || editor.Focused {
		t.Fatalf("retained editor still accepts input: %+v", editor)
	}
	f.tester.Key(ui.Ctrl, ui.KeyC)
	f.tester.Key(ui.Cmd, ui.KeyC)
	if f.tester.Clipboard() != "unchanged" {
		t.Fatal("keyboard copied the previous row's body during replacement")
	}
}

func TestRetainedViewKeepsPendingBodyLoading(t *testing.T) {
	for _, tab := range []string{tabRequestRaw, tabResponseBody, tabResponseRaw, tabWebSocket} {
		for _, shown := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/spinner=%t", tab, shown), func(t *testing.T) {
				old, next := httpEntry(), httpEntry()
				next.ID = 200
				if tab == tabWebSocket {
					old.Type, next.Type = "wss", "wss"
				}
				f := newFixture(t, old, nil)
				if tab == tabRequestRaw {
					f.panel.requestTab = tab
				} else {
					f.panel.responseTab = tab
				}
				f.tester.SetReduceMotion(true)
				f.data.loading = true
				f.data.publish()
				f.settle()
				if shown {
					f.tester.Advance(loadingIndicatorDelay)
					f.tester.Frame()
				}
				assertLoadingIndicator(t, f, shown)
				before, texts := f.tester.Image(), f.tester.Texts()
				beginRetainedSwitch(f, next)
				// An unread body is not an empty one, and its wait keeps its deadline.
				if !slices.Equal(texts, f.tester.Texts()) || !bytes.Equal(before.Pix, f.tester.Image().Pix) {
					t.Fatalf("retained pending body changed the previous view: %v", f.tester.Texts())
				}
				if slices.Contains(f.tester.Texts(), locales.DetailBodyEmpty()) {
					t.Fatal("retained view called a loading body empty")
				}
				assertLoadingIndicator(t, f, shown)
				f.data.pending, f.data.entry = nil, next
				f.data.body = &proxyservice.TrafficBodyView{RequestBody: "new request", ResponseBody: "new response"}
				f.data.publish()
				f.tester.Frame()
				if f.data.retained != nil || f.panel.entryID != next.ID {
					t.Fatal("ready detail did not replace the retained view")
				}
			})
		}
	}
}

func TestLoadingHistoryDetailRemainsClosable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		f := newFixture(t, nil, nil)
		f.setDark(dark)
		f.data.loading = true
		closed := false
		f.panel.OnClose = func() { closed = true }
		f.data.publish()
		f.settle()
		f.click(locales.DetailClosePanel())
		if !closed {
			t.Fatal("loading detail lost its close action")
		}
	}
}

func TestRenderHistoryLoadingTransitions(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			for _, layout := range []settingservice.TrafficDetailLayout{settingservice.TrafficDetailLayoutHorizontal, settingservice.TrafficDetailLayoutVertical} {
				name := fmt.Sprintf("history-loading-%s-%t-%s", language, dark, layout)
				t.Run(name, func(t *testing.T) {
					f := newFixture(t, httpEntry(), &proxyservice.TrafficBodyView{ResponseBody: "old body"})
					i18n.SetLocaleFunc(func() string { return language })
					if f.settings.TrafficDetailLayout() != layout {
						f.settings.ToggleTrafficDetailLayout(nil)
					}
					f.tester.Close()
					f.tester = rendertest.New(t, func() {
						palette := apptheme.Begin(func() nui.AppConfig { return f.settings.Theme().Config })
						f.panel.Build(palette)
					}, 1200, 640)
					f.tester.SetLocale(language)
					f.setDark(dark)
					rendertest.SettleTheme(f.tester)
					closed := false
					f.panel.OnClose = func() { closed = true }
					f.data.publish()
					f.tester.Frame()
					before, ok := f.tester.AccessByRole(ui.RoleSplitter, "")
					if !ok {
						t.Fatal("detail splitter missing")
					}
					f.panel.responseRaw.set("obsolete raw payload")
					f.panel.Release()
					f.data.entry, f.data.body = nil, nil
					f.data.pending = &logic.TrafficEntry{ID: 200, Type: "https"}
					f.data.publish()
					f.tester.Frame()
					assertPanelPayloadsReleased(t, f.panel)
					after, ok := f.tester.AccessByRole(ui.RoleSplitter, "")
					if !ok || after.Bounds != before.Bounds {
						t.Fatalf("pending splitter changed: before=%v after=%v", before.Bounds, after.Bounds)
					}
					for _, label := range []string{locales.DetailOverview(), locales.DetailRequestHeaders(), locales.DetailResponseHeaders()} {
						info, ok := f.tester.AccessByRole(ui.RoleTab, label)
						if !ok || !info.Disabled {
							t.Fatalf("pending tab %s is missing or enabled: %+v", label, info)
						}
					}
					if info, ok := f.tester.AccessNamed(locales.DetailClosePanel()); !ok || info.Disabled {
						t.Fatal("pending close is unavailable")
					}
					// The mount frame and Advance each consume 16 ms. Stop a
					// single frame short, then hit the 180 ms deadline exactly.
					f.tester.Advance(loadingIndicatorDelay - 3*16*time.Millisecond)
					assertLoadingIndicator(t, f, false)
					rendertest.Shoot(t, f.tester, name+"-fast")
					f.tester.Frame()
					assertLoadingIndicator(t, f, true)
					rendertest.Shoot(t, f.tester, name+"-slow")
					// A different pending row receives a fresh deadline even if no
					// complete entry was shown between the two selections.
					f.data.pending = &logic.TrafficEntry{ID: 201, Type: "https"}
					f.data.publish()
					f.tester.Frame()
					assertLoadingIndicator(t, f, false)
					f.data.pending = nil
					f.data.entry = httpEntry()
					f.data.entry.ID = 201
					f.data.publish()
					f.tester.Frame()
					assertLoadingIndicator(t, f, false)
					f.has(locales.DetailOverview())
					rendertest.Shoot(t, f.tester, name+"-ready")
					// A queued redraw after completion must not reintroduce loading.
					f.tester.Advance(loadingIndicatorDelay)
					assertLoadingIndicator(t, f, false)
					f.panel.Release()
					f.data.entry = nil
					f.data.pending = &logic.TrafficEntry{ID: 202, Type: "https"}
					f.data.publish()
					f.tester.Frame()
					f.click(locales.DetailClosePanel())
					if !closed {
						t.Fatal("pending close did not run")
					}
					f.panel.Release()
					f.data.pending = nil
					f.data.publish()
					f.tester.Advance(loadingIndicatorDelay)
					f.tester.Frame()
					assertLoadingIndicator(t, f, false)
				})
			}
		}
	}
}

func TestDeferredBodiesLoadOnlyForDependentPanes(t *testing.T) {
	for _, tab := range []string{tabResponseHeaders, tabResponseRaw, tabResponseBody, tabWebSocket, tabRequestRaw, tabRequestBody} {
		t.Run(tab, func(t *testing.T) {
			entry := httpEntry()
			if tab == tabWebSocket {
				entry.Type = "wss"
			}
			f := newFixture(t, entry, nil)
			requested := false
			f.data.request = func() {
				if !requested {
					requested, f.data.loading = true, true
				}
			}
			if tab == tabRequestRaw || tab == tabRequestBody {
				f.panel.requestTab = tab
			} else {
				f.panel.responseTab = tab
			}
			f.data.publish()
			f.tester.Frame()
			if requested != (tab != tabResponseHeaders) {
				t.Fatalf("unexpected demand from %s", tab)
			}
			if !requested {
				return
			}
			assertLoadingIndicator(t, f, false)
			if tab == tabResponseRaw || tab == tabRequestRaw {
				if info, ok := f.tester.AccessNamed(locales.DetailCopyRawHttp()); !ok || !info.Disabled {
					t.Fatal("incomplete Raw copy is enabled")
				}
			}
			f.tester.Advance(loadingIndicatorDelay)
			assertLoadingIndicator(t, f, true)
			f.data.loading = false
			f.data.body = &proxyservice.TrafficBodyView{RequestBody: "request complete", ResponseBody: "response complete"}
			f.data.publish()
			f.tester.Frame()
			assertLoadingIndicator(t, f, false)
			if tab == tabResponseRaw || tab == tabRequestRaw {
				if info, ok := f.tester.AccessNamed(locales.DetailCopyRawHttp()); !ok || info.Disabled {
					t.Fatal("complete Raw copy remains disabled")
				}
			}
		})
	}
}

func assertLoadingIndicator(t *testing.T, f *fixture, want bool) {
	t.Helper()
	_, got := f.tester.AccessByRole(ui.RoleStatus, locales.AppLoading())
	if got != want {
		t.Fatalf("loading indicator=%t, want %t", got, want)
	}
}

func TestDeferredBodyCompletesBeforeLoadingIndicator(t *testing.T) {
	f := newFixture(t, httpEntry(), nil)
	f.panel.responseTab = tabResponseBody
	f.data.loading = true
	f.data.publish()
	f.tester.Frame()
	f.tester.Advance(70 * time.Millisecond)
	assertLoadingIndicator(t, f, false)
	f.data.body = &proxyservice.TrafficBodyView{ResponseBody: "ready"}
	f.data.loading = false
	f.data.publish()
	f.tester.Frame()
	if f.panel.responseBody.content.Body != "ready" {
		t.Fatal("ready content was delayed by the spinner deadline")
	}
	f.tester.Advance(loadingIndicatorDelay)
	assertLoadingIndicator(t, f, false)
}
