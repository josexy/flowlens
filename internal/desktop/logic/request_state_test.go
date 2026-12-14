package logic

import (
	"errors"
	"math"
	"testing"

	apicollectionservice "github.com/josexy/flowlens/internal/services/api_collection_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

func savedHTTP() *apicollectionservice.SavedHTTPRequest {
	return &apicollectionservice.SavedHTTPRequest{Method: "GET", URL: "https://example.test/", BodyType: "none", ProxyMode: "none"}
}

func httpTab(state *HTTPEditorState) *WorkspaceTab {
	return &WorkspaceTab{Key: "http-request:1", Type: TabTypeHTTPRequest, Closable: true, HTTP: state}
}

func wsTab(state *WebSocketClientState) *WorkspaceTab {
	return &WorkspaceTab{Key: "websocket-client:1", Type: TabTypeWebSocketClient, Closable: true, WebSocket: state}
}

func TestGRPCFinalStatusSupersedesRejectedInput(t *testing.T) {
	g := GRPCEditorState{Problem: "invalid input"}
	if got := g.ErrorDetails(); got != g.Problem {
		t.Fatal(got)
	}
	g.State.Terminal = true
	g.State.Code.Add("7")
	if got := g.ErrorDetails(); got != "7 PERMISSION_DENIED" {
		t.Fatal("an earlier input error masked the final status", got)
	}
	g.State.Message = "denied"
	if got := g.ErrorDetails(); got != g.State.Message {
		t.Fatal(got)
	}
}

func TestTrafficEditRejectsMissingBodiesAndKeepsEmptyOnes(t *testing.T) {
	entry := &TrafficEntry{ID: 1, Method: "POST", URL: "https://example.test/", Host: "example.test", Request: &proxyservice.HTTPMessage{HeaderFields: []HeaderField{}}}
	body := &proxyservice.TrafficBodyView{RequestBodyUnavailable: true}
	if _, err := HTTPEditorStateFromTraffic(DraftHistoryEdit, entry, body, ""); !errors.Is(err, ErrRequestBodyUnavailable) {
		t.Fatal(err)
	}
	body.RequestBodyUnavailable = false
	state, err := HTTPEditorStateFromTraffic(DraftHistoryEdit, entry, body, "")
	if err != nil || state.RequestBodyText != "" {
		t.Fatal(err)
	}
}

func TestTLSVerificationIsPerTabAndSaved(t *testing.T) {
	state := BuildEmptyHTTPEditorState(DraftNew)
	other := BuildEmptyHTTPEditorState(DraftNew)
	tab := httpTab(state)
	if state.Settings.SkipVerifyTLS || HasMeaningfulRequestDraft(tab) {
		t.Fatal("default")
	}
	initial := RequestSnapshotOf(tab)
	state.Settings.SkipVerifyTLS = true
	if other.Settings.SkipVerifyTLS || !HasMeaningfulRequestDraft(tab) || RequestSnapshotOf(tab).Equal(initial) {
		t.Fatal("per tab")
	}
	for _, skip := range []bool{true, false} {
		state.Settings.SkipVerifyTLS = skip
		saved := BuildSavedHTTPRequest(state)
		if saved.SkipVerifyTLS != skip || BuildHTTPEditorStateFromSaved(saved, "Saved").Settings.SkipVerifyTLS != skip {
			t.Fatal("restore")
		}
		other.Settings.SkipVerifyTLS = !skip
		ApplySavedHTTPRequest(other, saved, "Saved")
		if other.Settings.SkipVerifyTLS != skip {
			t.Fatal("apply")
		}
	}
	if !RequestSnapshotOf(tab).Equal(initial) {
		t.Fatal("snapshot")
	}
}

func TestLegacyAndTrafficDraftsVerifyTLSAndDisableRedirects(t *testing.T) {
	legacy := savedHTTP()
	restored := BuildHTTPEditorStateFromSaved(legacy, "Legacy")
	if restored.Settings.SkipVerifyTLS || restored.Settings.MaxRedirects != 0 {
		t.Fatal("legacy")
	}
	restored.Settings.SkipVerifyTLS, restored.Settings.MaxRedirects = true, 12
	ApplySavedHTTPRequest(restored, legacy, "Legacy")
	if restored.Settings.SkipVerifyTLS || restored.Settings.MaxRedirects != 0 {
		t.Fatal("reapply")
	}
	draft, _ := HTTPEditorStateFromTraffic(DraftCaptureEdit, &TrafficEntry{ID: 1, Method: "GET", URL: "https://example.test/", Request: &proxyservice.HTTPMessage{HeaderFields: []HeaderField{}}}, nil, "")
	if draft.Settings.SkipVerifyTLS || draft.Settings.MaxRedirects != 0 {
		t.Fatal("traffic")
	}
}

func TestRedirectLimitsSavedAndDirty(t *testing.T) {
	state := BuildEmptyHTTPEditorState(DraftNew)
	other := BuildEmptyHTTPEditorState(DraftNew)
	tab := httpTab(state)
	initial := RequestSnapshotOf(tab)
	for _, limit := range []int{1, 12, 0} {
		state.Settings.MaxRedirects = limit
		if other.Settings.MaxRedirects != 0 || HasMeaningfulRequestDraft(tab) != (limit > 0) || (RequestSnapshotOf(tab).Equal(initial)) != (limit == 0) {
			t.Fatalf("limit %d", limit)
		}
		saved := BuildSavedHTTPRequest(state)
		restored := BuildHTTPEditorStateFromSaved(saved, "Saved")
		if saved.MaxRedirects != limit || restored.Settings.MaxRedirects != limit {
			t.Fatal("saved")
		}
	}
}

func TestRedirectInputNormalization(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), -1, math.Inf(-1)} {
		if NormalizeHTTPMaxRedirects(value) != 0 {
			t.Fatal(value)
		}
	}
	if NormalizeHTTPMaxRedirects(1.8) != 1 || NormalizeHTTPMaxRedirects(12) != 12 {
		t.Fatal("whole")
	}
}

