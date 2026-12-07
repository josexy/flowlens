package proxyservice

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// HAR export redaction, used only when HARWriteOptions.Redact is set. These
// functions work on the copies the HAR builders make, so the captured traffic
// never changes. Sizes, timings, and states are computed from the original
// data before any rewrite.

const (
	harRedactedValue = "[REDACTED]"
	// harRedactedURLValue is harRedactedValue escaped for a URL.
	harRedactedURLValue = "%5BREDACTED%5D"
	// harJSONRedactMaxBytes bounds the JSON bodies redaction rewrites. Larger
	// bodies are exported unchanged.
	harJSONRedactMaxBytes = 4 << 20
)

// Sensitive names, compared after harNormalizeName.
var (
	harSensitiveExactNames = map[string]bool{
		"auth": true, "pwd": true, "otp": true, "session": true, "csrf": true,
		"xsrf": true, "jwt": true, "assertion": true, "codeverifier": true, "cookie": true,
	}
	harSensitiveNameSuffixes = []string{
		"authorization", "token", "secret", "password", "passwd", "passcode",
		"apikey", "privatekey", "signature", "credential", "sessionid",
	}
	// URL query and form parameters only: as JSON keys ({"code":0},
	// {"key":"ui.theme"}) these are too often not secrets.
	harSensitiveParameterNames = map[string]bool{"code": true, "key": true, "sig": true}
)

// Apostrophes are valid URL characters, including inside query values. A
// surrounding single quote is handled separately by redactHARText.
var harErrorURLPattern = regexp.MustCompile(`(?i)\b(?:https?|wss?)://[^\s"<>]+`)

// harNormalizeName lowercases name and removes '-', '_', and '.'.
func harNormalizeName(name string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '-', '_', '.':
			return -1
		}
		return unicode.ToLower(r)
	}, name)
}

// harSensitiveName reports whether name is on the built-in list. parameter
// adds the names that count only for URL query and form parameters.
func harSensitiveName(name string, parameter bool) bool {
	normalized := harNormalizeName(name)
	if harSensitiveExactNames[normalized] || parameter && harSensitiveParameterNames[normalized] {
		return true
	}
	for _, suffix := range harSensitiveNameSuffixes {
		if strings.HasSuffix(normalized, suffix) {
			return true
		}
	}
	return false
}

// redactHARHeaders redacts header values in place, keeping every field's
// name, position, and count. Empty values stay empty.
func redactHARHeaders(headers []harNameValue) {
	for index := range headers {
		header := &headers[index]
		if header.Value == "" {
			continue
		}
		switch {
		case strings.EqualFold(header.Name, "Cookie"):
			header.Value = redactHARCookieHeader(header.Value)
		case strings.EqualFold(header.Name, "Set-Cookie"):
			header.Value = redactHARSetCookie(header.Value)
		case harSensitiveName(header.Name, false):
			header.Value = redactHARCredential(header.Name, header.Value)
		case harURLHeader(header.Name):
			header.Value = redactHARURL(header.Value)
		}
	}
}

// harURLHeader reports whether a header carries a URL or, for :path, the
// request target.
func harURLHeader(name string) bool {
	return strings.EqualFold(name, "Location") || strings.EqualFold(name, "Content-Location") ||
		strings.EqualFold(name, "Referer") || strings.EqualFold(name, ":path")
}

// redactHARCredential keeps the scheme word of an Authorization-style value.
func redactHARCredential(name, value string) string {
	if !strings.HasSuffix(harNormalizeName(name), "authorization") {
		return harRedactedValue
	}
	trimmed := strings.TrimSpace(value)
	if index := strings.IndexFunc(trimmed, unicode.IsSpace); index > 0 {
		return trimmed[:index] + " " + harRedactedValue
	}
	return harRedactedValue
}

// redactHARCookieHeader replaces each cookie value of a Cookie header and
// keeps names, separators, and empty values.
func redactHARCookieHeader(value string) string {
	items := strings.Split(value, ";")
	for index, item := range items {
		items[index] = redactHARCookiePair(item)
	}
	return strings.Join(items, ";")
}

