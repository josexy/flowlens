package historyservice

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

const historyRedactFixture = `{"log":{"version":"1.2","entries":[` +
	`{"startedDateTime":"2020-01-01T00:00:00.000000Z","time":3,"request":{"method":"POST","url":"https://auth.test/token?access_token=url-secret&q=1","httpVersion":"HTTP/1.1",` +
	`"headers":[{"name":"Authorization","value":"Bearer header-secret"},{"name":"Cookie","value":"sid=cookie-secret"},{"name":"Content-Type","value":"application/json"}],` +
	`"bodySize":26,"postData":{"mimeType":"application/json","text":"{\"password\":\"body-secret\"}"}},` +
	`"response":{"status":200,"statusText":"OK","httpVersion":"HTTP/1.1","headers":[{"name":"Content-Type","value":"application/json"},{"name":"Set-Cookie","value":"sid=set-cookie-secret; Path=/"}],` +
	`"bodySize":56,"content":{"size":56,"mimeType":"application/json","text":"{\"access_token\":\"response-secret\",\"token_type\":\"Bearer\"}"}},` +
	`"timings":{"send":1,"wait":1,"receive":1}},` +
	`{"startedDateTime":"2020-01-01T00:00:01.000000Z","time":3,"request":{"method":"GET","url":"https://other.test/cb?code=second-secret","httpVersion":"HTTP/1.1","headers":[],"bodySize":0},` +
	`"response":{"status":204,"statusText":"No Content","httpVersion":"HTTP/1.1","headers":[],"bodySize":0,"content":{"size":0}},"timings":{"send":1,"wait":1,"receive":1}}` +
	`]}}`

var historyRedactSecrets = []string{"url-secret", "header-secret", "cookie-secret", "body-secret", "response-secret", "set-cookie-secret", "second-secret"}

func exportHistoryHARForTest(t *testing.T, service *HistoryService, request HARExportRequest) (string, proxyservice.HARWriteResult) {
	t.Helper()
	request.Path = filepath.Join(t.TempDir(), "history.har")
	result, err := service.ExportHAR(request)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(request.Path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), result
}

func TestHistoryExportHARRedaction(t *testing.T) {
	setupHistoryTestStorage(t)
	source := filepath.Join(t.TempDir(), "sensitive.har")
	if err := os.WriteFile(source, []byte(historyRedactFixture), 0600); err != nil {
		t.Fatal(err)
	}
	service := New(nil, nil)
	imported, err := service.ImportHAR(context.Background(), HARImportRequest{Path: source})
	if err != nil {
		t.Fatal(err)
	}
	key := imported.Metadata.Key
	entries, err := service.GetHistory(key)
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}

	plain, result := exportHistoryHARForTest(t, service, HARExportRequest{Key: key})
	if result.Redacted || result.Exported != 2 {
		t.Fatalf("unredacted result = %+v", result)
	}
	for _, secret := range historyRedactSecrets {
		if !strings.Contains(plain, secret) {
			t.Fatalf("unredacted export lost %q", secret)
		}
	}
	if strings.Contains(plain, "_redacted") || strings.Contains(plain, "[REDACTED]") {
		t.Fatal("unredacted export carries redaction")
	}

	all, result := exportHistoryHARForTest(t, service, HARExportRequest{Key: key, Redact: true})
	if !result.Redacted || result.Exported != 2 || result.MissingBodies != 0 {
		t.Fatalf("redacted result = %+v", result)
	}
	selected, result := exportHistoryHARForTest(t, service, HARExportRequest{Key: key, TrafficIDs: []uint64{entries[1].ID}, Redact: true})
	if !result.Redacted || result.Exported != 1 {
		t.Fatalf("selected result = %+v", result)
	}
	for name, data := range map[string]string{"all": all, "selected": selected} {
		for _, secret := range historyRedactSecrets {
			if strings.Contains(data, secret) {
				t.Fatalf("%s export kept %q:\n%s", name, secret, data)
			}
		}
		if !strings.Contains(data, `"_redacted":true`) {
			t.Fatalf("%s export has no marker", name)
		}
	}
	if !strings.Contains(selected, "https://other.test/cb?code=%5BREDACTED%5D") || strings.Contains(selected, "auth.test") {
		t.Fatalf("selected export = %s", selected)
	}

	// Importing a redacted file keeps [REDACTED] as text.
	redactedPath := filepath.Join(t.TempDir(), "redacted.har")
	if err := os.WriteFile(redactedPath, []byte(all), 0600); err != nil {
		t.Fatal(err)
	}
	reimported, err := service.ImportHAR(context.Background(), HARImportRequest{Path: redactedPath})
	if err != nil || reimported.Imported != 2 {
		t.Fatalf("import = %+v, %v", reimported, err)
	}
	roundtrip, err := service.GetHistory(reimported.Metadata.Key)
	if err != nil || len(roundtrip) != 2 {
		t.Fatal(roundtrip, err)
	}
	first := roundtrip[0]
	if first.URL != "https://auth.test/token?access_token=%5BREDACTED%5D&q=1" {
		t.Fatalf("url = %s", first.URL)
	}
	if !slices.Contains(first.Request.HeaderFields, proxyservice.HTTPHeaderField{Name: "Authorization", Value: "Bearer [REDACTED]"}) ||
		!slices.Contains(first.Response.HeaderFields, proxyservice.HTTPHeaderField{Name: "Set-Cookie", Value: "sid=[REDACTED]; Path=/"}) {
		t.Fatalf("headers = %+v / %+v", first.Request.HeaderFields, first.Response.HeaderFields)
	}
	view, err := service.GetHistoryTrafficBodyView(reimported.Metadata.Key, first.ID)
	if err != nil || view.RequestBody != `{"password":"[REDACTED]"}` || view.ResponseBody != `{"access_token":"[REDACTED]","token_type":"Bearer"}` {
		t.Fatalf("bodies = %+v, %v", view, err)
	}
	if first.Response.Metrics.BodySize != entries[0].Response.Metrics.BodySize {
		t.Fatalf("metrics changed: %+v", first.Response.Metrics)
	}
}