func TestWebSocketTLSIsPerTabAndSaved(t *testing.T) {
	state := BuildEmptyWebSocketClientState(DraftNew)
	other := BuildEmptyWebSocketClientState(DraftNew)
	tab := wsTab(state)
	if HasMeaningfulRequestDraft(tab) {
		t.Fatal("default")
	}
	initial := RequestSnapshotOf(tab)
	state.Settings.SkipVerifyTLS = true
	if other.Settings.SkipVerifyTLS || !HasMeaningfulRequestDraft(tab) || RequestSnapshotOf(tab).Equal(initial) {
		t.Fatal("per tab")
	}
	for _, skip := range []bool{true, false} {
		state.Settings.SkipVerifyTLS = skip
		saved := BuildSavedWebSocketRequest(state)
		if BuildWebSocketClientStateFromSaved(saved, "Saved").Settings.SkipVerifyTLS != skip {
			t.Fatal("restore")
		}
		other.Settings.SkipVerifyTLS = !skip
		ApplySavedWebSocketRequest(other, saved, "Saved")
		if other.Settings.SkipVerifyTLS != skip {
			t.Fatal("apply")
		}
	}
	if !RequestSnapshotOf(tab).Equal(initial) {
		t.Fatal("snapshot")
	}
}

func TestWebSocketLegacyAndTrafficVerifyTLS(t *testing.T) {
	legacy := &apicollectionservice.SavedWebSocketRequest{URL: "wss://example.test/", DraftType: "text", ProxyMode: "none"}
	restored := BuildWebSocketClientStateFromSaved(legacy, "Legacy")
	if restored.Settings.SkipVerifyTLS {
		t.Fatal("legacy")
	}
	draft := WebSocketClientStateFromTraffic(DraftHistoryEdit, &TrafficEntry{ID: 1, URL: "wss://example.test/", Request: &proxyservice.HTTPMessage{HeaderFields: []HeaderField{}}}, "")
	if draft.Settings.SkipVerifyTLS {
		t.Fatal("traffic")
	}
}

func TestInlineScriptSavedDisabled(t *testing.T) {
	state := BuildEmptyHTTPEditorState(DraftNew)
	tab := httpTab(state)
	if state.PluginsEnabled || state.InlineScriptEnabled || HasMeaningfulRequestDraft(tab) {
		t.Fatal("default")
	}
	state.InlineScriptSource = "def onRequest(context, request):\n    return request\n"
	if !HasMeaningfulRequestDraft(tab) {
		t.Fatal("dirty")
	}
	saved := BuildSavedHTTPRequest(state)
	restored := BuildHTTPEditorStateFromSaved(saved, "Saved")
	if restored.InlineScriptSource != state.InlineScriptSource || restored.InlineScriptEnabled || restored.PluginsEnabled {
		t.Fatal("restore")
	}
}