// redactHARSetCookie replaces the cookie value of a Set-Cookie header and
// keeps its attributes. The letters and brackets of harRedactedValue are
// valid cookie octets, so the result still parses.
func redactHARSetCookie(value string) string {
	pair, attributes, hasAttributes := strings.Cut(value, ";")
	pair = redactHARCookiePair(pair)
	if hasAttributes {
		return pair + ";" + attributes
	}
	return pair
}

// redactHARCookiePair redacts one name=value item, keeping its leading
// whitespace and name. An item without '=' is redacted whole.
func redactHARCookiePair(item string) string {
	trimmed := strings.TrimLeftFunc(item, unicode.IsSpace)
	leading := item[:len(item)-len(trimmed)]
	name, value, found := strings.Cut(trimmed, "=")
	switch {
	case !found && strings.TrimSpace(trimmed) != "":
		return leading + harRedactedValue
	case found && strings.TrimSpace(value) != "":
		return leading + name + "=" + harRedactedValue
	}
	return item
}

// redactHARURL redacts user info and matching query and fragment parameter
// values. It works on the raw string, so encoding, order, duplicates, and
// anything url.Parse would reject stay byte-identical.
func redactHARURL(raw string) string {
	authorityStart := -1
	if schemeEnd := strings.Index(raw, "://"); schemeEnd > 0 && harURLScheme(raw[:schemeEnd]) {
		authorityStart = schemeEnd + len("://")
	} else if strings.HasPrefix(raw, "//") {
		authorityStart = len("//")
	}
	if authorityStart >= 0 {
		authorityEnd := len(raw)
		if index := strings.IndexAny(raw[authorityStart:], "/?#"); index >= 0 {
			authorityEnd = authorityStart + index
		}
		if at := strings.LastIndexByte(raw[authorityStart:authorityEnd], '@'); at >= 0 {
			raw = raw[:authorityStart] + harRedactedURLValue + raw[authorityStart+at:]
		}
	}
	end := len(raw)
	fragmentStart := strings.IndexByte(raw, '#')
	if fragmentStart >= 0 {
		end = fragmentStart
	}
	var builder strings.Builder
	builder.Grow(len(raw))
	if queryStart := strings.IndexByte(raw[:end], '?'); queryStart >= 0 {
		builder.WriteString(raw[:queryStart+1])
		builder.WriteString(redactHARURLParameters(raw[queryStart+1 : end]))
	} else {
		builder.WriteString(raw[:end])
	}
	if fragmentStart >= 0 {
		builder.WriteByte('#')
		builder.WriteString(redactHARURLParameters(raw[fragmentStart+1:]))
	}
	return builder.String()
}

// harURLScheme reports whether value is a URL scheme.
func harURLScheme(value string) bool {
	for index, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case index > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.'):
		default:
			return false
		}
	}
	return value != ""
}

// redactHARURLParameters redacts the non-empty values of matching
// name=value pairs of a query or fragment.
func redactHARURLParameters(text string) string {
	pairs := strings.Split(text, "&")
	changed := false
	for index, pair := range pairs {
		name, value, found := strings.Cut(pair, "=")
		if found && value != "" && harSensitiveName(harQueryUnescape(name), true) {
			pairs[index] = name + "=" + harRedactedURLValue
			changed = true
		}
	}
	if !changed {
		return text
	}
	return strings.Join(pairs, "&")
}

// redactHARText redacts the URLs inside error text.
func redactHARText(text string) string {
	matches := harErrorURLPattern.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var builder strings.Builder
	start := 0
	for _, match := range matches {
		end := match[1]
		if match[0] > 0 && text[match[0]-1] == '\'' {
			// Keep an enclosing quote and any following punctuation outside
			// the URL. Use the last quote so interior apostrophes survive.
			if closing := strings.LastIndexByte(text[match[0]:end], '\''); closing >= 0 {
				end = match[0] + closing
			}
		}
		builder.WriteString(text[start:match[0]])
		builder.WriteString(redactHARURL(text[match[0]:end]))
		start = end
	}
	builder.WriteString(text[start:])
	return builder.String()
}

// omitHARLocalDetails removes the client address and the process path, which
// describe the user's machine.
func omitHARLocalDetails(entry *harEntry) {
	entry.ClientAddress, entry.ClientFamily, entry.ClientPort = "", nil, nil
	if entry.App != nil {
		entry.App.Path = ""
		if *entry.App == (harApp{}) {
			entry.App = nil
		}
	}
}

