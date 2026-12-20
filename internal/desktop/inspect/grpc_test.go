package inspect

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/keytest"
	"github.com/josexy/flowlens/internal/desktop/internal/prototest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/fs"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	historyservice "github.com/josexy/flowlens/internal/services/history_service"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func rpcFixture(t *testing.T, language string, dark bool, width int) *fixture {
	t.Helper()
	f := newFixture(t, nil, nil)
	f.tester.Close()
	root := t.TempDir()
	db, err := database.OpenAt(filepath.Join(root, "proto.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	lib, err := protoservice.New(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "chat.proto"), []byte(`syntax="proto3";
 package support.v1; message Question{int64 id=1;} message Answer{string text=1;}
 service Chat{rpc Talk(stream Question) returns (stream Answer); rpc Ask(Question) returns (Answer); rpc Watch(Question) returns (stream Answer);}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := lib.Preview(t.Context(), protoservice.NewSet("Customer support", protoservice.Source{Roots: []string{root}, Entries: []string{"chat.proto"}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lib.Commit(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	base, err := fs.GetBaseStorageDir()
	if err != nil {
		t.Fatal(err)
	}
	const key = "7509e15e-d51c-4b42-a160-fea92e16607a"
	record := func(method string, count, replies int, data ...byte) string {
		if data == nil {
			data = []byte{8, 42}
		}
		frame := append([]byte{0, 0, 0, 0, byte(len(data))}, data...)
		payload := base64.StdEncoding.EncodeToString(bytes.Repeat(frame, count))
		reply := bytes.Repeat([]byte{0, 0, 0, 0, 4, 10, 2, 'h', 'i'}, replies)
		return fmt.Sprintf(`{"startedDateTime":"2026-12-01T00:00:00Z","time":8,"request":{"url":"https://chat.test/support.v1.Chat/%s","method":"POST","httpVersion":"HTTP/2.0","headers":[{"name":"content-type","value":"application/grpc"}],"postData":{"mimeType":"application/grpc","text":"%s","_encoding":"base64"}},"response":{"status":200,"httpVersion":"HTTP/2.0","headers":[{"name":"content-type","value":"application/grpc"}],"content":{"text":"%s","encoding":"base64","size":%d,"mimeType":"application/grpc"}}}`, method, payload, base64.StdEncoding.EncodeToString(reply), len(reply))
	}
	har := fmt.Sprintf(`{"log":{"version":"1.2","entries":[%s]}}`, strings.Join([]string{
		record("Talk", 300, 1), record("Ask", 1, 1), record("Ask", 1, 1), record("Lookup", 1, 1),
		record("Watch", 1, 1), record("Watch", 1, 1, 16, 42), record("Watch", 1, 1, 8, 128),
		record("Talk", 300, 300), record("Talk", 350, 350),
		record("Ask", 1, 0, []byte{}...), record("Ask", 0, 1), record("Watch", 1, 20),
	}, ","))
	if _, err := proxyservice.ImportHARHistory(t.Context(), strings.NewReader(har), filepath.Join(base, "histories"), proxyservice.HistoryMetadata{Key: key, CreatedAt: time.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	h := historyservice.New(nil, nil)
	t.Cleanup(func() { h.Shutdown() })
	if _, err = h.ListHistoryKeys(); err != nil {
		t.Fatal(err)
	}
	entry, err := h.GetHistoryEntry(t.Context(), key, 1)
	if err != nil {
		t.Fatal(err)
	}
	f.data.entry = entry
	f.data.request = func() { t.Error("requested complete HTTP payload") }
	deps := f.panel.deps
	deps.Library = protolibrary.New(lib, f.rt.Jobs, protolibrary.Host{})
	deps.OpenGRPC = func(id uint64) GRPCSource {
		return GRPCSource{Load: func(ctx context.Context) (*proxyservice.GRPCSnapshot, error) { return h.InspectGRPC(ctx, key, id) }}
	}
	f.panel = NewPanel(f.data, deps)
	f.panel.requestTab = tabRequestBody
	i18n.SetLocaleFunc(func() string { return language })
	f.tester = rendertest.New(t, func() {
		t := apptheme.Begin(func() nui.AppConfig { return f.settings.Theme().Config })
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { f.panel.Build(t) })
		deps.Notifier.Show(t)
	}, float32(width), 840)
	f.tester.SetLocale(language)
	f.setDark(dark)
	f.settle()
	rendertest.SettleTheme(f.tester)
	return f
}

func (f *fixture) openLibrary(label string) *prototest.Window {
	f.t.Helper()
	return prototest.Open(f.t, f.panel.deps.Library, f.settings, func() { f.click(label) }, f.settle)
}

func rpcEntry(t *testing.T, f *fixture, id uint64) *proxyservice.TrafficEntry {
	t.Helper()
	snap, err := f.panel.deps.OpenGRPC(id).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	snap.Close()
	return snap.Entry
}

func selectRPC(t *testing.T, f *fixture, id uint64) {
	t.Helper()
	f.data.entry = rpcEntry(t, f, id)
	f.data.publish()
	f.settle()
}

func TestRenderGRPCUnaryHistory(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 610)
	check := func(side grpcwire.Direction, text string) *rpcList {
		t.Helper()
		c := f.panel.rpc.Peek().lists[side]
		if c == nil || c.list != nil || c.preview.Peek() == nil || c.preview.Peek().view == nil || !strings.Contains(c.preview.Peek().view.Text(), text) {
			t.Fatal("expected inline ProtoJSON in the selected direction", f.tester.Texts())
		}
		if m, ok := c.method(); !ok || m.ClientStreaming || m.ServerStreaming {
			t.Fatal("expected a matched unary method")
		}
		if c.opened.Peek() || c.detail.Peek() != nil {
			t.Fatal("browsing a unary call opened message details")
		}
		return c
	}
	for _, id := range []uint64{2, 3} {
		selectRPC(t, f, id)
		check(grpcwire.Request, "42")
	}
	left := check(grpcwire.Request, "42").preview.Peek()
	f.click(locales.DetailResponseBody())
	c := check(grpcwire.Response, "hi")
	right := c.preview.Peek()
	f.has("200/?")
	// A late status updates the response chip, leaving both previews intact.
	f.data.entry.Response.TrailerFields = []proxyservice.HTTPHeaderField{{Name: "grpc-status", Value: "0"}}
	f.data.entry.Revision++
	f.data.publish()
	f.settle()
	f.has("200/0")
	rendertest.ShootThemes(t, f.tester, "grpc-unary", f.setDark)
	f.tester.Resize(360, 660)
	f.settle()
	rendertest.Shoot(t, f.tester, "grpc-unary-narrow")
	f.click(locales.DetailWrapBody())
	f.click(locales.GrpcCopyJSON())
	if !left.view.WordWrap() || right.view.WordWrap() || f.tester.Clipboard() != left.view.Text() {
		t.Fatal("request actions crossed directions")
	}
	f.tester.Resize(1100, 840)
	f.data.entry.Response.TrailerFields = []proxyservice.HTTPHeaderField{{Name: "grpc-status", Value: "7"}, {Name: "grpc-message", Value: "access%20denied"}}
	f.data.entry.Revision++
	f.data.publish()
	f.settle()
	chip, ok := f.tester.Find("200/7")
	if !ok {
		t.Fatal("missing RPC failure", f.tester.Texts())
	}
	f.tester.MoveTo(chip.Center())
	f.tester.Advance(time.Second)
	f.has("PERMISSION_DENIED access denied")
	f.tester.MoveTo(ui.Point{X: 1, Y: 1})
	f.tester.Advance(time.Second)
	f.click(locales.DetailOverview())
	f.click(locales.GrpcCopyJSON())
	if f.tester.Clipboard() != right.view.Text() {
		t.Fatal("did not copy the reply")
	}
	f.path = filepath.Join(t.TempDir(), "response.bin")
	f.click(locales.GrpcSaveFrame())
	if len(f.picked) != 1 || f.picked[0] != "grpc-response-1.bin" {
		t.Fatal("frame name should include direction and position", f.picked)
	}
	if data, err := os.ReadFile(f.path); err != nil || string(data) != "\x00\x00\x00\x00\x04\x0a\x02hi" {
		t.Fatal(err, data)
	}
	row := c.page.Peek().rows[0]
	if row.Direction != grpcwire.Response {
		t.Fatal("expected a reply in the response pane")
	}
	keytest.TabTo(t, f.tester, locales.GrpcViewMessage())
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if !c.opened.Peek() || c.detail.Peek() == nil || c.current.Peek() != row {
		t.Fatal("explicit activation should open reply details", f.tester.Texts())
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	c.Refresh()
	f.settle()
	if check(grpcwire.Response, "hi").preview.Peek() != right {
		t.Fatal("refresh discarded the editor")
	}
}

// Model a live call with the supplied capture-time decision.
func liveRPCMatch(f *fixture, entry uint64, match protoschema.Match) {
	source := f.panel.deps.OpenGRPC
	f.panel.deps.OpenGRPC = func(id uint64) GRPCSource {
		if id != entry {
			return source(id)
		}
		load := source(id).Load
		return GRPCSource{Load: func(ctx context.Context) (*proxyservice.GRPCSnapshot, error) {
			s, err := load(ctx)
			if err == nil {
				s.Match = match
			}
			return s, err
		}}
	}
}

// Exercise the same asynchronous row action for both live and saved calls.
func (f *fixture) editRPC(id uint64) (GRPCEdit, error) {
	f.t.Helper()
	var edit GRPCEdit
	var problem error
	f.panel.deps.EditGRPC = func(e GRPCEdit) { edit = e; e.Done("grpc", nil) }
	f.panel.EditGRPCRequest("edit", id, true, func() bool { return true }, func(_ string, err error) { problem = err })
	f.settle()
	if edit.Entry == nil && problem == nil {
		f.t.Fatal("edit never finished", id)
	}
	return edit, problem
}

func TestGRPCEditSingleRequest(t *testing.T) {
	f := rpcFixture(t, "en", true, 1080)
	recorded := f.panel.rpc.Peek().match.Peek()
	liveRPCMatch(f, 2, recorded)
	for _, tc := range []struct {
		id            uint64
		method, input string
	}{
		{2, "Ask", "42"},    // live match
		{3, "Ask", "42"},    // saved call
		{6, "Watch", "{}"},  // unknown fields
		{10, "Ask", "{}"},   // framed empty input
		{12, "Watch", "42"}, // many replies
	} {
		e, err := f.editRPC(tc.id)
		if err != nil || e.Entry.ID != tc.id || e.Ref != recorded.Ref || e.Path != "/support.v1.Chat/"+tc.method ||
			!strings.Contains(e.JSON, tc.input) || e.Unknown != (tc.id == 6) {
			t.Fatalf("row %d returned %+v, %v", tc.id, e, err)
		}
	}
	for id, hint := range map[uint64]string{7: locales.GrpcDecodeFailure(), 11: locales.GrpcEmpty()} {
		if _, err := f.editRPC(id); err == nil || err.Error() != hint {
			t.Fatalf("row %d returned %v, want %s", id, err, hint)
		}
	}
	if f.panel.rpc.Peek().snapshot.Peek().Entry.ID != 1 {
		t.Fatal("editing another row replaced the inspector")
	}
}

func TestGRPCEditReleasesObsoleteRead(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 920)
	p := f.panel
	snap, err := p.deps.OpenGRPC(2).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer snap.Close()
	p.deps.OpenGRPC = func(uint64) GRPCSource {
		return GRPCSource{Load: func(context.Context) (*proxyservice.GRPCSnapshot, error) { return snap, nil }}
	}
	p.deps.EditGRPC = func(GRPCEdit) { t.Fatal("opened obsolete input") }
	current := true
	p.EditGRPCRequest("obsolete", 2, true, func() bool { return current }, func(key string, err error) {
		if key != "" || err != nil {
			t.Fatal("stale read surfaced", err)
		}
	})
	f.rt.Jobs.Wait()
	current = false
	f.settle()
	if _, err := snap.Rows(t.Context(), grpcwire.Request, 0); err == nil {
		t.Fatal("edit leaked its reader")
	}
}

func TestRenderGRPCEditShowsRequestPane(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 920)
	check := func(id uint64, hint string) {
		t.Helper()
		_, err := f.editRPC(id)
		if err == nil || err.Error() != hint {
			t.Fatal("unexpected edit result", err)
		}
		f.panel.ShowGRPCRequest()
		f.panel.deps.Notifier.Warning(err.Error())
		f.settle()
		f.has(hint)
		f.tester.Advance(300 * time.Millisecond)
	}
	selectRPC(t, f, 4)
	f.click(locales.DetailOverview())
	check(4, locales.GrpcEditConfigure())
	f.has(locales.GrpcConfigureProto())
	rendertest.Shoot(t, f.tester, "grpc-edit-configure")
	f.tester.Advance(10 * time.Second)
	f.setDark(true)
	selectRPC(t, f, 1)
	f.data.request = nil
	f.click(locales.DetailHex())
	check(1, locales.GrpcEditSelect())
	if list := f.panel.rpc.Peek().lists[grpcwire.Request]; list == nil || list.list == nil {
		t.Fatal("did not return from Hex to the request message list")
	}
	rendertest.Shoot(t, f.tester, "grpc-edit-select")
}

func TestRenderGRPCConfigureProto(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1080)
	liveRPCMatch(f, 4, protoschema.Match{State: protoschema.Unmatched})
	selectRPC(t, f, 4)
	f.click(locales.DetailResponseBody())
	c := f.panel.rpc.Peek()
	f.has(locales.GrpcConfigureProto())
	f.lacks(locales.GrpcCopyJSON())
	f.tester.Resize(520, 690)
	f.settle()
	rendertest.ShootThemes(t, f.tester, "grpc-configure", f.setDark)
	f.tester.Resize(1080, 840)
	f.click(locales.GrpcViewMessage())
	if d := c.detail.Peek(); d == nil || d.raw != "\x00\x00\x00\x00\x02\x08\x2a" || d.decoded.JSON != "" {
		t.Fatal("unresolved input should still expose the original frame", d)
	}
	f.has(locales.DetailHex())
	f.lacks(locales.GrpcFields())
	f.has(locales.GrpcSaveFrame())
	f.tester.Key(0, ui.KeyEscape)
	f.settle()

	file := filepath.Join(t.TempDir(), "lookup.proto")
	if err := os.WriteFile(file, []byte(`syntax="proto3"; package support.v1;
 message Query { int64 number=1; } message Reply { string value=1; }
 service Chat { rpc Lookup(Query) returns (Reply); }`), 0600); err != nil {
		t.Fatal(err)
	}
	c.deps.Library.Host.Pick = func(protolibrary.InputKind) ([]string, error) { return []string{file}, nil }
	library := f.openLibrary(locales.GrpcConfigureProto())
	library.Click(locales.GrpcImportFiles())
	library.Click(locales.GrpcPreview())
	if c.match.Peek().Ref.SetID != "" {
		t.Fatal("a preview applied an unconfirmed definition")
	}
	library.Close()
	f.has(locales.GrpcConfigureProto())
	library = f.openLibrary(locales.GrpcConfigureProto())
	library.Click(locales.GrpcImportFiles())
	library.Click(locales.GrpcPreview())
	library.Click(locales.GrpcCommit())
	if c.match.Peek().Ref.SetID == "" {
		t.Fatal("a successful import must resolve the open call immediately")
	}
	library.Close()
	for side, want := range []string{`"number"`, `"value"`} {
		p := c.lists[side].preview.Peek()
		if p == nil || p.view == nil || !strings.Contains(p.view.Text(), want) {
			t.Fatalf("missing %s after local match in %v", want, f.tester.Texts())
		}
	}
	if c.snapshot.Peek().Match.Ref.SetID != "" || !strings.Contains(c.decision(), locales.GrpcLocal()) {
		t.Fatal("local match must not rewrite the capture")
	}
	f.tester.Resize(520, 690)
	f.tester.MoveTo(ui.Point{X: 1, Y: 1})
	f.tester.Advance(time.Second)
	rendertest.ShootThemes(t, f.tester, "grpc-after-import", f.setDark)
	f.tester.Resize(1080, 840)
	f.settle()
	// Same set, method, message names and bytes. Only field names changed.
	// Both the hidden request and visible reply must invalidate their old documents.
	ref := c.match.Peek().Ref
	f.data.request = nil
	f.click(locales.DetailHex())
	old := c.previews[0]
	if err := os.WriteFile(file, []byte(`syntax="proto3"; package support.v1;
 message Query { int64 question_id=1; } message Reply { string answer=1; }
 service Chat { rpc Lookup(Query) returns (Reply); }`), 0600); err != nil {
		t.Fatal(err)
	}
	library = f.openLibrary(locales.GrpcLibrary())
	library.Click(locales.GrpcSources())
	library.Click(locales.CommonRefresh())
	library.Click(locales.GrpcPreview())
	rendertest.Shoot(t, library.Tester, "grpc-replace-definition")
	library.Click(locales.GrpcReplaceDefinition())
	library.Close()
	if c.match.Peek().Ref != ref || len(c.deps.Library.Sets()) != 2 {
		t.Fatal("refresh created another definition or changed the selection")
	}
	if err := f.tester.Click("gRPC"); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if old == nil || c.lists[0].preview.Peek() == old {
		t.Fatal("restored a preview from the previous definition")
	}
	f.settle()
	for side, want := range []string{`"questionId"`, `"answer"`} {
		p := c.lists[side].preview.Peek()
		if p == nil || p.view == nil || !strings.Contains(p.view.Text(), want) {
			t.Fatalf("stale preview after replacement on side %d, want %s", side, want)
		}
	}
	selectRPC(t, f, 2)
	selectRPC(t, f, 4)
	reopened := f.panel.rpc.Peek()
	if reopened.match.Peek().Ref != ref || reopened.snapshot.Peek().Match.Ref.SetID != "" {
		t.Fatal("reopening an unresolved recording should also resolve it locally")
	}
	missing := protoschema.Match{State: protoschema.Matched, Ref: protoschema.Ref{SetID: "removed"}}
	liveRPCMatch(f, 3, missing)
	selectRPC(t, f, 3)
	recovered := f.panel.rpc.Peek()
	if recovered.match.Peek().Ref == missing.Ref || recovered.snapshot.Peek().Match != missing || recovered.lists[0].preview.Peek().view == nil {
		t.Fatal("a missing recorded definition should use the unique local match")
	}
}

func TestGRPCRematchAfterBinding(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", true, 1060)
	c := f.panel.rpc.Peek()
	original := c.match.Peek()
	// Only the live stream starts with a captured match. The saved unary call uses the library.
	liveRPCMatch(f, 1, original)
	selectRPC(t, f, 2)
	c = f.panel.rpc.Peek()
	if c.lists[0].preview.Peek().view == nil {
		t.Fatal("expected a unique local match before importing another set")
	}
	file := filepath.Join(t.TempDir(), "alternate.proto")
	if err := os.WriteFile(file, []byte(`syntax="proto3"; package support.v1;
 message Query { int64 number=1; } message Reply { string value=1; }
 service Chat { rpc Ask(Query) returns (Reply); rpc Talk(stream Query) returns (stream Reply); }`), 0600); err != nil {
		t.Fatal(err)
	}
	c.deps.Library.Host.Pick = func(protolibrary.InputKind) ([]string, error) { return []string{file}, nil }
	library := f.openLibrary(locales.GrpcLibrary())
	library.Click(locales.GrpcImportFiles())
	library.Click(locales.GrpcPreview())
	library.Click(locales.GrpcCommit())
	library.Click(locales.GrpcEnableDefinition("alternate"))
	if c.match.Peek().Ref != original.Ref || c.lists[0].preview.Peek().view == nil {
		t.Fatal("disabling the conflicting definition should restore the unique match", c.match.Peek())
	}
	library.Click(locales.GrpcEnableDefinition("alternate"))
	library.Close()

	f.has(locales.GrpcAmbiguous())
	f.has(locales.GrpcConfigureProto())
	if c.match.Peek().State != protoschema.Ambiguous || c.lists[0].preview.Peek().view != nil {
		t.Fatal("ambiguous input was assigned a definition")
	}
	_, guidance := f.editRPC(2)
	if guidance == nil || guidance.Error() != locales.GrpcEditConfigure() {
		t.Fatal("ambiguous edit did not request a definition", guidance)
	}
	label, ok := f.tester.Find("/support.v1.Chat/Ask")
	if !ok {
		t.Fatal(f.tester.Texts())
	}
	f.tester.MoveTo(label.Center())
	f.tester.Advance(time.Second)
	f.has("Customer support")
	f.has("alternate")
	f.tester.MoveTo(ui.Point{X: 1, Y: 1})
	f.tester.Advance(time.Second)

	bind := func(library *prototest.Window, method string) {
		t.Helper()
		library.Click(locales.GrpcBindings())
		library.Click(locales.GrpcNewBinding())
		library.Click(locales.GrpcBindTarget())
		library.Type("https://chat.test")
		library.Click(locales.GrpcScope())
		library.Type("/support.v1.Chat/" + method)
		library.Click(locales.CommonSave())
		library.Close()
	}
	library = f.openLibrary(locales.GrpcConfigureProto())
	library.Click(locales.GrpcBindings())
	library.Click(locales.GrpcNewBinding())
	library.Click(locales.GrpcBindTarget())
	library.Type("invalid")
	catalog := c.deps.Library.Catalog()
	library.Click(locales.CommonSave())
	if c.deps.Library.Catalog() != catalog || c.match.Peek().State != protoschema.Ambiguous {
		t.Fatal("a failed binding save changed the match")
	}
	library.Click(locales.GrpcClose())
	bind(library, "Ask")
	if c.name(grpcwire.Request) != "support.v1.Query" || c.name(grpcwire.Response) != "support.v1.Reply" {
		t.Fatal("both directions must use the bound method", c.match.Peek())
	}
	// A fresh reader can still carry the original decision after the
	// user has rebound the currently visible call.
	liveRPCMatch(f, 2, original)
	edited, err := f.editRPC(2)
	if err != nil || edited.Ref != c.match.Peek().Ref || !strings.Contains(edited.JSON, `"number"`) {
		t.Fatal("row Edit ignored the displayed definition", edited.Ref)
	}

	selectRPC(t, f, 1)
	list := f.panel.rpc.Peek().lists[grpcwire.Request]
	f.click(locales.GrpcPreviousPage())
	page := list.page.Peek()
	if list.match.Peek() != original || page.start != 0 {
		t.Fatal("the captured match must take precedence on open")
	}
	first, _ := list.list.Visible()
	visible := page.rows[first+1]
	f.click(fmt.Sprintf("#%d", visible.Position))
	if d := list.detail.Peek(); d == nil || !strings.Contains(d.decoded.JSON, `"id"`) {
		t.Fatal("expected the recorded type before binding", d)
	}
	// Publish a binding while detail is mounted, as when the shared library
	// is updated from a different entry point.
	library = prototest.Open(t, list.deps.Library, f.settings, list.deps.Library.Open, f.settle)
	bind(library, "Talk")
	if list.current.Peek() != visible || list.detail.Peek() == nil || !strings.Contains(list.detail.Peek().decoded.JSON, `"number"`) {
		t.Fatal("the selected stream message did not update after saving")
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	if list.page.Peek() != page || list.snapshot.Peek().Match != original || list.match.Peek().Ref == original.Ref {
		t.Fatal("rematching changed the page or recording")
	}
	if after, _ := list.list.Visible(); after != first {
		t.Fatal("rematching moved the visible rows")
	}
	if _, ok := f.tester.AccessNamed(list.rowText(visible)); !ok {
		t.Fatal("the mounted row did not announce the new method type")
	}
	list.Refresh()
	f.settle()
	f.click(fmt.Sprintf("#%d", visible.Position))
	if d := list.detail.Peek(); d == nil || !strings.Contains(d.decoded.JSON, `"number"`) {
		t.Fatal("stream message did not follow the new binding", d)
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	selectRPC(t, f, 2)
	selectRPC(t, f, 1)
	list = f.panel.rpc.Peek().lists[grpcwire.Request]
	if list.match.Peek() != original {
		t.Fatal("rematching overwrote the captured match")
	}
	library = f.openLibrary(locales.GrpcLibrary())
	library.Click(locales.CommonSave())
	library.Close()
	if list.match.Peek() != original {
		t.Fatal("an unrelated save switched a usable recorded match")
	}
}

func TestGRPCPreviewFollowsDirection(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 960)
	selectRPC(t, f, 5)
	f.click(locales.DetailResponseBody())
	c := f.panel.rpc.Peek()
	left, right := c.lists[0], c.lists[1]
	if left.preview.Peek() == nil || left.preview.Peek().view == nil || right.preview.Peek() != nil || right.list == nil {
		t.Fatal("one reply in a declared stream must remain a list", f.tester.Texts())
	}
	// Exercise real input bytes with an unknown field and a truncated varint.
	selectRPC(t, f, 6)
	f.has(locales.GrpcUnknownFields())
	selectRPC(t, f, 7)
	f.has(locales.GrpcDecodeFailure())
	f.lacks(locales.GrpcCopyJSON())
	f.has(locales.GrpcSaveFrame())
	selectRPC(t, f, 5)
	c = f.panel.rpc.Peek()
	left, right = c.lists[0], c.lists[1]
	if p := left.preview.Peek(); p == nil || p.view == nil || !strings.Contains(p.view.Text(), "42") {
		t.Fatal("returning to a valid message did not restore the preview")
	}
	f.data.request = nil
	f.click(locales.DetailHex())
	if c.lists[0] != nil || c.lists[1] != right || right.list == nil || c.busy() {
		t.Fatal("leaving the single request interfered with the response stream")
	}
}

type grpcBodyBackend struct {
	store.TrafficBackend
	entry *proxyservice.TrafficEntry
}

func (b grpcBodyBackend) GetTraffic() []*proxyservice.TrafficEntry {
	return []*proxyservice.TrafficEntry{b.entry}
}

func (grpcBodyBackend) InspectTrafficBody(context.Context, uint64, uint64) (*proxyservice.TrafficBodyView, error) {
	return grpcTestBody(), nil
}

func grpcTestBody() *proxyservice.TrafficBodyView {
	return &proxyservice.TrafficBodyView{
		RequestBody: "\x00\x00\x00\x00\x02\x08\x2a", ResponseBody: "\x00\x00\x00\x00\x04\x0a\x02hi",
		RequestBodyBinary: true, ResponseBodyBinary: true,
	}
}

// Drive live selection and its retention deadline with the tester's clock.
func (f *fixture) mountLiveRPC(t *testing.T, subs *int) *store.TrafficStore {
	t.Helper()
	f.tester.Close()
	var traffic *store.TrafficStore
	source := f.panel.deps.OpenGRPC
	f.panel.deps.OpenGRPC = func(id uint64) GRPCSource {
		src := source(id)
		src.Subscribe = func(refresh func()) func() {
			*subs++
			off := traffic.WatchGRPC(id, 1, refresh)
			return func() { *subs--; off() }
		}
		return src
	}
	f.tester = rendertest.New(t, func() {
		traffic = store.NewTrafficStore(f.rt, grpcBodyBackend{entry: f.data.entry}, nil, ui.Current())
		traffic.Select(f.data.entry)
		traffic.SetShowDetailPanel(true)
		traffic.OnDetailReset = f.panel.Release
		f.panel.data = LiveData{Traffic: traffic}
		f.panel.Build(apptheme.Begin(func() nui.AppConfig { return f.settings.Theme().Config }))
	}, 760, 840)
	t.Cleanup(traffic.Cleanup)
	f.tester.SetLocale("zh-Hans")
	f.settle()
	return traffic
}

func TestRenderGRPCRowTransition(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(fmt.Sprintf("live=%t", live), func(t *testing.T) {
			f := rpcFixture(t, "zh-Hans", live, 760)
			selectRPC(t, f, 2)
			var traffic *store.TrafficStore
			var subs int
			if live {
				traffic = f.mountLiveRPC(t, &subs)
			}
			f.click(locales.DetailResponseBody())
			f.tester.MoveTo(ui.Point{X: 1, Y: 1})
			rendertest.SettleTheme(f.tester)
			old := f.panel.rpc.Peek()
			before := f.tester.Image()
			// Both calls carry identical messages, so even a single blank
			// frame, spinner or missing toolbar button is visible here.
			next := rpcEntry(t, f, 3)
			if live {
				traffic.DeferDetail(next)
				f.tester.Frame()
				if subs != 0 {
					t.Fatal("keyboard navigation retained a live subscription")
				}
				traffic.Select(next)
			} else {
				beginRetainedSwitch(f, next)
				f.data.pending, f.data.entry = nil, next
				f.data.publish()
			}
			f.tester.Frame()
			for step := range 5 {
				if !bytes.Equal(before.Pix, f.tester.Image().Pix) {
					t.Fatalf("gRPC panes flashed on frame %d: %v", step, f.tester.Texts())
				}
				holding := f.panel.data.RetainedDetail() != nil
				if step == 0 {
					rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-switch-live-%t-loading", live))
				}
				for _, label := range []string{locales.GrpcCopyJSON(), locales.GrpcSaveFrame()} {
					if node, ok := f.tester.AccessNamed(label); !ok || node.Disabled != holding {
						t.Fatalf("wrong action state while retaining=%t: %q", holding, label)
					}
				}
				if !holding {
					c := f.panel.rpc.Peek()
					if step == 0 || c == nil || c == old || !old.disposed || c.id != next.ID || c.busy() || c.previews[0] == nil || c.previews[1] == nil {
						t.Fatal("did not switch both decoded panes together")
					}
					if f.panel.data.BodyView() != nil {
						t.Fatal("loaded the full HTTP body for a gRPC transition")
					}
					if live && subs != 1 {
						t.Fatalf("expected one subscription after handoff, got %d", subs)
					}
					rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-switch-live-%t-ready", live))
					return
				}
				f.rt.Jobs.Wait()
				f.window.Drain()
				f.tester.Frame()
			}
			t.Fatal("ready previews did not replace the retained call")
		})
	}
}

func TestGRPCPendingRowLifecycle(t *testing.T) {
	for _, action := range []string{"expire", "close", "hide"} {
		t.Run(action, func(t *testing.T) {
			f := rpcFixture(t, "zh-Hans", false, 760)
			selectRPC(t, f, 2)
			var subs int
			traffic := f.mountLiveRPC(t, &subs)
			f.click(locales.DetailResponseBody())
			traffic.Select(rpcEntry(t, f, 3))
			f.tester.Frame()
			stale := f.panel.pendingRPC.Peek()
			if stale == nil || traffic.RetainedDetail() == nil {
				t.Fatal("clicking a gRPC row dropped the displayed panes")
			}
			f.rt.Jobs.Wait() // Supersede a snapshot already queued for delivery.
			f.tester.Advance(100 * time.Millisecond)
			traffic.Select(rpcEntry(t, f, 5))
			f.tester.Frame()
			next := f.panel.pendingRPC.Peek()
			if !stale.disposed || next == nil || next.id != 5 || subs != 1 {
				t.Fatal("the old read or subscription survived a second click")
			}
			f.rt.Jobs.Wait()
			switch action {
			case "expire":
				f.tester.Advance(store.DetailTransitionDelay - 100*time.Millisecond)
				if traffic.RetainedDetail() != nil || next.disposed || subs != 1 {
					t.Fatal("the deadline was extended or restarted the selected read")
				}
				assertLoadingIndicator(t, f, true)
				f.lacks(locales.GrpcCopyJSON())
				f.settle()
				assertLoadingIndicator(t, f, false)
				if c := f.panel.rpc.Peek(); c != next || c.previews[0] == nil || c.lists[1].list == nil {
					t.Fatal("expected the prepared request and streaming response")
				}
			case "close", "hide":
				if action == "hide" {
					traffic.SetSurfaceActive(false)
				} else {
					traffic.SetShowDetailPanel(false)
				}
				if !next.disposed || subs != 0 || f.panel.pendingRPC.Peek() != nil {
					t.Fatalf("hidden details kept a reader: disposed=%t subscriptions=%d pending=%p current=%p", next.disposed, subs, f.panel.pendingRPC.Peek(), f.panel.rpc.Peek())
				}
				f.window.Drain()
			}
			if stale.snapshot.Peek() != nil {
				t.Fatal("the superseded snapshot was published")
			}
		})
	}
}

func TestGRPCPreviewSurvivesDetailTabs(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(fmt.Sprintf("live=%t", live), func(t *testing.T) {
			f := rpcFixture(t, "zh-Hans", false, 1100)
			selectRPC(t, f, 2)
			f.data.request = nil
			f.data.body = grpcTestBody()
			f.data.publish()
			var traffic *store.TrafficStore
			subs := 0
			if live {
				traffic = f.mountLiveRPC(t, &subs)
			}
			f.settle()
			c := f.panel.rpc.Peek()
			check := func(side int, body, other string) {
				t.Helper()
				preview := c.lists[side].preview.Peek()
				preview.view.State().Select(0, 2)
				preview.view.SetWordWrap(true)
				if other == locales.DetailRaw() && side == 1 {
					// Both directions call their tab "Raw".
					var right ui.Rect
					for _, node := range f.tester.AccessAll() {
						if node.Role == ui.RoleTab && node.Name == other {
							right = node.Bounds
						}
					}
					f.tester.ClickAt(right.Center())
					f.settle()
				} else {
					f.click(other)
				}
				if live && subs != 0 {
					t.Fatal("a hidden gRPC pane kept its subscription")
				}
				if other == locales.DetailRaw() && f.panel.data.BodyView() == nil {
					t.Fatal("Raw did not request the full body")
				}
				if err := f.tester.Click(body); err != nil {
					t.Fatal(err)
				}
				f.tester.Frame()
				if f.panel.rpc.Peek() != c || c.lists[side] == nil || c.lists[side].preview.Peek() != preview || !f.tester.HasText(locales.GrpcCopyJSON()) {
					t.Fatalf("returning from %s to %s reloaded the preview: %v", other, body, f.tester.Texts())
				}
				if live && (subs != 1 || traffic.BodyView != nil) {
					t.Fatal("wrong demand after returning to gRPC", subs, traffic.BodyView)
				}
				f.settle()
				if live {
					assertPanelPayloadsReleased(t, f.panel)
				}
				if c.lists[side].preview.Peek() != preview || !preview.view.WordWrap() || preview.view.State().Cursor() != 2 {
					t.Fatal("editor state changed after returning to the body")
				}
			}
			check(0, locales.DetailRequestBody(), locales.DetailRaw())
			check(0, locales.DetailRequestBody(), locales.DetailOverview())
			check(0, "gRPC", locales.DetailHex())
			f.click(locales.DetailOverview())
			f.click(locales.DetailResponseBody())
			check(1, locales.DetailResponseBody(), locales.DetailRaw())
			check(1, locales.DetailResponseBody(), countLabel(locales.DetailResponseHeaders(), 1))
			check(1, "gRPC", locales.DetailHex())
			reply := c.lists[1]
			f.click(locales.DetailRaw())
			f.click(locales.DetailRequestBody())
			if c.lists[1] != reply || live && subs != 1 {
				t.Fatal("closing Raw interrupted the opposite pane")
			}
			f.click(locales.DetailOverview())
			f.click(countLabel(locales.DetailResponseHeaders(), 1))
			if live {
				traffic.SetShowDetailPanel(false)
			} else {
				f.panel.Release()
			}
			if !c.disposed || c.previews != [2]*rpcPreview{} || subs != 0 {
				t.Fatal("closing the panel retained the call")
			}
		})
	}
}

func TestGRPCRowSwitchDropsHiddenHex(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1200)
	selectRPC(t, f, 2)
	f.data.request = nil
	f.data.body = grpcTestBody()
	f.data.body.RequestBody = strings.Repeat("x", 1<<20)
	f.data.publish()
	f.click(locales.DetailHex())
	// The other side continues demanding both HTTP bodies during handoff.
	var right ui.Rect
	for _, node := range f.tester.AccessAll() {
		if node.Role == ui.RoleTab && node.Name == locales.DetailRaw() {
			right = node.Bounds
		}
	}
	f.tester.ClickAt(right.Center())
	f.settle()
	if f.panel.responseTab != tabResponseRaw || !viewerHoldsPayload(f.panel.requestBody) {
		t.Fatal("expected Hex and Raw")
	}
	next := rpcEntry(t, f, 3)
	beginRetainedSwitch(f, next)
	f.data.pending, f.data.entry, f.data.body = nil, next, grpcTestBody()
	f.data.publish()
	f.settle()
	f.settle()
	if f.panel.entryID != next.ID || f.panel.rpcTab[0].Peek() != rpcMessages || viewerHoldsPayload(f.panel.requestBody) {
		t.Fatal("new gRPC preview retained the previous row's HTTP viewer")
	}
}

func TestGRPCPreviewSurvivesHex(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1100)
	selectRPC(t, f, 2)
	f.data.request = nil
	f.data.body = grpcTestBody()
	f.data.publish()
	f.click(locales.DetailResponseBody())
	c := f.panel.rpc.Peek()
	snapshot := c.snapshot.Peek()
	var views [2]*rpcPreview
	for side, label := range []string{"Question", "Answer"} {
		if f.tester.HasExactText(label) {
			t.Fatal("redundant message type in body toolbar", label)
		}
		views[side] = c.lists[side].preview.Peek()
		views[side].view.State().Select(0, side+1)
		views[side].view.SetWordWrap(side == 0)
	}
	rendertest.RequireTooltip(t, f.tester, "gRPC", c.lists[0].info())
	switchNext := func(mode string) {
		t.Helper()
		for _, tab := range f.tester.AccessAll() {
			if tab.Role == ui.RoleTab && tab.Name == mode && !tab.Selected {
				f.tester.ClickAt(tab.Bounds.Center())
				f.tester.Frame() // Inspect the first frame before any job can be delivered.
				return
			}
		}
		t.Fatal("missing inactive mode", mode)
	}
	for range 2 {
		switchNext(locales.DetailHex())
		f.settle()
	}
	if c.lists != [2]*rpcList{} || c.busy() || c.release != nil {
		t.Fatal("Hex kept a hidden cursor, job or reader")
	}
	// Closing the reader runs off the UI thread. Check the actual snapshot,
	// including its frame cache, before reusing the document.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := snapshot.ReadFrame(t.Context(), views[0].row.Frame); err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("hidden preview still had a readable snapshot")
		}
		time.Sleep(time.Millisecond)
	}
	f.lacks(locales.GrpcCopyJSON())
	for side, previous := range views {
		switchNext("gRPC")
		if f.panel.rpc.Peek() != c || c.snapshot.Peek() != snapshot || c.busy() || c.lists[side] == nil || c.lists[side].preview.Peek() != previous {
			t.Fatalf("side %d reloaded its preview", side)
		}
		if previous.view.WordWrap() != (side == 0) || previous.view.State().Cursor() != side+1 {
			t.Fatalf("side %d lost wrap or selection", side)
		}
		f.settle()
	}
	// The document was restored without a reader. Details should reopen the
	// original frame even after both panes have been hidden.
	c.lists[0].open(views[0].row)
	f.settle()
	if d := c.detail.Peek(); d == nil || d.problem != "" || d.raw != f.data.body.RequestBody {
		t.Fatal("restored preview lost access to the original frame", d)
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	selectRPC(t, f, 3)
	if !c.disposed || c.previews != [2]*rpcPreview{} || f.panel.rpc.Peek().lists[0].preview.Peek() == views[0] {
		t.Fatal("a different call reused an old document")
	}
}