func TestLegacyAndEmptySavedScripts(t *testing.T) {
	if BuildHTTPEditorStateFromSaved(savedHTTP(), "Legacy").InlineScriptSource != DefaultHTTPRequestPythonScript {
		t.Fatal("legacy")
	}
	empty := ""
	request := savedHTTP()
	request.InlineScriptSource = &empty
	if state := BuildHTTPEditorStateFromSaved(request, "Empty"); state.InlineScriptSource != "" || state.InlineScriptEnabled {
		t.Fatal("empty")
	}
}

func TestDraftCacheCleanupClearsOnlyManagedReferences(t *testing.T) {
	http := BuildEmptyHTTPEditorState(DraftCaptureEdit)
	http.RequestBodyType, http.RequestBodyText = BodyTypeFile, "keep hidden text body"
	http.RequestBodyFile = &RequestFileValue{Path: "c:/FLOWLENS/request-draft-cache/recovered/body.bin", Name: "body.bin", Size: 10}
	http.RequestBodyFormData = []FormDataItem{
		{ID: "cached-row", Enabled: true, Name: "cached", ItemType: "file", Value: "keep row value", File: &RequestFileValue{Path: `C:\FlowLens\request-draft-cache\multipart\upload.bin`}},
		{ID: "managed-row", Enabled: true, Name: "managed", ItemType: "file", File: &RequestFileValue{Path: "C:/FlowLens/api-collection-files/managed.bin"}},
		{ID: "external-row", Enabled: true, Name: "external", ItemType: "file", File: &RequestFileValue{Path: "C:/FlowLens/request-draft-cache-old/external.bin"}},
	}
	ws := BuildEmptyWebSocketClientState(DraftHistoryEdit)
	ws.DraftType, ws.DraftText = "binary-file", "keep websocket text draft"
	ws.DraftFile = &RequestFileValue{Path: "C:/FlowLens/request-draft-cache/../request-draft-cache/ws.bin"}
	tabs := []*WorkspaceTab{httpTab(http), wsTab(ws)}
	if got := ClearRequestDraftCacheFileReferences(tabs, `C:\FlowLens\request-draft-cache`); got != 3 {
		t.Fatal(got)
	}
	if http.RequestBodyFile != nil || http.RequestBodyText != "keep hidden text body" || http.RequestBodyFormData[0].File != nil || http.RequestBodyFormData[0].Value != "keep row value" {
		t.Fatalf("%+v", http)
	}
	if http.RequestBodyFormData[1].File == nil || http.RequestBodyFormData[2].File == nil {
		t.Fatal("kept files")
	}
	if ws.DraftFile != nil || ws.DraftType != "binary-file" || ws.DraftText != "keep websocket text draft" {
		t.Fatalf("%+v", ws)
	}
}

func TestQueryRows(t *testing.T) {
	rows := ParseRequestQueryRows("https://a.test/p?x=1&y=a+b%21#frag")
	if len(rows) != 2 || rows[1].Value != "a b!" {
		t.Fatalf("%+v", rows)
	}
	if got := ReplaceRequestURLQuery("https://a.test/p?old=1#frag", []EditableRow{{Key: " k ", Value: "a b~*", Enabled: true}, {Key: "off", Value: "x"}}); got != "https://a.test/p?k=a%20b%7E*#frag" {
		t.Fatal(got)
	}
	query := SerializeRequestQueryRows([]EditableRow{{Key: "a b+", Value: " c +中%20", Enabled: true}})
	if query != "a%20b%2B=%20c%20%2B%E4%B8%AD%2520" {
		t.Fatal("query must distinguish spaces, plus signs, and literal escapes", query)
	}
	if decoded := DecodeQuery(query); len(decoded) != 1 || decoded[0].Name != "a b+" || decoded[0].Value != " c +中%20" {
		t.Fatalf("query value changed during encoding: %+v", decoded)
	}
	if got := ReplaceRequestURLQuery("https://a.test/p?old=1", nil); got != "https://a.test/p" {
		t.Fatal(got)
	}
	if CountRequestQueryRows([]EditableRow{{Key: "a", Enabled: true}, {Key: " "}, {Key: "b"}}) != 1 {
		t.Fatal("count")
	}
	if got := ParseRequestQueryRows("https://a.test/#?x=1"); len(got) != 1 || got[0].Key != "" {
		t.Fatalf("%+v", got)
	}
}

