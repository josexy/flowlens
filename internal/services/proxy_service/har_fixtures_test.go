package proxyservice

import (
	"bytes"
	"io"
	"strings"
	"time"
)

// HAR writer fixtures. Each call returns fresh inputs because reader bodies
// are consumed by a write.

const harHTTP2GoldenRequestStart = int64(1786528561341480)

func harHTTP2GoldenInput() HARExportEntry {
	requestFields := []HTTPHeaderField{
		{Name: ":method", Value: "GET"},
		{Name: ":authority", Value: "ifconfig.co"},
		{Name: ":path", Value: "/json"},
		{Name: ":scheme", Value: "https"},
		{Name: "user-agent", Value: "curl/8.10.1"},
		{Name: "accept", Value: "*/*"},
	}
	responseFields := []HTTPHeaderField{
		{Name: ":status", Value: "200"},
		{Name: "date", Value: "Wed, 12 Aug 2026 09:56:02 GMT"},
		{Name: "content-type", Value: "application/json"},
		{Name: "content-length", Value: "425"},
		{Name: "server", Value: "cloudflare"},
		{Name: "nel", Value: `{"report_to":"cf-nel","success_fraction":0.0,"max_age":604800}`},
		{Name: "cf-cache-status", Value: "DYNAMIC"},
		{Name: "report-to", Value: `{"group":"cf-nel","max_age":604800,"endpoints":[{"url":"https://a.nel.cloudflare.com/report/v4?s=7pfuxztdjX027zNu%2B9SuWNezryy3CWUx2pDiA5B3hccBsyaV50VyZrPBmJUYguU2ZaAdi7wctnLvPTN%2FzZXE1S1FppyTYYxrmtoNVPFoHTxckPO5Sh%2BOIIW43MZrlg%3D%3D"}]}`},
		{Name: "cf-ray", Value: "a29e9b9b8f94339e-AMS"},
		{Name: "alt-svc", Value: `h3=":443"; ma=86400`},
	}
	connectionTime := time.UnixMilli(1786528560782)
	entry := &TrafficEntry{
		ID:         42,
		Type:       "https",
		StartedAt:  time.UnixMicro(harHTTP2GoldenRequestStart),
		Method:     "GET",
		URL:        "https://ifconfig.co/json",
		Host:       "ifconfig.co",
		Path:       "/json",
		StatusCode: 200,
		Status:     "200 OK",
		Request: &HTTPMessage{
			Proto:        "HTTP/2.0",
			HeaderFields: requestFields,
			Metrics: &HTTPMessageMetrics{
				StartedAtMicros: harHTTP2GoldenRequestStart,
				EndedAtMicros:   1786528561342064,
				HeaderSize:      79,
				BodySize:        0,
				State:           HTTPMessageStateCompleted,
			},
		},
		Response: &HTTPMessage{
			Proto:        "HTTP/2.0",
			HeaderFields: responseFields,
			Metrics: &HTTPMessageMetrics{
				StartedAtMicros: 1786528562069874,
				EndedAtMicros:   1786528562077416,
				HeaderSize:      533,
				BodySize:        425,
				State:           HTTPMessageStateCompleted,
			},
		},
		Metadata: &Metadata{
			LocalSourceAddr:               "127.0.0.1:63975",
			LocalDestinationAddr:          "127.0.0.1:9080",
			RemoteSourceAddr:              "192.0.2.20:55123",
			RemoteDestinationAddr:         "104.21.54.91:443",
			LocalConnectionEstablishedAt:  connectionTime,
			RemoteConnectionEstablishedAt: connectionTime,
			Process: &ProcessInfo{
				PID:            25420,
				DisplayName:    "curlx",
				ProcessName:    "curlx.exe",
				ExecutablePath: `D:\curl\curlx.exe`,
			},
		},
	}
	return HARExportEntry{
		Entry:        entry,
		RequestBody:  HARBody{Available: true},
		ResponseBody: HARBody{Data: bytes.Repeat([]byte("x"), 425), Available: true},
	}
}