func TestRenderGRPCPaneDirections(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1280)
	f.tester.Resize(1280, 500)
	f.settings.ToggleTrafficDetailLayout(nil)
	f.settle()
	c := f.panel.rpc.Peek()
	snap := c.snapshot.Peek()
	f.click(locales.DetailResponseBody())
	if f.panel.rpc.Peek() != c || c.snapshot.Peek() != snap {
		t.Fatal("the second pane should reuse the current snapshot")
	}
	request, response := c.lists[grpcwire.Request], c.lists[grpcwire.Response]
	check := func(view *rpcList, direction grpcwire.Direction, count int) {
		t.Helper()
		if view == nil || view.side != direction || view.page.Peek() == nil || len(view.page.Peek().rows) != count {
			t.Fatal("unexpected direction or page size", f.tester.Texts())
		}
		for _, row := range view.page.Peek().rows {
			if row.Direction != direction {
				t.Fatalf("got %v in %v pane", row.Direction, direction)
			}
		}
	}
	check(request, grpcwire.Request, proxyservice.GRPCPageSize)
	check(response, grpcwire.Response, 1)
	prev, hasPrev := f.tester.AccessByRole(ui.RoleButton, locales.GrpcPreviousPage())
	next, hasNext := f.tester.AccessByRole(ui.RoleButton, locales.GrpcNextPage())
	span, hasSpan := f.tester.Find("45–300")
	library, hasLibrary := f.tester.AccessByRole(ui.RoleButton, locales.GrpcLibrary())
	if !hasPrev || !hasNext || !hasSpan || !hasLibrary || prev.Disabled || !next.Disabled ||
		!prev.Bounds.Contains(ui.Point{X: prev.Bounds.Center().X, Y: library.Bounds.Center().Y}) ||
		prev.Bounds.X+prev.Bounds.W > span.X || span.X+span.W > next.Bounds.X || next.Bounds.X+next.Bounds.W > library.Bounds.X {
		t.Fatal("paging should precede the library in the body toolbar", prev, span, next, library)
	}
	rendertest.ShootThemes(t, f.tester, "grpc-body-directions", f.setDark)
	f.click(locales.GrpcPreviousPage())
	firstPage := request.page.Peek()
	if firstPage.start != 0 {
		t.Fatal("request pane did not move to the first page")
	}
	rendertest.RequireTooltip(t, f.tester, "1–256", "1–256 / 300   +44")
	for _, label := range []string{locales.DetailRequestSize() + " (300) · Question", locales.DetailResponseSize() + " (1) · Answer"} {
		if f.tester.HasExactText(label) {
			t.Fatal("redundant stream summary in the body toolbar", label)
		}
	}
	response.jump()
	c.Refresh()
	f.settle()
	if request.page.Peek() != firstPage || response.page.Peek().start != 0 {
		t.Fatal("jumping to the latest reply or refreshing moved the request page")
	}
	check(response, grpcwire.Response, 1)
	selectRPC(t, f, 2)
	c = f.panel.rpc.Peek()
	check(c.lists[grpcwire.Request], grpcwire.Request, 1)
	check(c.lists[grpcwire.Response], grpcwire.Response, 1)
	f.lacks(locales.GrpcPreviousPage())
	f.lacks(locales.GrpcNextPage())
	if c.opened.Peek() {
		t.Fatal("switching calls opened a message")
	}
}

