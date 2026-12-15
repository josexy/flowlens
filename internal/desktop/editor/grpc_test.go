package editor

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/internal/prototest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	apicollectionservice "github.com/josexy/flowlens/internal/services/api_collection_service"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

func newGRPCFixture(t *testing.T) (*fixture, protoschema.Ref) {
	t.Helper()
	backend := proxyservice.New(nil)
	f := newFixture(t, backend, nil)
	f.python = true
	dir := t.TempDir()
	db, err := database.OpenAt(filepath.Join(dir, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	lib, err := protoservice.New(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	backend.SetProtoCatalog(lib)
	if err := os.WriteFile(filepath.Join(dir, "hello.proto"), []byte(`syntax="proto3";package demo.v1;
 message Input{string name=1;int64 id=2;repeated Other items=3;}
 message Other{string text=1;}
 service Greeter{rpc Hello(Input)returns(Input);rpc Wait(Input)returns(Input);rpc Talk(stream Input)returns(stream Input);rpc Echo(stream Input)returns(stream Input);rpc Next(Other)returns(Other);rpc Upload(stream Input)returns(Input);}
 service LongRunningTransferNotificationService{rpc Watch(Input)returns(stream Input);}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := lib.Preview(t.Context(), protoservice.NewSet("Greeter", protoservice.Source{Roots: []string{dir}, Entries: []string{"hello.proto"}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	set, err := lib.Commit(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	f.editor.Host.Inspect.Library = protolibrary.New(lib, f.data.Runtime.Jobs, protolibrary.Host{})
	off := f.data.Events.Connect(&backend.Events.Live, f.data.Runtime.Dispatcher.Post)
	t.Cleanup(func() { off(); f.data.Workspace.Cleanup(); backend.Shutdown() })
	return f, set.Ref()
}

func grpcReplyServer(t *testing.T) *httptest.Server {
	return grpcTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/Talk") || strings.HasSuffix(r.URL.Path, "/Wait") {
			<-r.Context().Done()
			return
		}
		msg, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Set("x-initial", "visible")
		w.Header().Set("Trailer", "grpc-status, grpc-message, x-done")
		w.WriteHeader(200)
		_, _ = w.Write(msg)
		w.Header().Set("x-done", "ok")
		if strings.HasSuffix(r.URL.Path, "/Watch") {
			w.Header().Set("grpc-status", "7")
			w.Header().Set("grpc-message", "access denied")
			return
		}
		w.Header().Set("grpc-status", "0")
	})
}

func grpcTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	server := httptest.NewUnstartedServer(handler)
	server.Config.Protocols = new(http.Protocols)
	server.Config.Protocols.SetUnencryptedHTTP2(true)
	server.Start()
	t.Cleanup(server.Close)
	return server
}

// An echo can have identical summaries on both sides. Screen readers
// get the direction separately from the visible text.
func (f *fixture) grpcRow(number, direction string) ui.AccessInfo {
	for _, row := range f.tester.AccessAll() {
		if row.Role == ui.RoleListItem && row.Description == direction && strings.HasPrefix(row.Name, number+" ") {
			return row
		}
	}
	return ui.AccessInfo{}
}

func (f *fixture) checkGRPCStatus(label string) ui.Rect {
	f.t.Helper()
	strip, hasTab := f.tester.AccessByRole(ui.RoleTabList, locales.GrpcLocalOnly())
	tab := strip.Bounds
	badge, hasBadge := f.tester.Find(label)
	if !hasTab || !hasBadge || badge.X < tab.X+tab.W || badge.Center().Y < tab.Y || badge.Center().Y > tab.Y+tab.H {
		f.t.Fatalf("gRPC status %q should be beside the response tabs: tab=%v, badge=%v", label, tab, badge)
	}
	return badge
}

func (f *fixture) checkGRPCErrorOnly(details string) {
	f.t.Helper()
	if !f.tester.HasExactText(locales.CommonError()) || !f.tester.HasExactText(locales.GrpcCallFailed()) ||
		!f.tester.HasExactText(locales.WorkspaceHttpRequestResponseErrorDetails()) || !f.tester.HasExactText(details) {
		f.t.Fatal("missing gRPC error details", f.tester.Texts())
	}
	for _, label := range []string{locales.GrpcReplies() + " (0)", locales.GrpcInitial(), locales.GrpcTrailing()} {
		if _, ok := f.tester.AccessByRole(ui.RoleTab, label); ok {
			f.t.Fatalf("empty tab %q remained after failure", label)
		}
	}
	f.click(locales.WorkspaceHttpRequestCopyResponseErrorDetails())
	if got := f.tester.Clipboard(); got != details {
		f.t.Fatalf("copied %q, want %q", got, details)
	}
}

func (f *fixture) checkGRPCMethod(path, shape string) {
	f.t.Helper()
	method, ok := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcSelectMethod())
	if !ok || method.Value != path || !strings.Contains(method.Description, shape) || f.tester.HasExactText(shape) {
		f.t.Fatalf("expected %q with an icon described as %q, got %+v", path, shape, method)
	}
}

func TestGRPCEndpointFields(t *testing.T) {
	f, _ := newGRPCFixture(t)
	ws := f.data.Workspace
	key := ws.CreateGRPCTab(proxyservice.NewGRPCDraft())
	g := ws.ActiveTab().GRPC
	f.settle()
	check := func(scheme, host, full string) {
		t.Helper()
		f.settle()
		mode, ok := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcTLS())
		field, found := f.tester.AccessByRole(ui.RoleTextField, locales.GrpcEndpoint())
		if !ok || !found || mode.Value != scheme || field.Value != host || g.Snapshot().Endpoint != full {
			t.Fatalf("mode %q, address %q, endpoint %q, want %q, %q, %q", mode.Value, field.Value, g.Draft.Endpoint, scheme, host, full)
		}
	}
	paste := func(value string) {
		t.Helper()
		f.click(locales.GrpcEndpoint())
		f.tester.Key(ui.Cmd, ui.KeyA)
		f.tester.SetClipboard(value)
		f.tester.Key(ui.Cmd, ui.KeyV)
	}

	check(locales.GrpcTLS(), "", "https://")
	if ws.IsDirty(key) {
		t.Fatal("displaying a new endpoint changed the draft")
	}
	f.click(locales.GrpcEndpoint())
	f.tester.Type("api.example.com:443")
	check(locales.GrpcTLS(), "api.example.com:443", "https://api.example.com:443")
	f.click(locales.GrpcTLS())
	f.click(locales.GrpcPlain())
	check(locales.GrpcPlain(), "api.example.com:443", "http://api.example.com:443")
	paste("[::1]:50051")
	check(locales.GrpcPlain(), "[::1]:50051", "http://[::1]:50051")
	paste("HTTPS://[::1]:50051")
	check(locales.GrpcTLS(), "[::1]:50051", "https://[::1]:50051")
	paste("https://[::1]:50051")
	check(locales.GrpcTLS(), "[::1]:50051", "https://[::1]:50051")
	paste("http://localhost:9090")
	check(locales.GrpcPlain(), "localhost:9090", "http://localhost:9090")
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Key(0, ui.KeyBackspace)
	check(locales.GrpcPlain(), "", "http://")
	f.tester.Key(ui.Cmd, ui.KeyZ)
	check(locales.GrpcPlain(), "localhost:9090", "http://localhost:9090")
	ws.ActivateCapture()
	f.settle()
	ws.Activate(key)
	check(locales.GrpcPlain(), "localhost:9090", "http://localhost:9090")
}

func TestRenderGRPCToolbar(t *testing.T) {
	f, ref := newGRPCFixture(t)
	f.tester.SetLocale("zh-Hans")
	settings := f.data.Settings
	settings.BeginEdit()
	defer settings.EndEdit()
	settings.Draft.CommonConfig.ThemePrimaryColor = "emerald"
	settings.Draft.CommonConfig.ThemeNeutralColor = "neutral"
	settings.PreviewDraftAppearance()
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = "http://127.0.0.1:9090", ref, "/demo.v1.Greeter/Echo"
	f.data.Workspace.CreateGRPCTab(draft)
	f.settle()
	f.click(locales.GrpcEndpoint())
	checkLayout := func(width float32, wrapped bool) {
		t.Helper()
		f.tester.Resize(width, 460)
		f.settle()
		endpoint, ok := f.tester.AccessByRole(ui.RoleTextField, locales.GrpcEndpoint())
		if !ok || !endpoint.Focused || endpoint.Value != "127.0.0.1:9090" {
			t.Fatalf("resizing lost the focused endpoint: %+v", endpoint)
		}
		mode, ok := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcTLS())
		gap := endpoint.Bounds.X - (mode.Bounds.X + mode.Bounds.W)
		if !ok || gap < 0 || gap > 1 || mode.Bounds.Center().Y != endpoint.Bounds.Center().Y {
			t.Fatalf("width %v: scheme and address should share one field: %v, %v", width, mode.Bounds, endpoint.Bounds)
		}
		targetX, targetY := f.center(locales.GrpcStart())
		definitionX, definitionY := f.center(locales.GrpcDefinition())
		methodX, methodY := f.center(locales.GrpcSelectMethod())
		if definitionY != methodY || methodY < targetY || (methodY > targetY) != wrapped {
			t.Fatalf("width %v: target %v, definition %v, method %v", width, targetY, definitionY, methodY)
		}
		libraryX, libraryY := f.center(locales.GrpcLibrary())
		discoverX, discoverY := f.center(locales.GrpcDiscover())
		ordered := definitionX < methodX && methodX < libraryX && libraryX < discoverX && (wrapped || discoverX < targetX)
		if !ordered || libraryY != methodY || discoverY != methodY {
			t.Fatalf("width %v: expected library and discovery icons after the method and before the inline action", width)
		}
		_, requestY := f.center(locales.GrpcMsgInput())
		_, responseY := f.center(locales.GrpcReplies() + " (0)")
		if requestY != responseY || requestY <= methodY {
			t.Fatalf("width %v: tabs at %v and %v below selector at %v", width, requestY, responseY, methodY)
		}
	}
	checkLayout(1024, false)
	checkLayout(680, true)
	rendertest.ShootThemes(t, f.tester, "grpc-compact-narrow", f.setDark)
	checkLayout(736, false)
	rendertest.ShootThemes(t, f.tester, "grpc-compact-small", f.setDark)
	checkLayout(1024, false)
	f.checkGRPCMethod(draft.Method, locales.GrpcDuplex())
	discover, ok := f.tester.AccessByRole(ui.RoleButton, locales.GrpcDiscover())
	if !ok || discover.Bounds.W > discover.Bounds.H+1 || discover.Description != locales.GrpcDiscover() {
		t.Fatalf("expected an icon with a discovery tooltip, got %+v", discover)
	}
	rendertest.ShootThemes(t, f.tester, "grpc-compact", f.setDark)
	for _, tc := range []struct{ path, shape, action string }{
		{"/demo.v1.Greeter/Hello", locales.GrpcUnary(), locales.GrpcInvoke()},
		{"/demo.v1.Greeter/Upload", locales.GrpcClientStream(), locales.GrpcStart()},
		{"/demo.v1.LongRunningTransferNotificationService/Watch", locales.GrpcServerStream(), locales.GrpcInvoke()},
	} {
		f.click(locales.GrpcSelectMethod())
		option, ok := f.tester.AccessByRole(ui.RoleListItem, tc.path)
		if !ok || option.Description != tc.shape {
			t.Fatalf("missing method type in the options: %+v", option)
		}
		if tc.shape == locales.GrpcClientStream() {
			rendertest.ShootThemes(t, f.tester, "grpc-method-options", f.setDark)
			f.tester.MoveTo(option.Bounds.Center())
			f.tester.Advance(time.Second)
			if !f.tester.HasExactText(tc.shape + " · " + tc.path) {
				t.Fatalf("missing option tooltip: %v", f.tester.Texts())
			}
		}
		f.click(tc.path)
		f.checkGRPCMethod(tc.path, tc.shape)
		if !f.tester.HasExactText(tc.action) {
			t.Fatalf("wrong action for %s: %v", tc.path, f.tester.Texts())
		}
	}
	method, _ := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcSelectMethod())
	f.tester.MoveTo(method.Bounds.Center())
	f.tester.Advance(time.Second)
	if !f.tester.HasExactText(method.Description) {
		t.Fatalf("missing full method tooltip: %v", f.tester.Texts())
	}
	rendertest.ShootThemes(t, f.tester, "grpc-long-method", f.setDark)
	f.tester.SetLocale("en")
	settings.Draft.CommonConfig.AppFontSize = 24
	settings.PreviewDraftAppearance()
	f.settle()
	f.checkGRPCMethod(method.Value, locales.GrpcServerStream())
	rendertest.ShootThemes(t, f.tester, "grpc-large-text", f.setDark)
}

func TestRenderGRPCRequestActions(t *testing.T) {
	f, ref := newGRPCFixture(t)
	server := grpcReplyServer(t)
	ws := f.data.Workspace
	defer ws.Cleanup()
	f.tester.Resize(1000, 660)
	f.tester.SetLocale("zh-Hans")
	button := func(label string) ui.Rect {
		t.Helper()
		item, ok := f.tester.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("missing request action %q", label)
		}
		return item.Bounds
	}
	f.newHTTP()
	send := button(locales.WorkspaceHttpRequestSend())
	check := func(label string) {
		t.Helper()
		b := button(label)
		if b.W != send.W || b.H != send.H || b.Y != send.Y {
			t.Fatalf("%q bounds %v, want the size and vertical position of HTTP Send %v", label, b, send)
		}
	}
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = server.URL, ref, "/demo.v1.Greeter/Hello"
	ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	check(locales.GrpcInvoke())
	f.click(locales.GrpcSelectMethod())
	f.click("/demo.v1.Greeter/Echo")
	check(locales.GrpcStart())
	rendertest.ShootThemes(t, f.tester, "grpc-start", f.setDark)
	f.click(locales.GrpcStart())
	f.waitFor("open stream", func() bool { return g.State.CanSend() })
	check(locales.WorkspaceHttpRequestSend())
	check(locales.GrpcEnd())
	check(locales.CommonCancel())
	rendertest.ShootThemes(t, f.tester, "grpc-stream-actions", f.setDark)
	f.tester.Resize(820, 460)
	f.settle()
	_, methodY := f.center(locales.GrpcSelectMethod())
	if methodY <= button(locales.GrpcEnd()).Center().Y {
		t.Fatal("the selectors did not move below the stream actions")
	}
	rendertest.ShootThemes(t, f.tester, "grpc-stream-narrow", f.setDark)
	library := prototest.Open(t, f.editor.Host.Inspect.Library, f.data.Settings, func() { f.click(locales.GrpcLibrary()) }, f.settle)
	library.Click(locales.GrpcEnableDefinition("Greeter"))
	library.Close()
	target := locales.GrpcActiveCall(g.Current.Endpoint + g.Current.Method)
	if !f.tester.HasExactText(target) || !f.tester.HasExactText(locales.GrpcSelectDefinition()) {
		t.Fatal("disabling the definition hid the active stream", f.tester.Texts())
	}
	rendertest.ShootThemes(t, f.tester, "grpc-active-disabled", f.setDark)
	f.click(locales.WorkspaceHttpRequestSend())
	f.waitFor("accepted input", func() bool { return g.State.CanSend() && g.State.Sequence == 1 })
	f.click(locales.GrpcEnd())
	f.waitFor("stream completion", func() bool { return g.State.Terminal })
	if g.State.Code.Value != 0 || f.tester.HasExactText(target) || f.dispatch.Invoke(shortcuts.RequestEditorSend) {
		t.Fatal("disabled definition should allow only the original stream to finish", g.State)
	}
}

func TestRenderGRPCEditor(t *testing.T) {
	f, ref := newGRPCFixture(t)
	backend := grpcReplyServer(t)
	f.editor.OpenGRPCMethod(ref, "/demo.v1.Greeter/Hello")
	f.settle()
	ws := f.data.Workspace
	g := ws.ActiveTab().GRPC
	g.Draft.Endpoint = backend.URL
	f.publish()
	f.settle()
	f.click(locales.GrpcTemplate())
	if g.Call != nil || !strings.Contains(g.Draft.JSON, `"name"`) || !strings.Contains(g.Draft.JSON, `"text"`) {
		t.Fatal(g.Draft.JSON)
	}
	const edited = `{"name":"FlowLens","id":"42"}`
	g.Draft.JSON = edited
	f.publish()
	f.settle()
	f.click(locales.GrpcTemplate())
	if !f.confirm.Open() {
		t.Fatal("missing template replacement confirmation")
	}
	f.confirm.Cancel()
	f.settle()
	if g.Draft.JSON != edited {
		t.Fatal("canceling template insertion changed the draft", g.Draft.JSON)
	}
	if !f.dispatch.Invoke(shortcuts.RequestEditorSend) {
		t.Fatal("Send shortcut did not run", f.tester.Texts())
	}
	f.settle()
	select {
	case <-g.Call.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("send did not complete")
	}
	f.settle()
	if !g.State.Terminal || g.State.Code.Value != 0 || g.State.Sequence != 2 {
		t.Fatal(g.State, f.tester.Texts())
	}
	if !f.tester.HasText(locales.GrpcReplies()+" (1)") || !f.tester.HasText(locales.GrpcSent()+" (1)") ||
		f.grpcRow("#1", locales.GrpcReceived()).Name == "" || f.grpcRow("#1", locales.GrpcAccepted()).Name != "" {
		t.Fatal("the result should only include the reply", f.tester.Texts())
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			f.tester.SetLocale(lang)
			f.setDark(dark)
			rendertest.SettleTheme(f.tester)
			f.checkGRPCStatus("0 OK")
			if f.tester.HasText(locales.WorkspaceHttpRequestTlsFingerprint()) || f.tester.HasText("Python") {
				t.Fatal("HTTP controls")
			}
			rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-editor-%s-%v", lang, dark))
			f.click(locales.GrpcPlain())
			f.tester.Advance(time.Second)
			rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-scheme-%s-%v", lang, dark))
			f.tester.Key(0, ui.KeyEscape)
			f.settle()
		}
	}
	f.click(locales.GrpcSent() + " (1)")
	if f.tester.HasExactText(locales.GrpcLatest()) {
		t.Fatal("a single message needs no jump action")
	}
	rendertest.ShootThemes(t, f.tester, "grpc-client-unary-messages", f.setDark)
	f.click(locales.GrpcInitial())
	f.click(locales.GrpcTrailing())
	f.checkGRPCStatus("0 OK")
	f.click(locales.WorkspaceHttpRequestSettings())
	if f.tester.HasText(locales.WorkspaceHttpRequestTlsFingerprint()) || !f.tester.HasText(locales.GrpcMessageLimitReceive()) {
		t.Fatal(f.tester.Texts())
	}
	f.click(locales.GrpcMetadata() + " (0)")
	f.click(locales.GrpcMetadataAdd())
}

func TestRenderGRPCMessagePaging(t *testing.T) {
	f, ref := newGRPCFixture(t)
	f.tester.SetLocale("zh-Hans")
	f.tester.Resize(960, 480)
	resume := make(chan struct{})
	server := grpcTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		msg, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Set("Trailer", "grpc-status")
		_, _ = w.Write(bytes.Repeat(msg, 419))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-resume:
		}
		_, _ = w.Write(bytes.Repeat(msg, 2))
		w.Header().Set("grpc-status", "0")
	})
	ws := f.data.Workspace
	defer ws.Cleanup()
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = server.URL, ref, "/demo.v1.LongRunningTransferNotificationService/Watch"
	draft.JSON = `{"name":"reply"}`
	key := ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	ws.InvokeGRPC(key)
	f.waitFor("live reply page", func() bool { return f.tester.HasExactText("164–419") })
	f.settle()
	check := func(label string, first, last bool) {
		t.Helper()
		prev, hasPrev := f.tester.AccessByRole(ui.RoleButton, locales.GrpcPreviousPage())
		next, hasNext := f.tester.AccessByRole(ui.RoleButton, locales.GrpcNextPage())
		span, hasSpan := f.tester.Find(label)
		jump, hasJump := f.tester.AccessByRole(ui.RoleButton, locales.GrpcLatest())
		if !hasPrev || !hasNext || !hasSpan || !hasJump || prev.Disabled != first || next.Disabled != last ||
			!jump.Bounds.Contains(ui.Point{X: jump.Bounds.Center().X, Y: span.Center().Y}) ||
			prev.Bounds.X+prev.Bounds.W > span.X || span.X+span.W > next.Bounds.X || next.Bounds.X+next.Bounds.W > jump.Bounds.X {
			t.Fatal("unexpected paging controls in the reply toolbar", label, prev, span, next, jump)
		}
	}
	check("164–419", false, true)
	f.tester.Scroll(f.grpcRow("#418", locales.GrpcReceived()).Bounds.Center(), 0, -340)
	f.settle()
	close(resume)
	f.waitFor("two more replies", func() bool { return g.State.Terminal && f.tester.HasText(locales.GrpcReplies()+" (421)") })
	f.settle()
	check("164–419", false, false)
	rendertest.RequireTooltip(t, f.tester, "164–419", "164–419 / 421   +2")
	rendertest.ShootThemes(t, f.tester, "grpc-editor-paging", f.setDark)
	f.click(locales.GrpcPreviousPage())
	check("1–256", true, false)
	f.click(locales.GrpcNextPage())
	check("257–421", false, true)
	f.click(locales.GrpcLatest())
	check("166–421", false, true)
}

func TestRenderGRPCStreamDirections(t *testing.T) {
	f, ref := newGRPCFixture(t)
	f.tester.SetLocale("zh-Hans")
	f.tester.Resize(1080, 420)
	server := grpcReplyServer(t)
	ws := f.data.Workspace
	defer ws.Cleanup()
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = server.URL, ref, "/demo.v1.Greeter/Echo"
	key := ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	f.click(locales.GrpcStart())
	f.waitFor("open stream", func() bool { return g.State.CanSend() })
	g.Draft.JSON = `{"unknown":1}`
	f.publish()
	f.settle()
	f.click(locales.WorkspaceHttpRequestSend())
	if g.Problem == "" || !g.State.CanSend() || g.State.Sequence != 0 {
		t.Fatal("invalid input should leave the stream open without sending", g.State)
	}
	f.checkGRPCErrorOnly(g.Problem)
	f.tester.Advance(3 * time.Second)
	for i := 1; i <= 2; i++ {
		g.Draft.JSON = fmt.Sprintf(`{"name":"message %d"}`, i)
		f.publish()
		f.settle()
		f.click(locales.WorkspaceHttpRequestSend())
		f.waitFor("submitted input", func() bool {
			return g.State.CanSend() && f.tester.HasText(fmt.Sprintf("%s (%d)", locales.GrpcSent(), i))
		})
	}
	if !f.tester.HasText(locales.GrpcReplies()+" (0)") || f.tester.HasExactText(locales.CommonError()) {
		t.Fatal("corrected sends should restore the empty response list", f.tester.Texts())
	}
	f.click(locales.GrpcEnd())
	f.waitFor("echoes after half-close", func() bool {
		return g.State.Terminal && f.tester.HasText(locales.GrpcReplies()+" (2)")
	})
	f.settle()
	var editor ui.Rect
	for _, item := range f.tester.AccessAll() {
		if item.Role == ui.RoleTextField && item.Multiline {
			editor = item.Bounds
			break
		}
	}
	if editor.H == 0 {
		t.Fatal("missing request message editor")
	}
	_, toolbarY := f.center(locales.GrpcTemplate())
	checkList := func(direction string) {
		t.Helper()
		row := f.grpcRow("#1", direction)
		if row.Bounds.Y != editor.Y {
			t.Fatalf("%s starts at %v, request editor starts at %v", direction, row.Bounds.Y, editor.Y)
		}
		right := ui.Point{X: row.Bounds.X + row.Bounds.W - 1, Y: toolbarY}
		for _, item := range f.tester.AccessAll() {
			if item.Role == ui.RoleButton && item.Name == locales.GrpcLatest() && item.Bounds.Contains(right) {
				return
			}
		}
		t.Fatalf("missing jump action at the right edge of the %s toolbar", direction)
	}
	checkList(locales.GrpcReceived())
	rendertest.RequireTooltip(t, f.tester, locales.GrpcLatest(), locales.GrpcLatest())
	rendertest.ShootThemes(t, f.tester, "grpc-draft-and-replies", f.setDark)
	f.click(locales.GrpcSent() + " (2)")
	checkList(locales.GrpcAccepted())
	checkList(locales.GrpcReceived())
	if f.tester.HasExactText(locales.GrpcPreviousPage()) || f.tester.HasExactText(locales.GrpcNextPage()) {
		t.Fatal("single-page lists should have no pagination")
	}
	f.checkGRPCStatus("0 OK")
	counts := make(map[string]int)
	for _, text := range f.tester.Texts() {
		counts[text]++
	}
	f.checkGRPCMethod(draft.Method, locales.GrpcDuplex())
	_, title := f.tester.AccessByRole(ui.RoleTab, draft.Method)
	if !title || counts[locales.GrpcLibrary()] != 1 || counts[locales.GrpcLatest()] != 2 || counts["Greeter"] != 1 || counts["demo.v1.Input"] != 2 ||
		counts["#1  ·  11 B  ·  demo.v1.Input"] != 2 || counts["#2  ·  11 B  ·  demo.v1.Input"] != 2 {
		t.Fatal("unexpected client headers or message summaries", f.tester.Texts())
	}
	rendertest.ShootThemes(t, f.tester, "grpc-client-directions", f.setDark)
	selectMessage := func(number, direction string) {
		t.Helper()
		row := f.grpcRow(number, direction)
		if row.Name == "" {
			t.Fatal("missing message", number, direction)
		}
		f.tester.ClickAt(row.Bounds.Center())
		f.settle()
		if !f.tester.HasText(locales.GrpcMessage() + " " + number) {
			t.Fatal("message details did not open", row.Name)
		}
		f.tester.Key(0, ui.KeyEscape)
		f.settle()
	}
	selectMessage("#1", locales.GrpcAccepted())
	selectMessage("#2", locales.GrpcReceived())
	checkSelected := func() {
		t.Helper()
		if !f.grpcRow("#1", locales.GrpcAccepted()).Selected || !f.grpcRow("#2", locales.GrpcReceived()).Selected {
			t.Fatal("lost message selection", f.tester.Texts())
		}
	}
	f.click(locales.GrpcMsgInput())
	f.click(locales.GrpcInitial())
	if f.tester.HasExactText(locales.GrpcLatest()) {
		t.Fatal("jump action remained visible outside the message lists")
	}
	if g.Draft.JSON != `{"name":"message 2"}` {
		t.Fatal("viewing submitted messages replaced the draft")
	}
	f.click(locales.GrpcSent() + " (2)")
	f.click(locales.GrpcLatest())
	f.click(locales.GrpcReplies() + " (2)")
	checkSelected()
	ws.ActivateCapture()
	f.settle()
	ws.Activate(key)
	f.settle()
	checkSelected()
	selectMessage("#2", locales.GrpcAccepted())
	selectMessage("#1", locales.GrpcReceived())
	previous := g.Call
	ws.InvokeGRPC(key)
	f.waitFor("restart", func() bool { return g.State.CanSend() })
	if _, err := previous.Snapshot(t.Context()); err == nil {
		t.Fatal("restarting retained the previous result")
	}
	f.settle()
	if g.InputPane != "input" || f.tester.HasText(locales.GrpcSent()+" (2)") || !f.tester.HasText(locales.GrpcReplies()+" (0)") {
		t.Fatal("previous messages survived a new invocation", f.tester.Texts())
	}
	f.click(locales.WorkspaceHttpRequestSend())
	f.waitFor("new input", func() bool { return f.tester.HasText(locales.GrpcSent() + " (1)") })
	f.click(locales.GrpcSent() + " (1)")
	if item := f.grpcRow("#1", locales.GrpcAccepted()); item.Name == "" || item.Selected {
		t.Fatal("the new invocation inherited a selection", f.tester.Texts())
	}
	ws.CancelGRPC(key)
	f.waitFor("cancellation", func() bool { return g.State.Terminal })
}

func TestGRPCNewAndCapturedDraft(t *testing.T) {
	f, ref := newGRPCFixture(t)
	f.click(locales.WorkspaceTabBarNew())
	f.click(locales.GrpcNew())
	ws := f.data.Workspace
	if ws.ActiveTab().GRPC == nil || ws.IsDirty(ws.ActiveKey) {
		t.Fatal("empty draft dirty")
	}
	entry := &proxyservice.TrafficEntry{Type: "https", URL: "https://example.test/demo.v1.Greeter/Hello", Method: "POST", Request: &proxyservice.HTTPMessage{Proto: "HTTP/2.0", HeaderFields: []proxyservice.HTTPHeaderField{{Name: "content-type", Value: "application/grpc"}, {Name: ":authority", Value: "example.test"}, {Name: "grpc-encoding", Value: "gzip"}, {Name: "x-tag", Value: "a"}, {Name: "x-tag", Value: "b"}}}}
	edit := inspect.GRPCEdit{Entry: entry, Path: "/demo.v1.Greeter/Hello", Ref: ref, JSON: `{"name":"second"}`, Unknown: true}
	old := ws.ActiveKey
	f.editor.OpenGRPC(&edit)
	if !f.confirm.Open() || old != ws.ActiveKey {
		t.Fatal("missing confirmation")
	}
	f.confirm.Cancel()
	// A pending edit cannot open a tab if its source changes during confirmation.
	var finished int
	batch := edit
	batch.Current = func() bool { return false }
	batch.Done = func(key string, err error) {
		if key != "" || err != nil {
			t.Fatal("unexpected canceled edit result", key, err)
		}
		finished++
	}
	f.editor.OpenGRPC(&batch)
	f.confirm.Cancel()
	f.editor.OpenGRPC(&batch)
	f.confirm.Accept()
	if finished != 2 || old != ws.ActiveKey {
		t.Fatal("canceled or stale edit did not finish correctly")
	}
	f.editor.OpenGRPC(&edit)
	f.confirm.Accept()
	f.settle()
	state := ws.ActiveTab().GRPC
	if ws.ActiveKey == old || state.Draft.JSON != edit.JSON || len(state.Metadata) != 2 || state.Metadata[1].Value != "b" || state.Call != nil {
		t.Fatal(state)
	}
	state.Draft.Schema.SetID = "gone"
	f.publish()
	f.settle()
	if f.dispatch.Invoke(shortcuts.RequestEditorSend) || !f.tester.HasExactText(locales.GrpcSelectDefinition()) {
		t.Fatal("missing definition should require a new selection", f.tester.Texts())
	}
	f.click(locales.GrpcSelectDefinition())
	if f.tester.HasText(locales.GrpcUnavailable()) {
		t.Fatal("missing definition appeared in the menu", f.tester.Texts())
	}
	f.click("Greeter")
	method, ok := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcSelectMethod())
	if !ok || method.Value != edit.Path || state.Draft.Schema != ref || state.Draft.JSON != edit.JSON {
		t.Fatal("reselecting a compatible definition lost the request", f.tester.Texts())
	}
}

func TestRenderGRPCDisabledDefinition(t *testing.T) {
	f, ref := newGRPCFixture(t)
	ws := f.data.Workspace
	manager := f.editor.Host.Inspect.Library
	manager.Host.OpenRequest = f.editor.OpenGRPCMethod
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = "http://127.0.0.1:9091", ref, "/demo.v1.Greeter/Hello"
	draft.JSON = `{"name":"keep"}`
	key, err := ws.OpenSavedAPI(&apicollectionservice.APICollectionRequest{
		ID: "saved", Name: "Hello", Type: apicollectionservice.APICollectionNodeTypeGRPC, GRPC: &draft,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.settle()
	library := prototest.Open(t, manager, f.data.Settings, func() { f.click(locales.GrpcLibrary()) }, f.settle)
	defer library.Close()
	library.Click(locales.GrpcBindings())
	library.Click(locales.GrpcNewBinding())
	library.Click(locales.GrpcBindTarget())
	library.Type("http://127.0.0.1:9090")
	library.Click(locales.CommonSave())
	toggle := locales.GrpcEnableDefinition("Greeter")
	library.Click(toggle)
	definition, _ := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcDefinition())
	method, _ := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcSelectMethod())
	if definition.Value != locales.GrpcSelectDefinition() || method.Value != locales.GrpcSelectMethod() {
		t.Fatal("disabled selection still visible", definition, method)
	}
	for _, label := range []string{locales.GrpcInvoke(), locales.GrpcTemplate()} {
		if b, ok := f.tester.AccessByRole(ui.RoleButton, label); !ok || !b.Disabled {
			t.Fatal("action should be disabled", label, b)
		}
	}
	f.editor.OpenGRPCMethod(ref, draft.Method)
	if ws.ActiveKey != key || ws.IsDirty(key) || f.dispatch.Invoke(shortcuts.RequestEditorSend) {
		t.Fatal("disabled definition changed the saved request or allowed a new one")
	}
	f.click(locales.GrpcSelectDefinition())
	if f.tester.HasExactText("Greeter") {
		t.Fatal("disabled definition in menu", f.tester.Texts())
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	rendertest.ShootThemes(t, f.tester, "grpc-disabled-definition", f.setDark)
	library.Click(toggle)
	f.checkGRPCMethod(draft.Method, locales.GrpcUnary())
	current := ws.ActiveTab().GRPC.Draft
	if b, ok := f.tester.AccessByRole(ui.RoleButton, locales.GrpcInvoke()); !ok || b.Disabled ||
		ws.IsDirty(key) || current.Schema != ref || current.Endpoint != draft.Endpoint || current.JSON != draft.JSON {
		t.Fatal("re-enabling did not restore the original draft", current, b)
	}
	library.Click(locales.GrpcMethods())
	library.Click(locales.GrpcOpenRequest())
	if ws.ActiveKey == key || ws.ActiveTab().GRPC.Draft.Endpoint != proxyservice.NewGRPCDraft().Endpoint {
		t.Fatal("a capture binding supplied the address of a new request")
	}
}

func TestRenderGRPCDeletedDefinition(t *testing.T) {
	f, ref := newGRPCFixture(t)
	f.tester.SetLocale("zh-Hans")
	ws := f.data.Workspace
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = "http://127.0.0.1:9090", ref, "/demo.v1.Greeter/Talk"
	draft.JSON = `{"name":"FlowLens"}`
	draft.Metadata = []proxyservice.GRPCMetadata{{Name: "x-tag", Value: "demo", Enabled: true}}
	key, err := ws.OpenSavedAPI(&apicollectionservice.APICollectionRequest{
		ID: "saved", Name: "Chat", Type: apicollectionservice.APICollectionNodeTypeGRPC, GRPC: &draft,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.settle()
	rendertest.ShootThemes(t, f.tester, "grpc-stream-input", f.setDark)
	f.click(locales.GrpcMetadata() + " (1)")
	rendertest.ShootThemes(t, f.tester, "grpc-metadata", f.setDark)
	f.click(locales.WorkspaceHttpRequestSettings())
	rendertest.ShootThemes(t, f.tester, "grpc-settings", f.setDark)
	f.click(locales.GrpcMsgInput())
	library := prototest.Open(t, f.editor.Host.Inspect.Library, f.data.Settings, func() { f.click(locales.GrpcLibrary()) }, f.settle)
	library.Click(locales.GrpcDeleteDefinition("Greeter"))
	library.Click(locales.CommonDelete())
	if !library.HasText(locales.GrpcNoDefinition()) {
		t.Fatal("deleted definition is still present", library.Texts())
	}
	definition, _ := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcDefinition())
	method, _ := f.tester.AccessByRole(ui.RolePopUpButton, locales.GrpcSelectMethod())
	if definition.Value != locales.GrpcSelectDefinition() || method.Value != locales.GrpcSelectMethod() || method.Description != "" || f.tester.HasText(locales.GrpcUnavailable()) {
		t.Fatal("deleted selection should fall back to the prompts", f.tester.Texts())
	}
	invoke, ok := f.tester.AccessByRole(ui.RoleButton, locales.GrpcInvoke())
	if ws.IsDirty(key) || !ok || !invoke.Disabled || f.dispatch.Invoke(shortcuts.RequestEditorSend) {
		t.Fatal("removing a definition changed the saved draft or allowed an invocation")
	}
	library.Close()
	rendertest.ShootThemes(t, f.tester, "grpc-deleted-definition", f.setDark)
}

func TestRenderGRPCInvokeTransition(t *testing.T) {
	f, ref := newGRPCFixture(t)
	server := grpcReplyServer(t)
	f.tester.SetLocale("zh-Hans")
	ws := f.data.Workspace
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = server.URL, ref, "/demo.v1.Greeter/Hello"
	draft.JSON = `{"name":"FlowLens"}`
	ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	reply := func() string { return f.grpcRow("#1", locales.GrpcReceived()).Name }
	f.click(locales.GrpcInvoke())
	f.waitFor("first unary reply", func() bool { return reply() != "" })
	for _, dark := range []bool{false, true} {
		f.setDark(dark)
		g.Draft.JSON = fmt.Sprintf(`{"name":"reply-%t"}`, dark)
		f.publish()
		f.settle()
		rendertest.SettleTheme(f.tester)
		first := reply()
		before := f.tester.Image()
		// Hold delivery of progress, then paint each step of the snapshot
		// and page reads independently, even on a fast loopback connection.
		if err := f.tester.Click(locales.GrpcInvoke()); err != nil {
			t.Fatal(err)
		}
		if !g.Starting || f.dispatch.Invoke(shortcuts.RequestEditorSend) {
			t.Fatal("a pending unary call should block repeat sends")
		}
		after := f.tester.Image()
		for _, label := range []string{locales.GrpcEndpoint(), locales.GrpcDefinition(), locales.GrpcSelectMethod(), locales.GrpcDiscover(),
			locales.GrpcSent() + " (1)", locales.WorkspaceHttpRequestSettings(), locales.GrpcTrailing(), first} {
			item, ok := f.tester.AccessNamed(label)
			if !ok || item.Disabled != (label == first) {
				t.Fatalf("only the old reply should be inert during handoff: %q, %+v", label, item)
			}
			rendertest.RequireSamePixels(t, before, after, item.Bounds, label)
		}
		rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-repeat-pending-dark-%t", dark))
		select {
		case <-g.Call.Done():
		case <-time.After(3 * time.Second):
			t.Fatal("send did not complete")
		}
		for range 4 {
			f.data.Runtime.Jobs.Wait()
			f.pump()
			if reply() == "" || !f.tester.HasExactText(locales.GrpcSent()+" (1)") || !f.tester.HasExactText(locales.GrpcReplies()+" (1)") ||
				!f.tester.HasExactText("0 OK") || !f.tester.HasExactText(locales.GrpcInvoke()) {
				t.Fatal("intermediate state flashed during a fast invocation", f.tester.Texts())
			}
		}
		if current, ok := f.tester.AccessNamed(reply()); !ok || current.Disabled || reply() == first {
			t.Fatal("new reply did not replace the previous row", f.tester.Texts())
		}
		rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-repeat-ready-dark-%t", dark))
	}
	f.click(locales.GrpcInitial())
	if err := f.tester.Click(locales.GrpcInvoke()); err != nil {
		t.Fatal(err)
	}
	copyLabel := locales.DetailCopyResponseHeadersText()
	if action, ok := f.tester.AccessNamed(copyLabel); !ok || !action.Disabled || !f.tester.HasText("visible") {
		t.Fatal("previous metadata should remain visible with copying disabled", f.tester.Texts())
	}
	f.waitFor("new metadata", func() bool {
		action, ok := f.tester.AccessNamed(copyLabel)
		return g.State.Terminal && ok && !action.Disabled
	})
	for _, label := range []string{locales.GrpcInvoke(), locales.GrpcSent() + " (1)", locales.GrpcReplies() + " (1)"} {
		if err := f.tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if g.InputPane != "sent" || g.ResultPane != "messages" || reply() != "" || f.grpcRow("#1", locales.GrpcAccepted()).Name != "" {
		t.Fatal("switching panes should not reopen the previous reader", f.tester.Texts())
	}
	f.waitFor("both new messages", func() bool { return reply() != "" && f.grpcRow("#1", locales.GrpcAccepted()).Name != "" })
	g.Draft.JSON = `{"unknown":1}`
	f.publish()
	f.click(locales.GrpcInvoke())
	if g.Problem == "" || !f.tester.HasText(g.Problem) || reply() != "" || f.tester.HasText(locales.WorkspaceHttpRequestRequestNotStarted()) {
		t.Fatal("invalid input should replace the result with its error", f.tester.Texts())
	}
	f.checkGRPCStatus(g.State.Code.Label())
	f.checkGRPCErrorOnly(g.Problem)
}

func TestRenderGRPCProxyFailureAndRetry(t *testing.T) {
	f, ref := newGRPCFixture(t)
	f.tester.SetLocale("zh-Hans")
	f.tester.Resize(1160, 480)
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = grpcReplyServer(t).URL, ref, "/demo.v1.Greeter/Hello"
	draft.JSON, draft.ProxyMode = `{"name":"retry"}`, proxyservice.SendRequestProxyModeMITM
	ws := f.data.Workspace
	ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	f.click(locales.GrpcTrailing())
	f.click(locales.GrpcInvoke())
	f.checkGRPCStatus("2 UNKNOWN")
	rendertest.ShootThemes(t, f.tester, "grpc-proxy-error", f.setDark)
	f.checkGRPCErrorOnly("MITM proxy is not running")
	f.tester.Advance(3 * time.Second)
	f.click(locales.WorkspaceHttpRequestDisableMitmProxy())
	f.click(locales.GrpcInvoke())
	f.waitFor("reply after disabling the proxy", func() bool {
		return g.State.Terminal && f.grpcRow("#1", locales.GrpcReceived()).Name != ""
	})
	if g.ResultPane != "messages" || g.Draft.JSON != draft.JSON || f.tester.HasExactText(locales.CommonError()) ||
		!f.tester.HasExactText(locales.GrpcInitial()) || !f.tester.HasExactText(locales.GrpcTrailing()) {
		t.Fatal("retry did not restore the normal result tabs", f.tester.Texts())
	}
}

func TestRenderGRPCErrorAfterReply(t *testing.T) {
	f, ref := newGRPCFixture(t)
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = grpcReplyServer(t).URL, ref, "/demo.v1.LongRunningTransferNotificationService/Watch"
	draft.JSON = `{"name":"first"}`
	ws := f.data.Workspace
	key := ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	f.click(locales.GrpcInvoke())
	f.waitFor("server failure after a reply", func() bool {
		return g.State.Terminal && f.tester.HasText(locales.GrpcReplies()+" (1)")
	})
	f.settle()
	if g.Problem != "" || !f.tester.HasExactText("access denied") || !f.tester.HasExactText(locales.GrpcCallFailed()) {
		t.Fatal("missing server error", g.ResultPane, g.State, f.tester.Texts())
	}
	f.checkGRPCStatus("7 PERMISSION_DENIED")
	rendertest.ShootThemes(t, f.tester, "grpc-partial-error", f.setDark)
	f.click(locales.GrpcInitial())
	if !f.tester.HasText("visible") {
		t.Fatal("lost initial metadata", f.tester.Texts())
	}
	f.click(locales.GrpcTrailing())
	if !f.tester.HasText("x-done") {
		t.Fatal("lost trailing metadata", f.tester.Texts())
	}
	f.click(locales.GrpcReplies() + " (1)")
	if f.grpcRow("#1", locales.GrpcReceived()).Name == "" {
		t.Fatal("lost the complete reply", f.tester.Texts())
	}
	ws.ActivateCapture()
	f.settle()
	ws.Activate(key)
	f.settle()
	if f.grpcRow("#1", locales.GrpcReceived()).Name == "" {
		t.Fatal("returning to a failed call lost the selected reply pane", f.tester.Texts())
	}
	f.click(locales.CommonError())
	f.click(locales.WorkspaceHttpRequestCopyResponseErrorDetails())
	if got := f.tester.Clipboard(); got != "access denied" {
		t.Fatal("wrong server error copied", got)
	}
}

func TestGRPCSlowUnaryCancel(t *testing.T) {
	f, ref := newGRPCFixture(t)
	received := make(chan string, 1)
	server := grpcTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Get("x-tag")
		<-r.Context().Done()
	})
	ws := f.data.Workspace
	defer ws.Cleanup()
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = server.URL, ref, "/demo.v1.Greeter/Wait"
	draft.Metadata = []proxyservice.GRPCMetadata{{Name: "x-tag", Value: "before", Enabled: true}}
	ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	f.click(locales.GrpcInvoke())
	if !g.Running() || f.tester.HasExactText(locales.CommonCancel()) {
		t.Fatal("invocation did not start before showing progress", f.tester.Texts())
	}
	f.click(locales.GrpcMetadata() + " (1)")
	f.click("before")
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("after")
	f.tester.Key(0, ui.KeyEnter)
	f.tester.Advance(store.DetailTransitionDelay)
	f.settle()
	if !f.tester.HasExactText(locales.GrpcPending()) || f.tester.HasText(locales.WorkspaceHttpRequestRequestNotStarted()) {
		t.Fatal("missing progress on a slow call", f.tester.Texts())
	}
	f.checkGRPCStatus(locales.GrpcPending())
	f.click(locales.WorkspaceHttpRequestSettings())
	f.click(locales.WorkspaceHttpRequestSkipVerifyTls())
	f.click(locales.WorkspaceHttpRequestEnableMitmProxy())
	if g.Metadata[0].Value != "after" || !g.Draft.SkipVerifyTLS || g.Draft.ProxyMode != proxyservice.SendRequestProxyModeMITM ||
		len(g.Current.Metadata) != 0 || g.Current.JSON != "" || f.dispatch.Invoke(shortcuts.RequestEditorSend) {
		t.Fatal("edits were blocked or affected the pending invocation", g.Snapshot(), g.Current)
	}
	select {
	case value := <-received:
		if value != "before" {
			t.Fatal("draft edits affected the active call's metadata", value)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server never received the original invocation")
	}
	f.click(locales.CommonCancel())
	f.waitFor("cancel unary", func() bool { return g.State.Terminal })
	if g.State.Code.Value != 1 || !f.tester.HasExactText(locales.GrpcInvoke()) || !g.Draft.SkipVerifyTLS || g.Metadata[0].Value != "after" {
		t.Fatal("cancellation did not restore Invoke", g.State, f.tester.Texts())
	}
	if g.Current.JSON != "" || len(g.Current.Metadata) != 0 || g.Current.Method != draft.Method {
		t.Fatal("terminal state must keep its method without the submitted draft")
	}
	badge := f.checkGRPCStatus(g.State.Code.Label())
	f.tester.MoveTo(badge.Center())
	f.tester.Advance(time.Second)
	if g.State.Message == "" || !f.tester.HasText(g.State.Message) {
		t.Fatal("status tooltip lost the cancellation message", f.tester.Texts())
	}
}

func TestRenderGRPCEditDuringStream(t *testing.T) {
	f, ref := newGRPCFixture(t)
	server, next := grpcReplyServer(t), grpcReplyServer(t)
	ws := f.data.Workspace
	defer ws.Cleanup()
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = server.URL, ref, "/demo.v1.Greeter/Echo"
	ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	f.click(locales.GrpcStart())
	f.waitFor("open stream", func() bool { return g.State.CanSend() })
	call := g.Call
	f.click(locales.GrpcEndpoint())
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type(strings.Replace(next.URL, "http://", "https://", 1))
	f.click(locales.GrpcTLS())
	f.click(locales.GrpcPlain())
	f.click(locales.GrpcSelectMethod())
	f.click("/demo.v1.Greeter/Next")
	target := draft.Endpoint + draft.Method
	f.checkGRPCMethod("/demo.v1.Greeter/Next", locales.GrpcUnary())
	if g.Draft.Method != "/demo.v1.Greeter/Next" || g.Draft.Endpoint != next.URL ||
		!f.tester.HasExactText(locales.GrpcActiveCall(target)) {
		t.Fatal("missing draft or active destination", g.Draft, f.tester.Texts())
	}
	// Only the original stream's input type accepts the name field.
	f.click("Code editor")
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type(`{"name":"still here"}`)
	f.tester.Key(ui.Cmd, ui.KeyEnter)
	f.waitFor("stream input", func() bool { return g.State.CanSend() && g.State.Sequence == 1 })
	if g.Call != call || g.Current.Method != draft.Method || g.Current.Endpoint != draft.Endpoint || g.Current.JSON != "" {
		t.Fatal("sending retargeted the stream or retained its initial draft", g.Current)
	}
	f.tester.SetLocale("zh-Hans")
	f.settle()
	rendertest.ShootThemes(t, f.tester, "grpc-edited-stream", f.setDark)
	f.click(locales.GrpcEnd())
	f.waitFor("original stream's reply", func() bool {
		return g.State.Terminal && strings.Contains(f.grpcRow("#1", locales.GrpcReceived()).Name, "demo.v1.Input")
	})
	if g.State.Code.Value != 0 || !f.tester.HasExactText(locales.GrpcInvoke()) ||
		f.tester.HasExactText(locales.GrpcActiveCall(target)) || g.Draft.JSON != `{"name":"still here"}` {
		t.Fatal("completion lost the draft", g.Draft, f.tester.Texts())
	}
	f.tester.SetLocale("en")
	f.settle()
	f.click("Code editor")
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type(`{"text":"next"}`)
	f.click(locales.GrpcInvoke())
	f.waitFor("new method's reply", func() bool {
		return g.State.Terminal && strings.Contains(f.grpcRow("#1", locales.GrpcReceived()).Name, "demo.v1.Other")
	})
	if g.Call == call || g.Current.Endpoint != next.URL || g.Current.Method != "/demo.v1.Greeter/Next" || g.State.Code.Value != 0 {
		t.Fatal("next invocation ignored the edits", g.Current, g.State)
	}
}

func TestRenderGRPCDiscoveryDuringCall(t *testing.T) {
	f, ref := newGRPCFixture(t)
	server := grpcReplyServer(t)
	ws := f.data.Workspace
	defer ws.Cleanup()
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, draft.Schema, draft.Method = server.URL, ref, "/demo.v1.Greeter/Echo"
	key := ws.CreateGRPCTab(draft)
	g := ws.ActiveTab().GRPC
	f.settle()
	f.click(locales.GrpcStart())
	f.waitFor("open stream", func() bool { return g.State.CanSend() })
	call := g.Call

	// Use an invalid draft target and hold delivery of the discovery error.
	g.Draft.Endpoint = "http://"
	f.publish()
	f.settle()
	start := func() {
		t.Helper()
		if err := f.tester.Click(locales.GrpcDiscover()); err != nil {
			t.Fatal(err)
		}
		if !g.Discovering || !f.tester.HasExactText(locales.GrpcCancelDiscovery()) || !f.tester.HasExactText(locales.CommonCancel()) {
			t.Fatal("missing independent cancel actions", f.tester.Texts())
		}
		f.checkGRPCStatus(locales.GrpcPending())
	}
	for _, dark := range []bool{false, true} {
		f.setDark(dark)
		rendertest.SettleTheme(f.tester)
		start()
		rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-discovery-during-call-dark-%t", dark))
		f.click(locales.GrpcCancelDiscovery())
	}
	start()
	f.click(locales.WorkspaceHttpRequestEnableMitmProxy())
	if g.Discovering || !g.State.CanSend() {
		t.Fatal("draft edit should cancel only discovery")
	}
	start()
	ws.ActivateCapture()
	f.tester.Frame()
	ws.Activate(key)
	f.settle()
	if g.Discovering || f.tester.HasExactText(locales.GrpcReflection()) {
		t.Fatal("obsolete discovery result reached the editor", f.tester.Texts())
	}
	f.click(locales.GrpcDiscover())
	if g.Discovering || g.Problem != "" || !f.tester.HasExactText(locales.GrpcReflection()) || g.Call != call {
		t.Fatal("discovery error affected the call", g.Problem, f.tester.Texts())
	}
	f.checkGRPCStatus(locales.GrpcPending())
	f.click(locales.WorkspaceHttpRequestSend())
	f.waitFor("accepted message", func() bool { return g.State.Sequence == 1 && g.State.CanSend() })
	f.click(locales.GrpcEnd())
	f.waitFor("echo after discovery", func() bool { return g.State.Terminal })
	if g.State.Code.Value != 0 || g.State.Sequence != 2 {
		t.Fatal(g.State)
	}
}

func TestGRPCTabsAndShutdown(t *testing.T) {
	f, ref := newGRPCFixture(t)
	server := grpcReplyServer(t)
	ws := f.data.Workspace
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint = server.URL
	draft.Schema = ref
	draft.Method = "/demo.v1.Greeter/Talk"
	draft.TimeoutMS = 0
	add := func() string {
		key := ws.CreateGRPCTab(draft)
		ws.InvokeGRPC(key)
		f.settle()
		return key
	}
	a, b := add(), add()
	left, right := ws.FindTab(a).GRPC.Call, ws.FindTab(b).GRPC.Call
	defer right.Close()
	if left == right {
		t.Fatal("shared call")
	}
	ws.Activate(a)
	f.settle()
	f.waitFor("connected stream", func() bool { return left.State().CanSend() })
	ws.SendGRPC(a, false)
	f.waitFor("message sent", func() bool { return left.State().Sequence == 1 })
	ws.CloseTab(a)
	f.settle()
	select {
	case <-left.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("tab close left a stream open")
	}
	if _, err := left.Snapshot(t.Context()); err == nil {
		t.Fatal("closed tab retained its result")
	}
	if right.State().Terminal {
		t.Fatal("other tab canceled")
	}
	ws.CancelGRPC(b)
	<-right.Done()
	f.settle()
	ws.InvokeGRPC(b)
	f.settle()
	next := ws.FindTab(b).GRPC.Call
	if next == right {
		t.Fatal("invocation identity reused")
	}
	ws.Cleanup()
	select {
	case <-next.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("workspace cleanup left a stream open")
	}
}
