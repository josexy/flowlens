package historyservice

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

func TestHistoryHARSelectionKeepsUnselectedConnectionOwner(t *testing.T) {
	storage := setupHistoryTestStorage(t)
	const key = "reused-v2"
	writeHistoryWithVersion(t, storage, key, 2)
	binPath, indexPath := filepath.Join(storage, key+".hbin"), filepath.Join(storage, key+".hidx")
	data, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	headerOffset := binary.BigEndian.Uint32(index[12:16])
	bodyOffset := binary.BigEndian.Uint32(index[16:20])
	// Append a second independently indexed entry on the same connection, with
	// later HTTP metrics but identical connection setup timestamps.
	header := append([]byte(nil), data[headerOffset:bodyOffset]...)
	body := append([]byte(nil), data[bodyOffset:]...)
	binary.BigEndian.PutUint64(header[:8], 9002)
	for _, stamp := range []uint64{1_786_540_561_341_480, 1_786_540_561_342_064} {
		original := binary.BigEndian.AppendUint64(nil, stamp)
		if bytes.Count(header, original) != 1 {
			t.Fatal("fixture HTTP timestamp is not unique")
		}
		header = bytes.Replace(header, original, binary.BigEndian.AppendUint64(nil, stamp+5000), 1)
	}
	binary.BigEndian.PutUint32(data[headerOffset-4:headerOffset], 2)
	secondHeader := uint32(len(data))
	data = append(data, header...)
	secondBody := uint32(len(data))
	data = append(data, body...)
	binary.BigEndian.PutUint32(index[:4], 2)
	index = binary.BigEndian.AppendUint64(index, 9002)
	index = binary.BigEndian.AppendUint32(index, secondHeader)
	index = binary.BigEndian.AppendUint32(index, secondBody)
	if err := os.WriteFile(binPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(indexPath, index, 0600); err != nil {
		t.Fatal(err)
	}
	svc := New(nil, nil)
	if err := svc.refreshHistories(); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]uint64{{9002}, {9002, 9001}} {
		target := filepath.Join(t.TempDir(), "selection.har")
		if _, err := svc.ExportHAR(HARExportRequest{Key: key, Path: target, TrafficIDs: ids}); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Log struct {
				Entries []struct {
					Timings struct {
						DNS     float64 `json:"dns"`
						Connect float64 `json:"connect"`
					} `json:"timings"`
				} `json:"entries"`
			} `json:"log"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Log.Entries) != len(ids) {
			t.Fatal("selection changed")
		}
		for i, entry := range doc.Log.Entries {
			if ids[i] == 9002 && (entry.Timings.DNS != -1 || entry.Timings.Connect != -1) {
				t.Fatal("reused history connection charged again")
			}
			if ids[i] == 9001 && (entry.Timings.DNS != .122 || entry.Timings.Connect != .333) {
				t.Fatal("first history connection timings missing")
			}
		}
	}
}

func TestExportHARStreamsV2ConnectionTimings(t *testing.T) {
	historyDir := setupHistoryTestStorage(t)
	writeHistoryWithVersion(t, historyDir, "export-v2", 2)
	writeHistoryWithVersion(t, historyDir, "export-v3", 3)
	service := New(nil, nil)
	if err := service.refreshHistories(); err != nil {
		t.Fatal(err)
	}
	exports := map[string][]byte{}
	for _, key := range []string{"export-v2", "export-v3"} {
		target := filepath.Join(t.TempDir(), key+".har")
		result, err := service.ExportHAR(HARExportRequest{Key: key, Path: target, TrafficIDs: []uint64{9001}})
		if err != nil {
			t.Fatal(err)
		}
		if result.Exported != 1 || result.Skipped != 0 {
			t.Fatalf("%s result = %+v", key, result)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		exports[key] = data
	}
	// The same entry exports identically whichever version stored it.
	if !bytes.Equal(exports["export-v2"], exports["export-v3"]) {
		t.Fatalf("v3 HAR differs from v2 HAR:\nv2: %s\nv3: %s", exports["export-v2"], exports["export-v3"])
	}
	data := exports["export-v3"]
	var document struct {
		Log struct {
			Entries []struct {
				ConnectionTimings *proxyservice.HTTPConnectionTimings `json:"_connectionTimings"`
			} `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Log.Entries) != 1 {
		t.Fatalf("entries = %d", len(document.Log.Entries))
	}
	got := document.Log.Entries[0].ConnectionTimings
	if got == nil || got.DNSStartedAtMicros != 1000001 || got.DNSEndedAtMicros != 1000123 || got.TLSEndedAtMicros != -1 {
		t.Fatalf("exported connection timings = %+v", got)
	}
}