func TestGRPCIndependentMessagePositions(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1100)
	f.click(locales.DetailOverview())
	source := f.panel.deps.OpenGRPC
	subscriptions := 0
	f.panel.deps.OpenGRPC = func(id uint64) GRPCSource {
		return GRPCSource{Load: source(id).Load, Subscribe: func(func()) func() {
			subscriptions++
			return func() { subscriptions-- }
		}}
	}
	f.click(locales.DetailResponseBody())
	f.click(locales.DetailRequestBody())
	c := f.panel.rpc.Peek()
	left, right := c.lists[grpcwire.Request], c.lists[grpcwire.Response]
	if subscriptions != 1 || left.side != grpcwire.Request || right.side != grpcwire.Response {
		t.Fatal("expected separate message directions on one subscription")
	}
	reply := right.page.Peek().rows[0]
	if reply.Direction != grpcwire.Response {
		t.Fatal(reply)
	}
	if reply.Position != 1 || !strings.HasPrefix(c.rowText(reply), "#1  ") || c.Count(grpcwire.Response) != 1 {
		t.Fatal("reply numbering included sent requests", c.rowText(reply))
	}
	left.open(reply)
	if c.opened.Peek() {
		t.Fatal("a response opened from the request pane")
	}
	f.click("#1")
	f.has(locales.GrpcMessage() + " #1")
	f.lacks("#301")
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	left.jump()
	right.jump()
	c.Refresh()
	c.Refresh()
	f.settle()
	if c.busy() || c.again || left.side != grpcwire.Request || right.side != grpcwire.Response {
		t.Fatal("lost refresh or changed message direction")
	}
	reply = right.page.Peek().rows[0]
	if reply.Direction != grpcwire.Response || reply.Position != 1 {
		t.Fatal("unexpected reply position", reply)
	}
	f.click(locales.DetailOverview())
	if c.lists[grpcwire.Request] != nil || subscriptions != 1 || right.page.Peek().rows[0] != reply {
		t.Fatal("closing one list disrupted the other")
	}
	f.click("#1")
	if !c.opened.Peek() || c.current.Peek() != reply {
		t.Fatal("response detail unavailable after closing the request pane")
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	f.click(countLabel(locales.DetailResponseHeaders(), 1))
	if subscriptions != 0 || !c.disposed {
		t.Fatal("last list did not release the conversation")
	}
}

