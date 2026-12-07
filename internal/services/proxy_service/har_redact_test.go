package proxyservice

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/josexy/flowlens/internal/pkg/compresspool"
	http "github.com/josexy/xhttp"
)

// The golden files were written by the HAR writer before redaction existed,
// so a writer with zero options must still reproduce them byte for byte.
func TestHARWithoutRedactionMatchesGolden(t *testing.T) {
	for _, fixture := range harGoldenFixtures() {
		t.Run(fixture.name, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join("testdata", "har_golden", fixture.name+".har"))
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			result, err := WriteHAR(&output, "test", fixture.inputs(), HARWriteOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(output.Bytes(), want) {
				t.Fatalf("unredacted HAR changed:\n got %s\nwant %s", output.Bytes(), want)
			}
			if result.Redacted {
				t.Fatal("an unredacted export reports redaction")
			}

			target := filepath.Join(t.TempDir(), fixture.name+".har")
			if _, err := WriteHARFile(target, "test", fixture.inputs(), HARWriteOptions{}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, want) {
				t.Fatal("unredacted HAR file differs from the golden output")
			}
		})
	}
}

func TestHARRedactionMarker(t *testing.T) {
	var output bytes.Buffer
	result, err := WriteHAR(&output, "test", nil, HARWriteOptions{Redact: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Redacted {
		t.Fatal("result does not report redaction")
	}
	const want = `{"log":{"version":"1.2","creator":{"name":"FlowLens","version":"test"},"comment":"Sensitive values were redacted by FlowLens.","_redacted":true,"entries":[]}}` + "\n"
	if output.String() != want {
		t.Fatalf("redacted document = %s", output.String())
	}

	target := filepath.Join(t.TempDir(), "redacted.har")
	writer, err := NewHARFileWriter(target, "test", HARWriteOptions{Redact: true})
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Abort()
	result, err = writer.Close()
	if err != nil || !result.Redacted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Log struct {
			Comment  string `json:"comment"`
			Redacted bool   `json:"_redacted"`
		} `json:"log"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if document.Log.Comment != harRedactedComment || !document.Log.Redacted {
		t.Fatalf("log = %+v", document.Log)
	}
}

func writeTestHAR(t *testing.T, inputs []HARExportEntry, options HARWriteOptions) (harEnvelope, []byte, HARWriteResult) {
	t.Helper()
	var output bytes.Buffer
	result, err := WriteHAR(&output, "test", inputs, options)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(output.Bytes()) {
		t.Fatalf("HAR output is not valid JSON: %s", output.Bytes())
	}
	var document harEnvelope
	if err := json.Unmarshal(output.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	return document, output.Bytes(), result
}

func TestHARSensitiveNameMatching(t *testing.T) {
	for _, test := range []struct {
		name      string
		parameter bool
		want      bool
	}{
		{"X-Amz-Security-Token", false, true},
		{"access_token", true, true},
		{"client_secret", true, true},
		{"apiKey", false, true},
		{"Authorization", false, true},
		{"Proxy-Authorization", false, true},
		{"X-CSRF-Token", false, true},
		{"JSESSIONID", false, true},
		{"session", false, true},
		{"code_verifier", false, true},
		{"private.key", false, true},
		{"PASSWD", false, true},
		{"Sec-WebSocket-Key", false, false},
		{"Access-Control-Allow-Credentials", false, false},
		{"state", true, false},
		{"token_type", false, false},
		{"tokens", false, false},
		{"code", true, true},
		{"code", false, false},
		{"key", true, true},
		{"key", false, false},
		{"sig", true, true},
		{"Set-Cookie", false, false},
	} {
		if got := harSensitiveName(test.name, test.parameter); got != test.want {
			t.Errorf("harSensitiveName(%q, %t) = %t, want %t", test.name, test.parameter, got, test.want)
		}
	}
}

func TestHARHeaderValueRedaction(t *testing.T) {
	headers := []harNameValue{
		{"Authorization", "Bearer abc.def.ghi"},
		{"authorization", "  Digest  a=b, c=d"},
		{"Proxy-Authorization", "opaque"},
		{"Cookie", "sid=1; theme=dark"},
		{"Cookie", "a=1; empty=;flag; b=2;"},
		{"Set-Cookie", "sid=1; Path=/; Secure; HttpOnly"},
		{"Set-Cookie", `q="v"; Max-Age=10`},
		{"Set-Cookie", "empty=; Path=/"},
		{"X-Api-Key", "k1"},
		{"X-Api-Key", ""},
		{"Content-Type", "application/json"},
		{"Sec-WebSocket-Key", "dGhlIHNhbXBsZQ=="},
		{":path", "/v1?access_token=abc&q=test"},
		{"Referer", "https://app.example/start?code=zzz&q=1"},
		{"Content-Location", "/cb?token=t1&page=2"},
		{"Location", "https://app.example/cb#access_token=abc&state=xyz"},
	}
	redactHARHeaders(headers)
	want := []harNameValue{
		{"Authorization", "Bearer [REDACTED]"},
		{"authorization", "Digest [REDACTED]"},
		{"Proxy-Authorization", "[REDACTED]"},
		{"Cookie", "sid=[REDACTED]; theme=[REDACTED]"},
		{"Cookie", "a=[REDACTED]; empty=;[REDACTED]; b=[REDACTED];"},
		{"Set-Cookie", "sid=[REDACTED]; Path=/; Secure; HttpOnly"},
		{"Set-Cookie", "q=[REDACTED]; Max-Age=10"},
		{"Set-Cookie", "empty=; Path=/"},
		{"X-Api-Key", "[REDACTED]"},
		{"X-Api-Key", ""},
		{"Content-Type", "application/json"},
		{"Sec-WebSocket-Key", "dGhlIHNhbXBsZQ=="},
		{":path", "/v1?access_token=%5BREDACTED%5D&q=test"},
		{"Referer", "https://app.example/start?code=%5BREDACTED%5D&q=1"},
		{"Content-Location", "/cb?token=%5BREDACTED%5D&page=2"},
		{"Location", "https://app.example/cb#access_token=%5BREDACTED%5D&state=xyz"},
	}
	if !reflect.DeepEqual(headers, want) {
		t.Fatalf("headers =\n%q\nwant\n%q", headers, want)
	}
}

func TestHARURLRedaction(t *testing.T) {
	for _, test := range []struct{ raw, want string }{
		{"https://alice:s3cret@auth.example/x", "https://%5BREDACTED%5D@auth.example/x"},
		{"https://alice@auth.example", "https://%5BREDACTED%5D@auth.example"},
		{"//alice:p%40ss@auth.example/cb?code=a#token=b", "//%5BREDACTED%5D@auth.example/cb?code=%5BREDACTED%5D#token=%5BREDACTED%5D"},
		{"//alice@auth.example", "//%5BREDACTED%5D@auth.example"},
		{"//auth.example/path@x?token=a", "//auth.example/path@x?token=%5BREDACTED%5D"},
		{"//auth.example/path?q=1", "//auth.example/path?q=1"},
		{"https://a@b@host/", "https://%5BREDACTED%5D@host/"},
		{"https://host/path@x?token=a", "https://host/path@x?token=%5BREDACTED%5D"},
		{"https://api.example/v1?key=secret&q=test", "https://api.example/v1?key=%5BREDACTED%5D&q=test"},
		{"/cb?code=abc&state=xyz", "/cb?code=%5BREDACTED%5D&state=xyz"},
		{"/cb?next=https://u:p@x/", "/cb?next=https://u:p@x/"},
		{"https://app/cb#access_token=abc&state=xyz", "https://app/cb#access_token=%5BREDACTED%5D&state=xyz"},
		{"https://app/cb?code=a#frag", "https://app/cb?code=%5BREDACTED%5D#frag"},
		{"https://app/cb#/route?x=1", "https://app/cb#/route?x=1"},
		{"https://h/?api%5Fkey=1", "https://h/?api%5Fkey=%5BREDACTED%5D"},
		{"https://h/?Token=a&token=&token&state=s", "https://h/?Token=%5BREDACTED%5D&token=&token&state=s"},
		{"https://h/?a=1&&b=2&", "https://h/?a=1&&b=2&"},
		{"https://h?code=%zz", "https://h?code=%5BREDACTED%5D"},
		{"https://h?%zztoken=1", "https://h?%zztoken=%5BREDACTED%5D"},
		{"http://[::1/%zz?q=%zz&token=abc", "http://[::1/%zz?q=%zz&token=%5BREDACTED%5D"},
		{"ht tp://bad url %zz?q=%zz", "ht tp://bad url %zz?q=%zz"},
		{"", ""},
	} {
		if got := redactHARURL(test.raw); got != test.want {
			t.Errorf("redactHARURL(%q) = %q, want %q", test.raw, got, test.want)
		}
	}
	text := `Get "https://api.example/v1?token=abc&q=test": proxy wss://u:p@h/s?sig=x failed`
	want := `Get "https://api.example/v1?token=%5BREDACTED%5D&q=test": proxy wss://%5BREDACTED%5D@h/s?sig=%5BREDACTED%5D failed`
	if got := redactHARText(text); got != want {
		t.Fatalf("redactHARText = %q", got)
	}
}

func TestHARTextRedactionWithApostrophes(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{`Get "https://h/?q=O'Reilly&token=secret": failed`, `Get "https://h/?q=O'Reilly&token=%5BREDACTED%5D": failed`},
		{`Get "https://h/?token=abc'def&password=secret": failed`, `Get "https://h/?token=%5BREDACTED%5D&password=%5BREDACTED%5D": failed`},
		{`Get "https://alice:p'ass@h/?token=secret": failed`, `Get "https://%5BREDACTED%5D@h/?token=%5BREDACTED%5D": failed`},
		{`failed https://h/?q=O'Reilly&token=secret now`, `failed https://h/?q=O'Reilly&token=%5BREDACTED%5D now`},
		{`failed 'https://h/?q=O'Reilly&token=secret': retry`, `failed 'https://h/?q=O'Reilly&token=%5BREDACTED%5D': retry`},
		{`'https://h/?token=abc'def'; "wss://h/?sig=secret"`, `'https://h/?token=%5BREDACTED%5D'; "wss://h/?sig=%5BREDACTED%5D"`},
		{`Get 'https://h/?q=O'Reilly': failed`, `Get 'https://h/?q=O'Reilly': failed`},
		{`failed without a URL`, `failed without a URL`},
	} {
		if got := redactHARText(test.input); got != test.want {
			t.Errorf("redactHARText(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestRedactedHARURLBoundaryRegressions(t *testing.T) {
	const rawURL = "https://auth.example/token?q=O'Reilly&token=abc'def&password=second-secret"
	const location = "//alice:secret-password@auth.example/cb?code=oauth-secret"
	input := harBodyInput("", HARBody{Available: true}, "", HARBody{Available: true})
	input.Entry.URL = rawURL
	input.Entry.Error = &TrafficError{Error: (&url.Error{Op: "Get", URL: rawURL, Err: errors.New("connection refused")}).Error()}
	input.Entry.Request.HeaderFields = []HTTPHeaderField{{Name: "Referer", Value: location}}
	input.Entry.Response.HeaderFields = []HTTPHeaderField{{Name: "Location", Value: location}, {Name: "Content-Location", Value: location}}
	document, _, _ := writeTestHAR(t, []HARExportEntry{input}, HARWriteOptions{Redact: true})
	entry := document.Log.Entries[0]
	const wantURL = "https://auth.example/token?q=O'Reilly&token=%5BREDACTED%5D&password=%5BREDACTED%5D"
	const wantLocation = "//%5BREDACTED%5D@auth.example/cb?code=%5BREDACTED%5D"
	if entry.Request.URL != wantURL || entry.Error != `Get "`+wantURL+`": connection refused` {
		t.Fatalf("URL/error redaction = %q / %q", entry.Request.URL, entry.Error)
	}
	if entry.Response.RedirectURL != wantLocation || entry.Request.Headers[0].Value != wantLocation ||
		entry.Response.Headers[0].Value != wantLocation || entry.Response.Headers[1].Value != wantLocation {
		t.Fatalf("URL header redaction = %+v / %+v", entry.Request.Headers, entry.Response)
	}
	if !reflect.DeepEqual(entry.Request.QueryString, harQueryString(wantURL)) {
		t.Fatalf("queryString = %+v", entry.Request.QueryString)
	}
}

func TestRedactedHARHeadersCookiesAndURLs(t *testing.T) {
	document, _, result := writeTestHAR(t, harSensitiveInputs(), HARWriteOptions{Redact: true})
	if !result.Redacted || result.Exported != 4 {
		t.Fatalf("result = %+v", result)
	}
	login := document.Log.Entries[0]
	request, response := login.Request, login.Response
	if request.URL != "https://%5BREDACTED%5D@auth.example/login?next=%2Fhome&access_token=%5BREDACTED%5D&state=xyz&access_token=&sig=%5BREDACTED%5D#frag" {
		t.Fatalf("url = %s", request.URL)
	}
	if strings.Contains(request.URL, "alice") || strings.Contains(request.URL, "s3cret") {
		t.Fatal("user info survived")
	}
	wantQuery := []harNameValue{{"next", "/home"}, {"access_token", "[REDACTED]"}, {"state", "xyz"}, {"access_token", ""}, {"sig", "[REDACTED]"}}
	if !reflect.DeepEqual(request.QueryString, wantQuery) || !reflect.DeepEqual(harQueryString(request.URL), request.QueryString) {
		t.Fatalf("queryString = %+v", request.QueryString)
	}
	wantHeaders := []harNameValue{
		{"Host", "auth.example"},
		{"Authorization", "Bearer [REDACTED]"},
		{"Cookie", "sid=[REDACTED]; theme=[REDACTED]"},
		{"X-Api-Key", "[REDACTED]"},
		{"x-trace", "t"},
		{"X-Api-Key", ""},
		{"Proxy-Authorization", "[REDACTED]"},
		{"X-Amz-Security-Token", "[REDACTED]"},
		{"Sec-WebSocket-Key", "ws-key"},
		{"Content-Type", "application/x-www-form-urlencoded"},
		{"Referer", "https://app.example/start?code=%5BREDACTED%5D&q=1"},
	}
	if !reflect.DeepEqual(request.Headers, wantHeaders) {
		t.Fatalf("request headers = %q", request.Headers)
	}
	if !reflect.DeepEqual(request.Cookies, []harCookie{{Name: "sid", Value: "[REDACTED]"}, {Name: "theme", Value: "[REDACTED]"}}) {
		t.Fatalf("request cookies = %+v", request.Cookies)
	}
	wantLocation := "https://app.example/cb?code=%5BREDACTED%5D&state=xyz"
	if response.Headers[0].Value != wantLocation || response.RedirectURL != wantLocation {
		t.Fatalf("location = %q, redirectURL = %q", response.Headers[0].Value, response.RedirectURL)
	}
	if response.Headers[1].Value != "sid=[REDACTED]; Path=/; Secure; HttpOnly" || response.Headers[2].Value != "empty=; Path=/" {
		t.Fatalf("set-cookie = %q", response.Headers[1:3])
	}
	wantCookies := []harCookie{{Name: "sid", Value: "[REDACTED]", Path: "/", HTTPOnly: true, Secure: true}, {Name: "empty", Path: "/"}}
	if !reflect.DeepEqual(response.Cookies, wantCookies) {
		t.Fatalf("response cookies = %+v", response.Cookies)
	}
	if response.Headers[3].Value != "/cb?token=%5BREDACTED%5D&page=2" || response.Headers[4].Value != "true" {
		t.Fatalf("response headers = %q", response.Headers)
	}

	token := document.Log.Entries[1].Response
	if token.RedirectURL != "/next?code=%5BREDACTED%5D" {
		t.Fatalf("relative redirectURL = %q", token.RedirectURL)
	}
	failed := document.Log.Entries[3]
	if failed.Error != `Get "https://api.example/v1?token=%5BREDACTED%5D&q=test": dial tcp: connection refused` {
		t.Fatalf("error = %q", failed.Error)
	}
	if !reflect.DeepEqual(failed.Request.QueryString, []harNameValue{{"token", "[REDACTED]"}, {"q", "test"}}) {
		t.Fatalf("failed queryString = %+v", failed.Request.QueryString)
	}
}

func TestRedactedHARHTTP2PathAndFragment(t *testing.T) {
	input := harHTTP2GoldenInput()
	input.Entry.URL = "https://ifconfig.co/json?access_token=abc&q=test"
	input.Entry.Request.HeaderFields[2].Value = "/json?access_token=abc&q=test"
	input.Entry.Response.HeaderFields = append(input.Entry.Response.HeaderFields,
		HTTPHeaderField{Name: "location", Value: "https://app.example/cb#access_token=abc&state=xyz"})
	document, _, _ := writeTestHAR(t, []HARExportEntry{input}, HARWriteOptions{Redact: true})
	entry := document.Log.Entries[0]
	if path := entry.Request.Headers[2]; path.Name != ":path" || path.Value != "/json?access_token=%5BREDACTED%5D&q=test" {
		t.Fatalf(":path = %+v", path)
	}
	if entry.Request.URL != "https://ifconfig.co/json?access_token=%5BREDACTED%5D&q=test" {
		t.Fatalf("url = %s", entry.Request.URL)
	}
	if entry.Response.RedirectURL != "https://app.example/cb#access_token=%5BREDACTED%5D&state=xyz" {
		t.Fatalf("redirectURL = %s", entry.Response.RedirectURL)
	}
}

func TestRedactedHAROmitsLocalDetails(t *testing.T) {
	plain, _, _ := writeTestHAR(t, []HARExportEntry{harHTTP2GoldenInput()}, HARWriteOptions{})
	document, raw, _ := writeTestHAR(t, []HARExportEntry{harHTTP2GoldenInput()}, HARWriteOptions{Redact: true})
	entry := document.Log.Entries[0]
	if entry.App == nil || *entry.App != (harApp{Name: "curlx", ID: "curlx.exe", PID: 25420}) {
		t.Fatalf("app = %+v", entry.App)
	}
	for _, field := range []string{`"_clientAddress"`, `"_clientAddressFamily"`, `"_clientPort"`, `"path"`, `D:\\curl`} {
		if bytes.Contains(raw, []byte(field)) {
			t.Fatalf("redacted HAR still contains %s", field)
		}
	}
	want := plain.Log.Entries[0]
	if entry.ServerAddress != want.ServerAddress || entry.ServerIPAddress != want.ServerIPAddress ||
		*entry.ServerPort != *want.ServerPort || *entry.ServerFamily != *want.ServerFamily ||
		entry.Connection != want.Connection || *entry.CTime != *want.CTime || *entry.STime != *want.STime {
		t.Fatalf("server details or connection IDs changed: %+v", entry)
	}

	// A process known only by its path leaves no empty _app object.
	input := harHTTP2GoldenInput()
	input.Entry.Metadata.Process = &ProcessInfo{ExecutablePath: "/usr/bin/curl"}
	document, _, _ = writeTestHAR(t, []HARExportEntry{input}, HARWriteOptions{Redact: true})
	if document.Log.Entries[0].App != nil {
		t.Fatalf("app = %+v", document.Log.Entries[0].App)
	}
}

func TestHARRedactionLeavesSourceUnchanged(t *testing.T) {
	inputs := harSensitiveInputs()
	before := make([][]byte, len(inputs))
	bodies := make([][]byte, len(inputs))
	for index, input := range inputs {
		encoded, err := json.Marshal(input.Entry)
		if err != nil {
			t.Fatal(err)
		}
		before[index] = encoded
		bodies[index] = bytes.Clone(input.RequestBody.Data)
	}
	writeTestHAR(t, inputs, HARWriteOptions{Redact: true})
	for index, input := range inputs {
		after, err := json.Marshal(input.Entry)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before[index], after) {
			t.Fatalf("entry %d changed:\n%s\n%s", index, before[index], after)
		}
		if !bytes.Equal(bodies[index], input.RequestBody.Data) {
			t.Fatalf("request body %d changed", index)
		}
	}
}

// harBodyInput is a completed exchange with the given bodies.
func harBodyInput(requestType string, request HARBody, responseType string, response HARBody) HARExportEntry {
	headers := func(contentType string) []HTTPHeaderField {
		if contentType == "" {
			return nil
		}
		return []HTTPHeaderField{{Name: "Content-Type", Value: contentType}}
	}
	metrics := func(start int64, body HARBody) *HTTPMessageMetrics {
		return &HTTPMessageMetrics{StartedAtMicros: start, EndedAtMicros: start + 10, HeaderSize: 40, BodySize: body.size(), State: HTTPMessageStateCompleted}
	}
	return HARExportEntry{
		Entry: &TrafficEntry{
			Type: "https", Method: "POST", URL: "https://api.example/v1", StatusCode: 200, Status: "200 OK",
			Request:  &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: headers(requestType), Metrics: metrics(1000, request)},
			Response: &HTTPMessage{Proto: "HTTP/1.1", HeaderFields: headers(responseType), Metrics: metrics(2000, response)},
		},
		RequestBody:  request,
		ResponseBody: response,
	}
}

func harTextBody(text string) HARBody { return HARBody{Data: []byte(text), Available: true} }

func harReaderBody(text string) HARBody {
	return HARBody{Reader: &harFormReadCloser{Reader: strings.NewReader(text)}, Size: int64(len(text)), Available: true}
}

func TestRedactedHARBodies(t *testing.T) {
	document, _, _ := writeTestHAR(t, harSensitiveInputs(), HARWriteOptions{Redact: true})
	login := document.Log.Entries[0].Request.PostData
	wantLogin := []harPostParam{{Name: "user", Value: "alice"}, {Name: "password", Value: "[REDACTED]"}, {Name: "client_secret", Value: "[REDACTED]"}, {Name: "code", Value: "[REDACTED]"}}
	if login == nil || !reflect.DeepEqual(login.Params, wantLogin) {
		t.Fatalf("login postData = %+v", login)
	}

	token := document.Log.Entries[1]
	if text := token.Request.PostData.Text; text != `{"grant_type":"authorization_code","code":"c1","code_verifier":"[REDACTED]","client_id":"app"}` {
		t.Fatalf("token request = %s", text)
	}
	wantResponse := "{\n  \"access_token\": \"[REDACTED]\",\n  \"token_type\": \"Bearer\",\n  \"expires_in\": 3600,\n  \"password\": {\"old\": \"[REDACTED]\", \"new\": \"[REDACTED]\"},\n  \"tokens\": [\"t1\", null, \"\", 7, true],\n  \"code\": 0\n}"
	if text := token.Response.Content.Text; text == nil || *text != wantResponse || token.Response.Content.Encoding != "" {
		t.Fatalf("token response = %v", text)
	}

	binaryName := "id.bin"
	upload := document.Log.Entries[2].Request.PostData
	wantUpload := []harPostParam{{Name: "user", Value: "alice"}, {Name: "api_key", Value: "[REDACTED]"}, {Name: "private_key", Value: "[REDACTED]", FileName: &binaryName, ContentType: "application/octet-stream"}}
	if upload == nil || !reflect.DeepEqual(upload.Params, wantUpload) {
		t.Fatalf("multipart postData = %+v", upload)
	}

	const tokenResponse = `{"access_token":"abc","token_type":"Bearer","expires_in":3600}`
	for _, body := range []HARBody{harTextBody(tokenResponse), harReaderBody(tokenResponse)} {
		document, _, _ := writeTestHAR(t, []HARExportEntry{harBodyInput("", HARBody{Available: true}, "application/json", body)}, HARWriteOptions{Redact: true})
		if text := document.Log.Entries[0].Response.Content.Text; text == nil || *text != `{"access_token":"[REDACTED]","token_type":"Bearer","expires_in":3600}` {
			t.Fatalf("token response = %v", text)
		}
	}
	for _, contentType := range []string{"text/json", "application/vnd.api+json; charset=utf-8", "application/problem+json"} {
		document, _, _ := writeTestHAR(t, []HARExportEntry{harBodyInput(contentType, harTextBody(`{"secret":1}`), contentType, harTextBody(`{"secret":1}`))}, HARWriteOptions{Redact: true})
		entry := document.Log.Entries[0]
		if entry.Request.PostData.Text != `{"secret":"[REDACTED]"}` || *entry.Response.Content.Text != `{"secret":"[REDACTED]"}` {
			t.Fatalf("%s: request %s, response %s", contentType, entry.Request.PostData.Text, *entry.Response.Content.Text)
		}
	}
}

func TestRedactHARJSON(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{`{"access_token":"abc","token_type":"Bearer","expires_in":3600}`, `{"access_token":"[REDACTED]","token_type":"Bearer","expires_in":3600}`},
		{`{"password": {"old": "a", "new": "b"}}`, `{"password": {"old": "[REDACTED]", "new": "[REDACTED]"}}`},
		{`{"secret":null,"token":"","pwd":0,"otp":-1.5e3,"jwt":true,"auth":false}`, `{"secret":null,"token":"","pwd":"[REDACTED]","otp":"[REDACTED]","jwt":"[REDACTED]","auth":"[REDACTED]"}`},
		{`{"client_secret": ["a", null, "", 7, true, {"x": 1, "y": [2]}]}`, `{"client_secret": ["[REDACTED]", null, "", "[REDACTED]", "[REDACTED]", {"x": "[REDACTED]", "y": ["[REDACTED]"]}]}`},
		{`{"password":"a\"b\\c","api_key":"k"}`, `{"password":"[REDACTED]","api_key":"[REDACTED]"}`},
		{`{"tökenSecret":"x","密码":"y","名前":{"session":"s"}}`, `{"tökenSecret":"[REDACTED]","密码":"y","名前":{"session":"[REDACTED]"}}`},
		{`[{"apiKey":"1"},{"name":"apiKey","value":"2"},"token"]`, `[{"apiKey":"[REDACTED]"},{"name":"apiKey","value":"2"},"token"]`},
		{`{"code":0,"key":"ui.theme","sig":"s","data":{"user":{"credential":{"id":1}}}}`, `{"code":0,"key":"ui.theme","sig":"s","data":{"user":{"credential":{"id":"[REDACTED]"}}}}`},
		{"{\n\t\"token\" :\r\n \"a\" ,\n\t\"next\": {}\n}", "{\n\t\"token\" :\r\n \"[REDACTED]\" ,\n\t\"next\": {}\n}"},
		{`{"token":{},"secret":[]}`, `{"token":{},"secret":[]}`},
		{`"password"`, `"password"`},
		{`42`, `42`},
		{` {"a":{"b":{"password":"x"}},"c":"d"} `, ` {"a":{"b":{"password":"[REDACTED]"}},"c":"d"} `},
	} {
		if !json.Valid([]byte(test.input)) {
			t.Fatalf("invalid test input %s", test.input)
		}
		got := redactHARJSON([]byte(test.input))
		if string(got) != test.want {
			t.Errorf("redactHARJSON(%s)\n got %s\nwant %s", test.input, got, test.want)
		}
		if !json.Valid(got) {
			t.Errorf("redactHARJSON(%s) is not valid JSON: %s", test.input, got)
		}
	}
}

// harJSONOfSize returns a JSON object of exactly size bytes with a password.
func harJSONOfSize(size int) string {
	const prefix, suffix = `{"password":"x","pad":"`, `"}`
	return prefix + strings.Repeat("a", size-len(prefix)-len(suffix)) + suffix
}

func TestRedactedHARBodyBound(t *testing.T) {
	atLimit := harJSONOfSize(harJSONRedactMaxBytes)
	document, _, _ := writeTestHAR(t, []HARExportEntry{harBodyInput("application/json", harReaderBody(atLimit), "application/json", harReaderBody(atLimit))}, HARWriteOptions{Redact: true})
	want := strings.Replace(atLimit, `"x"`, `"[REDACTED]"`, 1)
	entry := document.Log.Entries[0]
	if entry.Request.PostData.Text != want || *entry.Response.Content.Text != want {
		t.Fatal("a JSON body of exactly 4 MiB was not redacted")
	}
}

func TestRedactedHARLeavesOtherBodiesUnchanged(t *testing.T) {
	overLimit := harJSONOfSize(harJSONRedactMaxBytes + 1)
	for _, test := range []struct {
		name  string
		input func() HARExportEntry
	}{
		{"JSON over 4 MiB from reader", func() HARExportEntry {
			return harBodyInput("application/json", harReaderBody(overLimit), "application/json", harReaderBody(overLimit))
		}},
		{"JSON over 4 MiB in memory", func() HARExportEntry {
			return harBodyInput("application/json", harTextBody(overLimit), "application/json", harTextBody(overLimit))
		}},
		{"malformed JSON", func() HARExportEntry {
			return harBodyInput("application/json", harReaderBody(`{"password":"x"`), "application/json", harTextBody(`{"password":"x",}`))
		}},
		{"Base64 body", func() HARExportEntry {
			body := harReaderBody(`{"password":"x"}`)
			body.Encoding = "base64"
			response := harTextBody(`{"password":"x"}`)
			response.Encoding = "base64"
			return harBodyInput("application/json", body, "application/json", response)
		}},
		{"binary body", func() HARExportEntry {
			binary := HARBody{Data: []byte("{\"password\":\"\xff\"}"), Available: true}
			return harBodyInput("application/json", binary, "application/json", HARBody{Data: []byte{0xff, 0x00}, Available: true})
		}},
		{"invalid UTF-8 text reader", func() HARExportEntry {
			return harBodyInput("application/json", harReaderBody("{\"password\":\"\xff\"}"), "application/json", harReaderBody("{\"password\":\"\xff\"}"))
		}},
		{"not JSON or a form", func() HARExportEntry {
			return harBodyInput("text/plain", harTextBody(`{"password":"x"}`), "text/html", harTextBody(`{"password":"x"}`))
		}},
		{"form with a bad escape", func() HARExportEntry {
			return harBodyInput("application/x-www-form-urlencoded", harReaderBody("password=x&bad=%zz"), "", HARBody{Available: true})
		}},
		{"form with too many fields", func() HARExportEntry {
			return harBodyInput("application/x-www-form-urlencoded", harReaderBody("password=x&"+strings.Repeat("a=&", harFormMaxParams)), "", HARBody{Available: true})
		}},
		{"form over 4 MiB", func() HARExportEntry {
			return harBodyInput("application/x-www-form-urlencoded", harReaderBody("password=x&a="+strings.Repeat("x", harFormMaxBytes)), "", HARBody{Available: true})
		}},
		{"multipart with unrepresented metadata", func() HARExportEntry {
			body := "--a\r\nContent-Disposition: form-data; name=password\r\nX-Part-ID: 1\r\n\r\nvalue\r\n--a--\r\n"
			return harBodyInput("multipart/form-data; boundary=a", harReaderBody(body), "", HARBody{Available: true})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			plain, _, _ := writeTestHAR(t, []HARExportEntry{test.input()}, HARWriteOptions{})
			input := test.input()
			redacted, _, _ := writeTestHAR(t, []HARExportEntry{input}, HARWriteOptions{Redact: true})
			if !reflect.DeepEqual(redacted.Log.Entries[0].Request.PostData, plain.Log.Entries[0].Request.PostData) {
				t.Fatalf("request body changed: %.200v", redacted.Log.Entries[0].Request.PostData)
			}
			if !reflect.DeepEqual(redacted.Log.Entries[0].Response.Content, plain.Log.Entries[0].Response.Content) {
				t.Fatalf("response body changed: %.200v", redacted.Log.Entries[0].Response.Content)
			}
			for _, body := range []HARBody{input.RequestBody, input.ResponseBody} {
				if reader, ok := body.Reader.(*harFormReadCloser); ok && !reader.closed {
					t.Fatal("body reader not closed")
				}
			}
		})
	}
}

func TestRedactedHARKeepsEmptyAndMissingBodiesApart(t *testing.T) {
	inputs := func() []HARExportEntry {
		empty := harBodyInput("application/json", HARBody{Available: true}, "application/json", HARBody{Available: true})
		missing := harBodyInput("application/json", HARBody{Available: true}, "application/json", HARBody{})
		missing.Entry.Response.Metrics.BodySize = 5
		return []HARExportEntry{empty, missing}
	}
	plain, _, plainResult := writeTestHAR(t, inputs(), HARWriteOptions{})
	document, _, result := writeTestHAR(t, inputs(), HARWriteOptions{Redact: true})
	if result.MissingBodies != 1 || result.MissingBodies != plainResult.MissingBodies || result.Exported != 2 {
		t.Fatalf("result = %+v, unredacted %+v", result, plainResult)
	}
	empty, missing := document.Log.Entries[0].Response.Content, document.Log.Entries[1].Response.Content
	if empty.Text == nil || *empty.Text != "" || empty.Size != 0 {
		t.Fatalf("empty body = %+v", empty)
	}
	if missing.Text != nil || missing.Size != -1 {
		t.Fatalf("missing body = %+v", missing)
	}
	if !reflect.DeepEqual(document.Log.Entries[1].Response.Content, plain.Log.Entries[1].Response.Content) {
		t.Fatal("missing body differs from the unredacted export")
	}
}

// Bodies of spilled and saved entries come from HBIN records, and the larger
// ones from temporary spool files.
func TestRedactedHARRedactsDecodedHBINBodies(t *testing.T) {
	requestData := []byte(`{"refresh_token":"r1"}`)
	responseData := []byte(harJSONOfSize(harBodyMemorySpoolLimit + 100))
	var compressed bytes.Buffer
	encoder, err := compresspool.AcquireZstdEncoder(&compressed)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{requestData, responseData} {
		if err := binary.Write(encoder, binary.BigEndian, uint8(0)); err != nil {
			t.Fatal(err)
		}
		if err := hbinWriteBytes(encoder, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := binary.Write(encoder, binary.BigEndian, uint32(0)); err != nil {
		t.Fatal(err)
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	compresspool.ReleaseZstdEncoder(encoder)
	var record bytes.Buffer
	if err := binary.Write(&record, binary.BigEndian, uint32(compressed.Len())); err != nil {
		t.Fatal(err)
	}
	record.Write(compressed.Bytes())

	temporaryDir := t.TempDir()
	requestBody, responseBody, err := DecodeTrafficHARBodyReaders(&record, temporaryDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, spooled := responseBody.Reader.(*removeOnCloseHARBody); !spooled {
		t.Fatalf("response body reader = %T, want a spool file", responseBody.Reader)
	}
	input := harBodyInput("application/json", requestBody, "application/json", responseBody)
	document, _, _ := writeTestHAR(t, []HARExportEntry{input}, HARWriteOptions{Redact: true})
	entry := document.Log.Entries[0]
	if entry.Request.PostData.Text != `{"refresh_token":"[REDACTED]"}` {
		t.Fatalf("request = %s", entry.Request.PostData.Text)
	}
	if want := strings.Replace(string(responseData), `"x"`, `"[REDACTED]"`, 1); *entry.Response.Content.Text != want {
		t.Fatal("spooled response body was not redacted")
	}
	if entry.Response.Content.Size != int64(len(responseData)) {
		t.Fatalf("content size = %d", entry.Response.Content.Size)
	}
	temps, err := filepath.Glob(filepath.Join(temporaryDir, ".flowlens-har-body-*.tmp"))
	if err != nil || len(temps) != 0 {
		t.Fatalf("spool files remain: %v, %v", temps, err)
	}
}

func TestRedactedHARKeepsMetrics(t *testing.T) {
	plain, _, plainResult := writeTestHAR(t, harSensitiveInputs(), HARWriteOptions{})
	document, _, result := writeTestHAR(t, harSensitiveInputs(), HARWriteOptions{Redact: true})
	if result.Exported != plainResult.Exported || result.Skipped != plainResult.Skipped || result.MissingBodies != plainResult.MissingBodies {
		t.Fatalf("result = %+v, unredacted %+v", result, plainResult)
	}
	type metrics struct {
		Started, Connection                 string
		Time                                float64
		Timings                             harTimings
		CTime, STime                        *int64
		ConnectionTimings                   *HTTPConnectionTimings
		RequestHeaders, RequestBody         int64
		RequestStatus                       string
		RequestStart, RequestEnd            int64
		ResponseHeaders, ResponseBody, Size int64
		Compression                         *int64
		ResponseStatus                      string
		ResponseStart, ResponseEnd          int64
	}
	collect := func(entry harEntry) metrics {
		return metrics{
			entry.StartedDateTime, entry.Connection, entry.Time, entry.Timings, entry.CTime, entry.STime, entry.ConnectionTimings,
			entry.Request.HeadersSize, entry.Request.BodySize, entry.Request.Status, entry.Request.StartTimestamp, entry.Request.EndTimestamp,
			entry.Response.HeadersSize, entry.Response.BodySize, entry.Response.Content.Size, entry.Response.Content.Compression,
			entry.Response.StatusValue, entry.Response.StartTimestamp, entry.Response.EndTimestamp,
		}
	}
	for index := range plain.Log.Entries {
		if got, want := collect(document.Log.Entries[index]), collect(plain.Log.Entries[index]); !reflect.DeepEqual(got, want) {
			t.Fatalf("entry %d metrics changed:\n got %+v\nwant %+v", index, got, want)
		}
	}
	token := document.Log.Entries[1].Response
	if *token.Content.Text == harFixtureTokenResponse || token.Content.Size != int64(len(harFixtureTokenResponse)) {
		t.Fatalf("content size %d does not describe the captured body", token.Content.Size)
	}
	if failed := document.Log.Entries[3]; failed.Response.BodySize != -1 || failed.Response.HeadersSize != -1 || failed.Time != -1 {
		t.Fatalf("unknown values changed: %+v", failed.Response)
	}
}

// harServiceSecrets appear in the sensitive exchange and must not survive a
// redacted export.
var harServiceSecrets = []string{"url-secret", "header-secret", "cookie-secret", "body-secret", "response-secret", "set-cookie-secret"}

// captureSensitiveExchange records one exchange carrying every secret through
// the HTTP interceptor.
func captureSensitiveExchange(t *testing.T, svc *ProxyService) uint64 {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://auth.test/token?access_token=url-secret&q=1", strings.NewReader(`{"password":"body-secret"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer header-secret")
	req.Header.Set("Cookie", "sid=cookie-secret")
	resp, err := svc.httpInterceptor(nil)(newRawTCPMetadataContext(), req, consumingInvoker(func(req *http.Request) (*http.Response, error) {
		body := `{"access_token":"response-secret","token_type":"Bearer"}`
		return &http.Response{
			StatusCode: http.StatusOK, Proto: "HTTP/1.1", Request: req,
			Header: http.Header{"Content-Type": {"application/json"}, "Set-Cookie": {"sid=set-cookie-secret; Path=/; HttpOnly"}},
			Body:   io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)),
		}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	id, lifecycle := newestLifecycle(t, svc)
	requireSettled(t, lifecycle)
	return id
}

func exportCaptureHARForTest(t *testing.T, svc *ProxyService, request HARExportRequest) ([]byte, HARWriteResult) {
	t.Helper()
	request.Path = filepath.Join(t.TempDir(), "capture.har")
	result, err := svc.ExportHAR(request)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(request.Path)
	if err != nil {
		t.Fatal(err)
	}
	return data, result
}

func requireHARSecrets(t *testing.T, data []byte, present bool) {
	t.Helper()
	for _, secret := range harServiceSecrets {
		if bytes.Contains(data, []byte(secret)) != present {
			t.Fatalf("secret %q present = %t, want %t:\n%s", secret, !present, present, data)
		}
	}
	if bytes.Contains(data, []byte(`"_redacted":true`)) == present {
		t.Fatalf("redaction marker present = %t", present)
	}
}

func TestProxyServiceExportHARRedactsMemoryAndSpilledEntries(t *testing.T) {
	svc := newSpillTestService(t)
	id := captureSensitiveExchange(t, svc)

	plain, result := exportCaptureHARForTest(t, svc, HARExportRequest{TrafficIDs: []uint64{id}})
	requireHARSecrets(t, plain, true)
	if result.Redacted || result.Exported != 1 {
		t.Fatalf("unredacted result = %+v", result)
	}
	redacted, result := exportCaptureHARForTest(t, svc, HARExportRequest{TrafficIDs: []uint64{id}, Redact: true})
	requireHARSecrets(t, redacted, false)
	if !result.Redacted || result.Exported != 1 || result.MissingBodies != 0 {
		t.Fatalf("redacted result = %+v", result)
	}
	var document harEnvelope
	if err := json.Unmarshal(redacted, &document); err != nil {
		t.Fatal(err)
	}
	entry := document.Log.Entries[0]
	if entry.Request.PostData.Text != `{"password":"[REDACTED]"}` || *entry.Response.Content.Text != `{"access_token":"[REDACTED]","token_type":"Bearer"}` {
		t.Fatalf("bodies = %s / %s", entry.Request.PostData.Text, *entry.Response.Content.Text)
	}

	addSettledEntries(t, svc, captureMemoryWindow+10)
	spillAll(svc)
	if svc.trafficEntries.Contains(id) || !svc.captureSpillStore().Has(id) {
		t.Fatal("the sensitive entry was not spilled")
	}
	spilledPlain, _ := exportCaptureHARForTest(t, svc, HARExportRequest{TrafficIDs: []uint64{id}})
	spilledRedacted, result := exportCaptureHARForTest(t, svc, HARExportRequest{TrafficIDs: []uint64{id}, Redact: true})
	if !bytes.Equal(spilledPlain, plain) || !bytes.Equal(spilledRedacted, redacted) || !result.Redacted {
		t.Fatalf("spilled exports differ from in-memory exports:\n%s\n%s", spilledRedacted, redacted)
	}

	// An export of the whole capture redacts every entry.
	all, result := exportCaptureHARForTest(t, svc, HARExportRequest{Redact: true})
	requireHARSecrets(t, all, false)
	if !result.Redacted || result.Exported != captureMemoryWindow+11 {
		t.Fatalf("whole-capture result = %+v", result)
	}
}