func TestRestoredURLKeepsItsQuery(t *testing.T) {
	request := savedHTTP()
	request.URL = "https://a.test/p"
	request.Params = []*apicollectionservice.SavedKeyValue{{Key: "q", Value: "1", Enabled: true}}
	if got := BuildHTTPEditorStateFromSaved(request, "x").URL; got != "https://a.test/p?q=1" {
		t.Fatal(got)
	}
	request.URL = "https://a.test/p?z=2"
	if got := BuildHTTPEditorStateFromSaved(request, "x").URL; got != "https://a.test/p?z=2" {
		t.Fatal(got)
	}
}

func TestBodyRecovery(t *testing.T) {
	state := BuildEmptyHTTPEditorState(DraftCaptureEdit)
	ApplyRequestBodyRecovery(state, &proxyservice.RequestBodyRecoveryResult{BodyType: BodyTypeURLEncoded, URLEncoded: []*proxyservice.SendRequestURLEncodedItem{{Enabled: true, Name: "a", Value: "1"}}})
	if state.RequestBodyType != BodyTypeURLEncoded || state.RequestBodyURLEncoded[0].Key != "a" || len(state.RequestBodyFormData) != 1 {
		t.Fatalf("%+v", state)
	}
}

func TestDeriveTabTitle(t *testing.T) {
	for input, want := range map[string]string{"https://a.test:8/x": "a.test", "a.test/x": "a.test", "": "", "/only": ""} {
		if got := DeriveRequestTabTitle(input); got != want {
			t.Errorf("%q: %q", input, got)
		}
	}
}

func TestRequestSnapshotOwnsItsRowsAndFiles(t *testing.T) {
	state := BuildEmptyHTTPEditorState(DraftNew)
	state.URL = "https://example.test/upload"
	state.Headers = []EditableRow{{Key: "X-Token", Value: "one", Enabled: true}}
	state.RequestBodyType = BodyTypeFile
	state.RequestBodyFile = &RequestFileValue{Path: "/data/body.bin", Name: "body.bin", Size: 3}
	state.RequestBodyFormData = []FormDataItem{{ID: "f", Enabled: true, Name: "upload", ItemType: "file", File: &RequestFileValue{Path: "/data/form.bin"}}}
	tab := httpTab(state)
	saved := RequestSnapshotOf(tab)
	if saved.IsZero() || !RequestSnapshotOf(tab).Equal(saved) {
		t.Fatal("an unchanged tab differs from its snapshot")
	}
	for _, edit := range []struct {
		name           string
		change, revert func()
	}{
		{"url", func() { state.URL += "?x=1" }, func() { state.URL = "https://example.test/upload" }},
		{"header row", func() { state.Headers[0].Value = "two" }, func() { state.Headers[0].Value = "one" }},
		{"body file", func() { state.RequestBodyFile.Path = "/data/other.bin" }, func() { state.RequestBodyFile.Path = "/data/body.bin" }},
		{"form-data file", func() { state.RequestBodyFormData[0].File.Size = 9 }, func() { state.RequestBodyFormData[0].File.Size = 0 }},
		{"removed body file", func() { state.RequestBodyFile = nil }, func() { state.RequestBodyFile = &RequestFileValue{Path: "/data/body.bin", Name: "body.bin", Size: 3} }},
	} {
		edit.change()
		if RequestSnapshotOf(tab).Equal(saved) {
			t.Fatalf("%s: an edit made after the snapshot was not seen", edit.name)
		}
		edit.revert()
		if !RequestSnapshotOf(tab).Equal(saved) {
			t.Fatalf("%s: reverting the edit did not match the snapshot", edit.name)
		}
	}
}