func TestGRPCMessageReopensAfterLanguageChange(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1100)
	// Both live capture and history show the close button beside the response tabs.
	f.panel.OnClose = func() {}
	selectRPC(t, f, 5)
	f.click(locales.DetailResponseBody())
	for _, lang := range []string{"zh-Hans", "en", "zh-Hans"} {
		f.tester.SetLocale(lang)
		f.settle()
		f.has(locales.DetailClosePanel())
		f.click("#1")
		f.has(locales.GrpcMessage() + " #1")
		f.has("#1  text")
		f.tester.Key(0, ui.KeyEscape)
		f.tester.Advance(time.Second)
		f.settle()
		f.lacks(locales.GrpcMessage() + " #1")
	}
}

func TestGRPCStreamRestoresPositionAndSelection(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1100)
	selectRPC(t, f, 8)
	f.data.request = nil
	f.click(locales.DetailResponseBody())
	f.click(locales.GrpcPreviousPage())
	c := f.panel.rpc.Peek()
	type position struct {
		start uint64
		row   proxyservice.GRPCRow
		y     float32
	}
	choose := func(list *rpcList, distance float32) position {
		t.Helper()
		if !list.list.ScrollBy(distance) {
			t.Fatal("could not scroll", list.side)
		}
		f.settle()
		first, _ := list.list.Visible()
		page := list.page.Peek()
		row := page.rows[first+2]
		item, ok := f.tester.AccessByRole(ui.RoleListItem, list.rowText(row))
		if !ok {
			t.Fatal("missing message", row)
		}
		f.tester.ClickAt(item.Bounds.Center())
		f.settle()
		if !list.opened.Peek() || list.current.Peek() != row {
			t.Fatal("wrong message opened", row)
		}
		f.tester.Key(0, ui.KeyEscape)
		f.settle()
		return position{page.start, row, item.Bounds.Y}
	}
	left := choose(c.lists[0], -673)
	right := choose(c.lists[1], -1237)
	check := func(want position) {
		t.Helper()
		list := f.panel.rpc.Peek().lists[want.row.Direction]
		item, ok := f.tester.AccessByRole(ui.RoleListItem, list.rowText(want.row))
		if !ok || !item.Selected || item.Bounds.Y != want.y || list.page.Peek().start != want.start || list.opened.Peek() {
			t.Fatalf("lost position %+v, got page %d, selected %q, y %v", want, list.page.Peek().start, list.selected.Peek(), item.Bounds.Y)
		}
	}
	check(left)
	check(right)
	f.click(locales.DetailHex())
	check(right)
	f.click("gRPC")
	check(left)
	f.click(locales.DetailRaw())
	f.click(countLabel(locales.DetailResponseHeaders(), 1))
	if !c.disposed {
		t.Fatal("hidden lists kept their old reader")
	}
	f.click(locales.DetailRequestBody())
	f.click(locales.DetailResponseBody())
	check(left)
	check(right)
	// Only the request pane resumes following. Simulate another 50 frames
	// in both directions while the reader is closed.
	f.click(locales.GrpcLatest())
	f.click(locales.DetailOverview())
	f.click(countLabel(locales.DetailResponseHeaders(), 1))
	source := f.panel.deps.OpenGRPC
	f.panel.deps.OpenGRPC = func(id uint64) GRPCSource {
		load := source(9).Load
		return GRPCSource{Load: func(ctx context.Context) (*proxyservice.GRPCSnapshot, error) {
			g, err := load(ctx)
			if err == nil {
				g.Entry.ID = id
			}
			return g, err
		}}
	}
	f.click(locales.DetailResponseBody())
	f.click(locales.DetailRequestBody())
	check(right)
	request := f.panel.rpc.Peek().lists[0]
	if request.page.Peek().start != latestStart(350) || !request.atEnd(request.snapshot.Peek()) {
		t.Fatal("request pane stopped following the stream")
	}
	f.panel.deps.OpenGRPC = source
	selectRPC(t, f, 9)
	for _, list := range f.panel.rpc.Peek().lists {
		if list.selected.Peek() != "" || !list.atEnd(list.snapshot.Peek()) {
			t.Fatal("position leaked into a different call")
		}
	}
}