// redactHARPostParams redacts the values of matching form parameters. A
// redacted file part is text, so it loses its _encoding.
func redactHARPostParams(params []harPostParam) {
	for index := range params {
		param := &params[index]
		if param.Value == "" || !harSensitiveName(param.Name, true) {
			continue
		}
		param.Value = harRedactedValue
		param.Encoding = ""
	}
}

// harJSONMediaType reports whether a Content-Type names JSON.
func harJSONMediaType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return mediaType == "application/json" || mediaType == "text/json" || strings.HasSuffix(mediaType, "+json")
}

// redactHARJSONBody returns a text body with its sensitive JSON values
// replaced. A body that is Base64, larger than harJSONRedactMaxBytes, not
// UTF-8, or not valid JSON comes back unchanged, replaying what was read.
func redactHARJSONBody(body HARBody) (HARBody, error) {
	if !body.Available || harBodyEncoding(body) != "" {
		return body, nil
	}
	data, inspected, err := inspectHARBody(body, harJSONRedactMaxBytes)
	if err != nil || data == nil {
		return inspected, err
	}
	if !utf8.Valid(data) || !json.Valid(data) {
		if body.Reader != nil {
			// Replay a read body as a reader: the writer picks text or Base64
			// differently for in-memory data.
			inspected.Reader = io.NopCloser(bytes.NewReader(data))
			inspected.Data = nil
			inspected.Size = body.Size
		}
		return inspected, nil
	}
	redacted := redactHARJSON(data)
	return HARBody{Data: redacted, Size: int64(len(redacted)), Available: true}, nil
}

// redactHARJSON rewrites JSON text that json.Valid accepted in one pass. A
// value under a matching object key becomes "[REDACTED]", and so does every
// value inside a matching object or array. null and "" are kept. Keys,
// structure, whitespace, and all other bytes are copied unchanged.
func redactHARJSON(data []byte) []byte {
	type container struct {
		object    bool
		redacting bool
	}
	output := make([]byte, 0, len(data)+len(data)/8)
	stack := make([]container, 0, 16)
	expectKey := false
	// matched marks the value that follows a matching key.
	matched := false
	redacting := func() bool {
		return matched || len(stack) > 0 && stack[len(stack)-1].redacting
	}
	for index := 0; index < len(data); {
		switch value := data[index]; value {
		case '{', '[':
			stack = append(stack, container{object: value == '{', redacting: redacting()})
			matched = false
			expectKey = value == '{'
			output = append(output, value)
			index++
		case '}', ']':
			stack = stack[:len(stack)-1]
			expectKey = false
			output = append(output, value)
			index++
		case ',':
			expectKey = len(stack) > 0 && stack[len(stack)-1].object
			output = append(output, value)
			index++
		case ' ', '\t', '\n', '\r', ':':
			output = append(output, value)
			index++
		case '"':
			end := harJSONStringEnd(data, index)
			token := data[index:end]
			if expectKey {
				var key string
				matched = json.Unmarshal(token, &key) == nil && harSensitiveName(key, false)
				expectKey = false
				output = append(output, token...)
			} else {
				output = appendHARJSONValue(output, token, redacting() && len(token) > len(`""`))
				matched = false
			}
			index = end
		default:
			end := index
			for end < len(data) && !harJSONValueEnd(data[end]) {
				end++
			}
			token := data[index:end]
			output = appendHARJSONValue(output, token, redacting() && string(token) != "null")
			matched = false
			index = end
		}
	}
	return output
}

func appendHARJSONValue(output, token []byte, redact bool) []byte {
	if redact {
		return append(output, `"`+harRedactedValue+`"`...)
	}
	return append(output, token...)
}

// harJSONStringEnd returns the index after the closing quote of the string
// that starts at start.
func harJSONStringEnd(data []byte, start int) int {
	for index := start + 1; index < len(data); index++ {
		switch data[index] {
		case '\\':
			index++
		case '"':
			return index + 1
		}
	}
	return len(data)
}

func harJSONValueEnd(value byte) bool {
	switch value {
	case ',', '}', ']', ' ', '\t', '\n', '\r':
		return true
	}
	return false
}