func TestRequestSnapshotIgnoresRowsThatAreNotSaved(t *testing.T) {
	state := BuildEmptyHTTPEditorState(DraftNew)
	state.URL = "https://example.test/"
	tab := httpTab(state)
	saved := RequestSnapshotOf(tab)
	state.Params = append(state.Params, EditableRow{Key: "  ", Value: "\t", Enabled: true}, EditableRow{Key: "off", Value: "x", Enabled: false})
	state.Headers = append(state.Headers, EditableRow{Key: ":authority", Value: "example.test", Enabled: true}, EditableRow{Key: " ", Enabled: true})
	state.RequestBodyFormData = append(state.RequestBodyFormData, FormDataItem{ID: "blank", Enabled: true, Name: " "}, FormDataItem{ID: "off", Enabled: false, Name: "x"})
	if !RequestSnapshotOf(tab).Equal(saved) {
		t.Fatal("whitespace-only, disabled, or pseudo-header rows made the tab differ")
	}
	state.Headers = append(state.Headers, EditableRow{Key: "Accept", Value: "*/*", Enabled: true})
	if RequestSnapshotOf(tab).Equal(saved) {
		t.Fatal("a meaningful row was not seen")
	}
}

func TestManagedFilesFollowUnchangedReferencesAcrossDraftEdits(t *testing.T) {
	file := func(path string) *RequestFileValue { return &RequestFileValue{Path: path} }
	state := BuildEmptyHTTPEditorState(DraftNew)
	state.RequestBodyFile = file("body")
	state.RequestBodyFormData = []FormDataItem{
		{ID: "keep", File: file("a")},
		{ID: "change", File: file("b")},
		{ID: "remove", File: file("c")},
	}
	files := RequestFilesOf(httpTab(state))
	saved := BuildEmptyHTTPEditorState(DraftNew)
	saved.RequestBodyFile = file("managed-body")
	saved.RequestBodyFormData = []FormDataItem{
		{ID: "keep", File: file("managed-a")},
		{ID: "change", File: file("managed-b")},
		{ID: "remove", File: file("managed-c")},
	}
	state.RequestBodyFile = nil
	state.RequestBodyFormData[1].File.Path = "another"
	state.RequestBodyFormData = []FormDataItem{state.RequestBodyFormData[1], state.RequestBodyFormData[0]}
	files.MergeSaved(httpTab(state), httpTab(saved))
	rows := state.RequestBodyFormData
	if state.RequestBodyFile != nil || len(rows) != 2 || rows[0].File.Path != "another" || rows[1].File.Path != "managed-a" {
		t.Fatalf("unexpected merged body or rows: %+v, %+v", state.RequestBodyFile, rows)
	}
	socket := BuildEmptyWebSocketClientState(DraftNew)
	socket.DraftFile = file("frame")
	savedSocket := BuildEmptyWebSocketClientState(DraftNew)
	savedSocket.DraftFile = file("managed-frame")
	files = RequestFilesOf(wsTab(socket))
	files.MergeSaved(wsTab(socket), wsTab(savedSocket))
	if socket.DraftFile.Path != "managed-frame" {
		t.Fatal("socket draft did not adopt the managed file")
	}
	socket.DraftFile = file("new")
	files.MergeSaved(wsTab(socket), wsTab(savedSocket))
	if socket.DraftFile.Path != "new" {
		t.Fatal("socket draft replaced a newer file")
	}
}

func TestWebSocketSnapshotOwnsItsDraftFile(t *testing.T) {
	state := BuildEmptyWebSocketClientState(DraftNew)
	state.URL, state.DraftType = "ws://example.test/", "binary-file"
	state.DraftFile = &RequestFileValue{Path: "/data/frame.bin"}
	tab := wsTab(state)
	saved := RequestSnapshotOf(tab)
	state.DraftFile.Path = "/data/other.bin"
	if RequestSnapshotOf(tab).Equal(saved) {
		t.Fatal("an in-place file change was not seen")
	}
	state.DraftFile.Path = "/data/frame.bin"
	if !RequestSnapshotOf(tab).Equal(saved) || RequestSnapshotOf(httpTab(BuildEmptyHTTPEditorState(DraftNew))).Equal(saved) {
		t.Fatal("snapshots of different kinds or contents compare equal")
	}
	if !(RequestSnapshot{}).Equal(RequestSnapshotOf(&WorkspaceTab{Type: TabTypeCapture})) {
		t.Fatal("tabs that are not requests have the zero snapshot")
	}
}