func TestGRPCStreamRestoresLiveWorkspace(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1100)
	traffic := store.NewTrafficStore(f.rt, grpcBodyBackend{entry: f.data.entry}, nil, nil)
	t.Cleanup(traffic.Cleanup)
	traffic.Select(f.data.entry)
	traffic.SetShowDetailPanel(true)
	traffic.OnDetailReset = f.panel.Release
	f.panel.data = LiveData{Traffic: traffic}
	f.remount(t)
	f.tester.SetLocale("zh-Hans")
	f.settle()
	list := f.panel.rpc.Peek().lists[0]
	list.list.Focus()
	f.tester.Key(0, ui.KeyEnd)
	f.tester.Frame()
	// The last message is partially visible, but the viewport is off the end.
	list.list.ScrollBy(-7)
	f.settle()
	y, key := list.scroll.Y(), list.selected.Peek()
	if list.atEnd(list.snapshot.Peek()) || key == "" {
		t.Fatal("expected a selection just above the end")
	}
	check := func() {
		t.Helper()
		current := f.panel.rpc.Peek().lists[0]
		if current.scroll.Y() != y || current.selected.Peek() != key {
			t.Fatalf("got %q at %v, want %q at %v", current.selected.Peek(), current.scroll.Y(), key, y)
		}
	}
	f.click(locales.DetailRaw())
	f.click(locales.DetailRequestBody())
	check()
	traffic.SetSurfaceActive(false)
	if f.panel.rpc.Peek() != nil {
		t.Fatal("background capture retained its reader")
	}
	traffic.SetSurfaceActive(true)
	f.remount(t)
	f.tester.SetLocale("zh-Hans")
	f.settle()
	check()
	traffic.SetShowDetailPanel(false)
	if f.panel.rpcPositions != (GRPCPositions{}) || f.panel.rpc.Peek() != nil {
		t.Fatal("closing the selection retained the reader or list navigation")
	}
}