// harBinaryFallbackInputs holds a binary upload with an incomplete response,
// an entry whose response body is missing, and a raw TCP record.
func harBinaryFallbackInputs() []HARExportEntry {
	requestFields := []HTTPHeaderField{
		{Name: "Content-Type", Value: "application/octet-stream"},
		{Name: "Cookie", Value: "a=1; empty="},
		{Name: "Authorization", Value: "Bearer secret"},
	}
	responseFields := []HTTPHeaderField{
		{Name: "Content-Type", Value: "application/octet-stream"},
		{Name: "Set-Cookie", Value: "sid=abc; Path=/; HttpOnly; Secure"},
	}
	entry := &TrafficEntry{
		Type:       "https",
		Method:     "POST",
		URL:        "https://example.test/upload?a=1&a=&plus=x+y&encoded=%2F",
		StatusCode: 200,
		Status:     "200 OK",
		Request: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: requestFields, Metrics: &HTTPMessageMetrics{
			StartedAtMicros: 1_000_000,
			EndedAtMicros:   1_000_100,

			BodySize: 2,
			State:    HTTPMessageStateCompleted,
		}},
		Response: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: responseFields, Metrics: &HTTPMessageMetrics{
			StartedAtMicros: 1_001_000,
			EndedAtMicros:   -1,

			BodySize: 2,
			State:    HTTPMessageStatePending,
		}},
	}
	entry.Request.Metrics.HeaderSize = logicalHTTPRequestHeaderSize(entry)
	entry.Response.Metrics.HeaderSize = logicalHTTPResponseHeaderSize(entry)
	missingEntry := &TrafficEntry{
		Type:       "http",
		Method:     "GET",
		URL:        "http://example.test/missing",
		StatusCode: 200,
		Status:     "200 OK",
		Request: &HTTPMessage{Proto: "HTTP/1.1", Metrics: &HTTPMessageMetrics{
			StartedAtMicros: 2_000_000, EndedAtMicros: 2_000_010, HeaderSize: 0, BodySize: 0, State: HTTPMessageStateCompleted,
		}},
		Response: &HTTPMessage{Proto: "HTTP/1.1", Metrics: &HTTPMessageMetrics{
			StartedAtMicros: 2_000_020, EndedAtMicros: 2_000_030, HeaderSize: 0, BodySize: 5, State: HTTPMessageStateCompleted,
		}},
	}
	return []HARExportEntry{
		{
			Entry:        entry,
			RequestBody:  HARBody{Data: []byte{0xff, 0x00}, Encoding: "base64", Available: true},
			ResponseBody: HARBody{Data: []byte{0xff, 0x7f}, Available: true},
		},
		{Entry: missingEntry, RequestBody: HARBody{Available: true}},
		{Entry: &TrafficEntry{Type: "tcp"}},
	}
}

const (
	harFixtureLoginForm     = "user=alice&password=hunter2&client_secret=s3&code=c0"
	harFixtureTokenRequest  = `{"grant_type":"authorization_code","code":"c1","code_verifier":"v1","client_id":"app"}`
	harFixtureTokenResponse = "{\n  \"access_token\": \"abc\",\n  \"token_type\": \"Bearer\",\n  \"expires_in\": 3600,\n  \"password\": {\"old\": \"a\", \"new\": \"b\"},\n  \"tokens\": [\"t1\", null, \"\", 7, true],\n  \"code\": 0\n}"
	harFixtureMultipartBody = "--b\r\nContent-Disposition: form-data; name=user\r\n\r\nalice\r\n" +
		"--b\r\nContent-Disposition: form-data; name=api_key\r\n\r\nk-123\r\n" +
		"--b\r\nContent-Disposition: form-data; name=private_key; filename=id.bin\r\nContent-Type: application/octet-stream\r\n\r\n\xff\x00\r\n--b--\r\n"
)

func harSensitiveMetrics(start int64, bodySize int64) *HTTPMessageMetrics {
	return &HTTPMessageMetrics{
		StartedAtMicros: start, EndedAtMicros: start + 100, HeaderSize: 321, BodySize: bodySize, State: HTTPMessageStateCompleted,
	}
}