func TestExportHARStreamsV1(t *testing.T) {
	historyDir := setupHistoryTestStorage(t)
	writeHistoryWithVersion(t, historyDir, "export-v1", 1)

	service := New(nil, nil)
	if err := service.refreshHistories(); err != nil {
		t.Fatalf("refreshHistories: %v", err)
	}

	target := filepath.Join(t.TempDir(), "selected.har")
	result, err := service.ExportHAR(HARExportRequest{
		Key:        "export-v1",
		Path:       target,
		TrafficIDs: []uint64{9001, 9001},
	})
	if err != nil {
		t.Fatalf("ExportHAR(v1): %v", err)
	}
	if result.Exported != 1 || result.Skipped != 0 {
		t.Fatalf("result = %+v", result)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var document struct {
		Log struct {
			Creator struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"creator"`
			Entries []json.RawMessage `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatalf("Unmarshal HAR: %v", err)
	}
	if document.Log.Creator.Name != "FlowLens" || document.Log.Creator.Version == "" || len(document.Log.Entries) != 1 {
		t.Fatalf("HAR document = %+v", document.Log)
	}
	var entry struct {
		StartedDateTime string  `json:"startedDateTime"`
		Time            float64 `json:"time"`
		Timings         struct {
			Send    float64 `json:"send"`
			Wait    float64 `json:"wait"`
			Receive float64 `json:"receive"`
		} `json:"timings"`
		Request struct {
			HeadersSize int64 `json:"headersSize"`
		} `json:"request"`
	}
	if err := json.Unmarshal(document.Log.Entries[0], &entry); err != nil {
		t.Fatal(err)
	}
	// The independently encoded HBIN v1 fixture has a completed HTTP/2 request
	// and no response. HAR must retain precision without inventing completion.
	if entry.StartedDateTime != "2026-08-12T13:16:01.341480Z" || entry.Time != -1 ||
		entry.Timings.Send != .584 || entry.Timings.Wait != -1 || entry.Timings.Receive != -1 ||
		entry.Request.HeadersSize != 48 {
		t.Fatalf("history HAR mapping = %+v", entry)
	}
}

func TestHistoryTrafficExportSupportedVersions(t *testing.T) {
	for _, version := range []uint16{1, 2, 3} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			directory := setupHistoryTestStorage(t)
			writeHistoryWithVersion(t, directory, "export", version)
			service := New(nil, nil)
			if err := service.refreshHistories(); err != nil {
				t.Fatal(err)
			}
			for _, kind := range []proxyservice.TrafficExportKind{proxyservice.TrafficExportRequestMessage, proxyservice.TrafficExportRequestHeaders, proxyservice.TrafficExportRequestBody, proxyservice.TrafficExportResponseBody, proxyservice.TrafficExportCSV} {
				target := filepath.Join(t.TempDir(), "export")
				result, err := service.ExportTraffic(context.Background(), TrafficExportRequest{Key: "export", Kind: kind, Path: target, TargetType: "file", TrafficIDs: []uint64{9001, 9001}})
				if err != nil {
					t.Fatal(err)
				}
				if kind == proxyservice.TrafficExportResponseBody {
					if result.Skipped != 1 || result.Exported != 0 {
						t.Fatalf("result = %+v", result)
					}
					if _, err := os.Stat(target); !os.IsNotExist(err) {
						t.Fatal("absent response created a file")
					}
					continue
				}
				data, err := os.ReadFile(target)
				if err != nil || result.Exported != 1 {
					t.Fatalf("result = %+v, err = %v", result, err)
				}
				if kind == proxyservice.TrafficExportRequestBody && len(data) != 0 {
					t.Fatalf("empty body = %q", data)
				}
				if kind == proxyservice.TrafficExportRequestMessage && string(data) != "GET /process HTTP/2.0\r\nhost: current.example\r\n\r\n" {
					t.Fatalf("message = %q", data)
				}
				if kind == proxyservice.TrafficExportCSV && !strings.Contains(string(data), "FlowLens Fixture") {
					t.Fatalf("CSV = %q", data)
				}
			}
			result, err := service.ExportTraffic(context.Background(), TrafficExportRequest{Key: "export", Kind: proxyservice.TrafficExportRequestHeaders, Path: t.TempDir(), TargetType: "directory"})
			if err != nil || result.Exported != 1 {
				t.Fatalf("all: %+v, %v", result, err)
			}
			if _, err := service.ExportTraffic(context.Background(), TrafficExportRequest{Key: "export", Kind: proxyservice.TrafficExportCSV, Path: filepath.Join(t.TempDir(), "bad.csv"), TargetType: "file", TrafficIDs: []uint64{2}}); err == nil {
				t.Fatal("unknown ID accepted")
			}
		})
	}
}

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