func TestGRPCMessageAndAnchor(t *testing.T) {
	f := rpcFixture(t, "en", false, 1020)
	c := f.panel.rpc.Peek().lists[grpcwire.Request]
	if !c.atEnd(c.snapshot.Peek()) {
		t.Fatal("initially away from latest")
	}
	c.list.ScrollBy(-180)
	f.settle()
	if c.atEnd(c.snapshot.Peek()) {
		t.Fatal("scroll did not detach")
	}
	first, _ := c.list.Visible()
	c.Refresh()
	f.settle()
	if n, _ := c.list.Visible(); n != first {
		t.Fatal(first, n)
	}
	c.jump()
	f.settle()
	if !c.atEnd(c.snapshot.Peek()) {
		t.Fatal("jump failed")
	}
	c.open(c.page.Peek().rows[1])
	f.settle()
	if d := c.detail.Peek(); d == nil || !strings.Contains(d.decoded.JSON, "42") {
		t.Fatal(d)
	}
	f.path = filepath.Join(t.TempDir(), "first.bin")
	c.saveFrame(c.current.Peek())
	f.settle()
	before, err := os.ReadFile(f.path)
	if err != nil || !bytes.Equal(before, []byte{0, 0, 0, 0, 2, 8, 42}) {
		t.Fatal(err, before)
	}
	prior := c.current.Peek()
	// A later selection must retire any decode still awaiting delivery.
	c.open(c.page.Peek().rows[2])
	f.tester.Frame()
	f.rt.Jobs.Wait()
	c.open(prior)
	f.tester.Frame()
	f.settle()
	if c.current.Peek() != prior || c.detail.Peek() == nil || !strings.Contains(c.detail.Peek().decoded.JSON, "42") {
		t.Fatal("stale decode")
	}
	f.path = filepath.Join(t.TempDir(), "second.bin")
	c.saveFrame(c.current.Peek())
	f.settle()
	if b, err := os.ReadFile(f.path); err != nil || !bytes.Equal(b, before) {
		t.Fatal(err, b)
	}
	rendertest.Shoot(t, f.tester, "grpc-message-en")
}
func TestGRPCInspectionCanceledAfterSwitch(t *testing.T) {
	f := rpcFixture(t, "en", false, 760)
	c := f.panel.rpc.Peek()
	start, release := make(chan struct{}), make(chan struct{})
	c.src.Load = func(ctx context.Context) (*proxyservice.GRPCSnapshot, error) {
		close(start)
		<-release
		return nil, fmt.Errorf("obsolete")
	}
	c.Refresh()
	<-start
	f.data.entry = nil
	f.data.publish()
	f.tester.Frame()
	close(release)
	f.settle()
	if !c.disposed || c.problem.Peek() != "" {
		t.Fatal("accepted a previous frame")
	}
}