// harSensitiveInputs covers every place HAR redaction rewrites: headers,
// cookies, URLs, forms, JSON bodies, error text, and local details.
func harSensitiveInputs() []HARExportEntry {
	connection := time.UnixMilli(1_700_000_000_000)
	metadata := func(port string) *Metadata {
		return &Metadata{
			LocalSourceAddr:               "127.0.0.1:" + port,
			LocalDestinationAddr:          "127.0.0.1:9080",
			RemoteDestinationAddr:         "[2001:db8::1]:443",
			LocalConnectionEstablishedAt:  connection,
			RemoteConnectionEstablishedAt: connection,
			Process: &ProcessInfo{
				PID: 4242, DisplayName: "Browser", ProcessName: "browser", AppID: "com.example.browser",
				ExecutablePath: "/Users/alice/Applications/Browser.app/Contents/MacOS/browser",
			},
		}
	}
	login := &TrafficEntry{
		Type: "https", Method: "POST", StatusCode: 302, Status: "302 Found",
		URL: "https://alice:s3cret@auth.example/login?next=%2Fhome&access_token=abc&state=xyz&access_token=&sig=s1#frag",
		Request: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: []HTTPHeaderField{
			{Name: "Host", Value: "auth.example"},
			{Name: "Authorization", Value: "Bearer abc.def.ghi"},
			{Name: "Cookie", Value: "sid=1; theme=dark"},
			{Name: "X-Api-Key", Value: "k1"},
			{Name: "x-trace", Value: "t"},
			{Name: "X-Api-Key", Value: ""},
			{Name: "Proxy-Authorization", Value: "opaque"},
			{Name: "X-Amz-Security-Token", Value: "amz"},
			{Name: "Sec-WebSocket-Key", Value: "ws-key"},
			{Name: "Content-Type", Value: "application/x-www-form-urlencoded"},
			{Name: "Referer", Value: "https://app.example/start?code=zzz&q=1"},
		}, Metrics: harSensitiveMetrics(1_000_000, int64(len(harFixtureLoginForm)))},
		Response: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: []HTTPHeaderField{
			{Name: "Location", Value: "https://app.example/cb?code=abc&state=xyz"},
			{Name: "Set-Cookie", Value: "sid=1; Path=/; Secure; HttpOnly"},
			{Name: "Set-Cookie", Value: "empty=; Path=/"},
			{Name: "Content-Location", Value: "/cb?token=t1&page=2"},
			{Name: "Access-Control-Allow-Credentials", Value: "true"},
		}, Metrics: harSensitiveMetrics(1_000_300, 0)},
		Metadata: metadata("50001"),
	}
	token := &TrafficEntry{
		Type: "https", Method: "POST", StatusCode: 200, Status: "200 OK",
		URL: "https://auth.example/token",
		Request: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: []HTTPHeaderField{
			{Name: "Content-Type", Value: "application/json"},
		}, Metrics: harSensitiveMetrics(2_000_000, int64(len(harFixtureTokenRequest)))},
		Response: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: []HTTPHeaderField{
			{Name: "Content-Type", Value: "application/json; charset=utf-8"},
			{Name: "Location", Value: "/next?code=n1"},
		}, Metrics: harSensitiveMetrics(2_000_300, 120)},
		Metadata: metadata("50002"),
	}
	upload := &TrafficEntry{
		Type: "http", Method: "POST", StatusCode: 204, Status: "204 No Content",
		URL: "http://upload.example/files?key=secret&q=test",
		Request: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: []HTTPHeaderField{
			{Name: "Content-Type", Value: "multipart/form-data; boundary=b"},
		}, Metrics: harSensitiveMetrics(3_000_000, int64(len(harFixtureMultipartBody)))},
		Response: &HTTPMessage{Proto: "HTTP/1.1", Metrics: harSensitiveMetrics(3_000_300, 0)},
	}
	failed := &TrafficEntry{
		Type: "https", Method: "GET", URL: "https://api.example/v1?token=abc&q=test",
		Request: &HTTPMessage{Proto: "HTTP/1.1", Metrics: harSensitiveMetrics(4_000_000, 0)},
		Error: &TrafficError{
			Timestamp: time.UnixMicro(4_000_500),
			Error:     `Get "https://api.example/v1?token=abc&q=test": dial tcp: connection refused`,
		},
	}
	return []HARExportEntry{
		{
			Entry:        login,
			RequestBody:  HARBody{Data: []byte(harFixtureLoginForm), Available: true},
			ResponseBody: HARBody{Available: true},
		},
		{
			Entry:       token,
			RequestBody: HARBody{Data: []byte(harFixtureTokenRequest), Available: true},
			ResponseBody: HARBody{
				Reader:    io.NopCloser(strings.NewReader(harFixtureTokenResponse)),
				Size:      int64(len(harFixtureTokenResponse)),
				Available: true,
			},
		},
		{
			Entry:        upload,
			RequestBody:  HARBody{Data: []byte(harFixtureMultipartBody), Available: true},
			ResponseBody: HARBody{Available: true},
		},
		{Entry: failed, RequestBody: HARBody{Available: true}},
	}
}

// harGoldenFixtures lists the inputs whose unredacted HAR output is pinned
// in testdata/har_golden.
func harGoldenFixtures() []struct {
	name   string
	inputs func() []HARExportEntry
} {
	return []struct {
		name   string
		inputs func() []HARExportEntry
	}{
		{"http2_timing", func() []HARExportEntry { return []HARExportEntry{harHTTP2GoldenInput()} }},
		{"binary_fallbacks", harBinaryFallbackInputs},
		{"forms", func() []HARExportEntry {
			return []HARExportEntry{
				harFormInput("application/x-www-form-urlencoded; charset=utf-8", HARBody{Data: []byte("a=1&a=&flag&=value&space=x+y&path=%2F&word=%E4%B8%AD"), Available: true}),
				harFormInput("application/x-www-form-urlencoded", HARBody{Data: []byte("good=1&bad=%zz"), Available: true}),
			}
		}},
		{"connection_timings", func() []HARExportEntry {
			timings := &HTTPConnectionTimings{100, 200, 200, 400, 400, 600}
			return []HARExportEntry{
				{Entry: newHARTimingTestEntry(1, 1000, timings)},
				{Entry: newHARTimingTestEntry(2, 5000, timings)},
			}
		}},
		{"sensitive", harSensitiveInputs},
	}
}