func TestRenderGRPCBodyTabs(t *testing.T) {
	f := rpcFixture(t, "zh-Hans", false, 1260)
	f.tester.Resize(1260, 500)
	f.settings.ToggleTrafficDetailLayout(nil)
	f.settle()
	f.click(locales.DetailOverview())
	f.click(locales.DetailResponseBody())
	grpc, ok := f.tester.Find("gRPC")
	hex, found := f.tester.Find(locales.DetailHex())
	if !ok || !found || grpc.X >= hex.X || grpc.Center().Y != hex.Center().Y {
		t.Fatalf("expected adjacent gRPC and Hex modes, got %v and %v", grpc, hex)
	}
	requested := false
	f.data.request = func() { requested = true }
	f.data.loading = true
	f.click(locales.DetailHex())
	if !requested || f.panel.rpc.Peek() != nil {
		t.Fatal("Hex should release the last conversation and request the body")
	}
	f.data.publish()
	f.settle()
	f.has("gRPC")
	f.has(locales.DetailHex())
	const request = "\x00\x00\x00\x00\x02\x08\x2a"
	const response = "\x00\x00\x00\x00\x04\x0a\x02hi"
	f.data.loading = false
	f.data.body = &proxyservice.TrafficBodyView{RequestBody: strings.Repeat(request, 300), ResponseBody: response}
	f.data.publish()
	f.settle()
	f.click(locales.DetailRequestBody())
	if f.panel.rpc.Peek() == nil || f.panel.responseBody.hex.body != response {
		t.Fatal("request conversation and response Hex must coexist")
	}
	tabs := map[string]int{}
	for _, node := range f.tester.AccessAll() {
		if node.Role == ui.RoleTab {
			tabs[node.Name]++
		}
	}
	if tabs["gRPC"] != 2 || tabs[locales.DetailHex()] != 2 {
		t.Fatalf("expected one gRPC and one Hex tab per pane, got %v", tabs)
	}
	rendertest.ShootThemes(t, f.tester, "grpc-body-tabs", f.setDark)
	f.click(locales.DetailSaveBody())
	f.click(locales.DetailHex())
	if f.panel.rpc.Peek() != nil || f.panel.requestBody.hex.body != f.data.body.RequestBody {
		t.Fatal("request Hex did not show the full stream")
	}
	next := *f.data.entry
	next.ID++
	if f.panel.wantHTTPBody(&next) {
		t.Fatal("Hex on this entry should not preload the next conversation")
	}
	f.click(locales.DetailSaveBody())
	if len(f.saved) != 2 || f.saved[0].Body != response || f.saved[1].Body != f.data.body.RequestBody {
		t.Fatal("saved body did not match the selected side")
	}
	f.click("gRPC")
	if f.panel.rpc.Peek() == nil || f.panel.responseBody.hex.body != response {
		t.Fatal("switching the request back to gRPC changed the response")
	}
	f.data.body.ResponseBody = ""
	f.data.body.ResponseBodyUnavailable = true
	f.data.publish()
	f.settle()
	f.has(locales.DetailBodyUnavailable())
	f.data.body.ResponseBodyUnavailable = false
	f.data.publish()
	f.settle()
	f.has(locales.DetailBodyEmpty())
}

func TestRenderGRPCInspection(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-%v", lang, dark), func(t *testing.T) {
				width := 610
				if dark {
					width = 416
				}
				f := rpcFixture(t, lang, dark, width)
				c := f.panel.rpc.Peek().lists[grpcwire.Request]
				if c == nil || c.snapshot.Peek() == nil || c.list == nil {
					t.Fatal(f.tester.Texts())
				}
				label, ok := f.tester.Find("gRPC")
				if !ok {
					t.Fatal("missing gRPC tab", f.tester.Texts())
				}
				f.tester.MoveTo(label.Center())
				f.tester.Advance(time.Second)
				f.has("/support.v1.Chat/Talk")
				f.has("support.v1.Question")
				f.has(locales.GrpcDuplex())
				f.has(locales.GrpcLocal() + " · Customer support")
				f.has("https://chat.test:443")
				f.tester.MoveTo(ui.Point{X: 1, Y: 1})
				f.tester.Advance(time.Second)
				if c.side != grpcwire.Request || c.page.Peek().start != 44 || len(c.page.Peek().rows) != 256 {
					t.Fatal(c.page.Peek())
				}
				rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-inspect-%s-%v", lang, dark))
				f.click(locales.GrpcPreviousPage())
				if c.page.Peek().start != 0 {
					t.Fatal("previous page")
				}
				f.click(locales.GrpcLatest())
				// In English both top-level tabs are labeled Body.
				var responseTab ui.Rect
				for _, node := range f.tester.AccessAll() {
					if node.Role == ui.RoleTab && node.Name == locales.DetailResponseBody() {
						responseTab = node.Bounds
					}
				}
				f.tester.ClickAt(responseTab.Center())
				f.settle()
				c = c.lists[grpcwire.Response]
				if c == nil || c.page.Peek() == nil || c.page.Peek().rows[0].Position != 1 {
					t.Fatal("copied order")
				}
				c.list.Focus()
				f.tester.Key(0, ui.KeyDown)
				f.tester.Frame()
				if row, ok := f.tester.AccessByRole(ui.RoleListItem, c.rowText(c.page.Peek().rows[0])); !ok || !row.Focused || !row.Selected {
					t.Fatal("reply did not receive focus and selection", row)
				}
				rendertest.RequireTextInk(t, f.tester, "#1", dark)
				rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-selected-%s-%v", lang, dark))
				f.tester.Key(0, ui.KeyEnter)
				f.settle()
				if d := c.detail.Peek(); d == nil || !strings.Contains(d.decoded.JSON, "hi") {
					t.Fatal(d, f.tester.Texts())
				}
				f.has(locales.GrpcMessage() + " #1")
				f.tester.Advance(time.Second)
				rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-detail-%s-%v", lang, dark))
				f.has(locales.GrpcFields())
				f.has("ProtoJSON")
				f.has(locales.DetailHex())
				f.click("#1  text")
				rendertest.RequireTextInk(t, f.tester, "#1  text", dark)
				f.click("ProtoJSON")
				f.settings.BeginEdit()
				f.settings.Draft.CommonConfig.CodeFontSize = 19
				f.settings.PreviewDraftAppearance()
				f.settle()
				rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-json-%s-%v", lang, dark))
				f.settings.EndEdit()
				f.settle()
				f.click(locales.DetailHex())
				f.tester.Key(0, ui.KeyEscape)
				f.settle()
				if c.opened.Peek() {
					t.Fatal("detail stayed open")
				}
				library := f.openLibrary(locales.GrpcLibrary())
				if !library.HasText(locales.GrpcImportFiles()) || f.tester.HasText(locales.GrpcImportFiles()) {
					t.Fatal("Proto Library should open in its own window")
				}
				library.Close()
				f.tester.MoveTo(ui.Point{X: 1, Y: 1})
				f.tester.Advance(time.Second)
				selectRPC(t, f, 2)
				f.has(locales.GrpcCopyJSON())
				rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-inline-%s-%v", lang, dark))
				f.data.entry = nil
				f.data.publish()
				f.settle()
				if !c.disposed && f.panel.rpc.Peek() != nil {
					t.Fatal("hidden view kept its reader")
				}
			})
		}
	}
}
