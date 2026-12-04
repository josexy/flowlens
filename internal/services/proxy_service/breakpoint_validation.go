package proxyservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
	"golang.org/x/net/http/httpguts"
)

// effectiveHTTPMessage is the ordered message after the previous transform.
// Raw wire blocks are captured once; subsequent breakpoints use this state.
type effectiveHTTPMessage struct {
	result rewriteResult
	req    *http.Request
	resp   *http.Response
	body   *breakpointBodyOwner
	query  []breakpointservice.QueryParam
}

type preparedBreakpointDecision struct {
	fields                []HTTPHeaderField
	method, path, rawPath string
	rawQuery, host        string
	status                int
	body                  io.ReadCloser
	length                int64
	changed, bodyChanged  bool
}

func (p *preparedBreakpointDecision) Close() error {
	if p.body == nil {
		return nil
	}
	err := p.body.Close()
	p.body = nil
	return err
}

// validateBreakpointMethod accepts the paused method unchanged, or a change to
// one of the editable methods that does not involve HEAD.
func validateBreakpointMethod(paused, method string) error {
	if method == paused {
		return nil
	}
	switch {
	case !httpguts.ValidHeaderFieldName(method):
		return fmt.Errorf("invalid request method %q", method)
	case method == http.MethodConnect:
		return errors.New("a paused request cannot change to CONNECT")
	case breakpointservice.IsHEADChange(paused, method):
		return errors.New("a paused request cannot change to or from HEAD")
	case !slices.Contains(breakpointservice.EditableMethods, method):
		return fmt.Errorf("unsupported request method %q", method)
	}
	return nil
}

// breakpointPathByte reports whether b may stay unescaped in a RawPath:
// unreserved characters, sub-delimiters, ':', '@', '/', and the brackets that
// url.URL also leaves alone.
func breakpointPathByte(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' ||
		strings.IndexByte("-._~!$&'()*+,;=:@/[]", b) >= 0
}

// breakpointPath validates an origin-form path, escaping literal characters
// while preserving existing percent-encoding. RawPath is needed only when the
// result differs from the default encoding of the decoded path.
func breakpointPath(raw string) (path, rawPath string, err error) {
	if !strings.HasPrefix(raw, "/") {
		return "", "", errors.New("request path must start with /")
	}
	for _, r := range raw {
		if r <= ' ' || r == 0x7f || unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", "", errors.New("request path cannot contain whitespace or control characters")
		}
		if r == '?' || r == '#' {
			return "", "", fmt.Errorf("request path cannot contain %q", r)
		}
	}
	if path, err = url.PathUnescape(raw); err != nil {
		return "", "", errors.New("request path has invalid percent-encoding")
	}
	if (&url.URL{Path: path, RawPath: raw}).EscapedPath() != raw {
		// RawPath must itself be escaped. Escape only the bytes it cannot hold,
		// so an existing %2F never becomes a path separator when mixed with
		// Unicode, and escapes and sub-delimiters such as "(" stay as typed.
		const hex = "0123456789ABCDEF"
		var encoded strings.Builder
		encoded.Grow(len(raw))
		for i := 0; i < len(raw); i++ {
			switch b := raw[i]; {
			case b == '%':
				// PathUnescape above already validated every escape.
				encoded.WriteString(raw[i : i+3])
				i += 2
			case breakpointPathByte(b):
				encoded.WriteByte(b)
			default:
				encoded.WriteByte('%')
				encoded.WriteByte(hex[b>>4])
				encoded.WriteByte(hex[b&0xf])
			}
		}
		raw = encoded.String()
	}
	if (&url.URL{Path: path}).EscapedPath() != raw {
		rawPath = raw
	}
	return path, rawPath, nil
}
func breakpointOrdinaryHeaders(fields []HTTPHeaderField) []breakpointservice.HeaderField {
	result := make([]breakpointservice.HeaderField, 0, len(fields))
	for _, f := range fields {
		if !strings.HasPrefix(f.Name, ":") {
			result = append(result, breakpointservice.HeaderField{Name: f.Name, Value: f.Value})
		}
	}
	return result
}

func breakpointManagedHeader(name string) bool {
	switch strings.ToLower(name) {
	case "content-length", "transfer-encoding", "trailer":
		return true
	}
	return false
}

// normalizeBreakpointHeaders fills the effective ordinary-header slots from the
// draft, retaining transport-owned slots verbatim. Draft framing never creates,
// removes, or moves a managed field; entity changes normalize it separately.
func normalizeBreakpointHeaders(original []HTTPHeaderField, draft []breakpointservice.HeaderField) []HTTPHeaderField {
	ordinary := make([]HTTPHeaderField, 0, len(draft))
	for _, f := range draft {
		if !breakpointManagedHeader(f.Name) {
			ordinary = append(ordinary, HTTPHeaderField{Name: f.Name, Value: f.Value})
		}
	}
	fields := make([]HTTPHeaderField, 0, len(original)+len(ordinary))
	// Internal pseudo-header order is retained, never exposed to the editor.
	for _, f := range original {
		if strings.HasPrefix(f.Name, ":") {
			fields = append(fields, f)
		}
	}
	for _, f := range original {
		switch {
		case strings.HasPrefix(f.Name, ":"):
		case breakpointManagedHeader(f.Name):
			fields = append(fields, f)
		case len(ordinary) > 0:
			fields = append(fields, ordinary[0])
			ordinary = ordinary[1:]
		}
	}
	return append(fields, ordinary...)
}

func validateBreakpointHeaders(fields []breakpointservice.HeaderField, request bool, proto int, draft bool) error {
	hosts := 0
	for _, f := range fields {
		if !httpguts.ValidHeaderFieldName(f.Name) || strings.HasPrefix(f.Name, ":") {
			return fmt.Errorf("invalid ordinary header name %q", f.Name)
		}
		if !httpguts.ValidHeaderFieldValue(f.Value) {
			return fmt.Errorf("invalid header value for %s", f.Name)
		}
		if draft && breakpointManagedHeader(f.Name) {
			continue
		}
		name := strings.ToLower(f.Name)
		if proto >= 2 {
			switch name {
			case "connection", "keep-alive", "proxy-connection", "transfer-encoding", "upgrade":
				return fmt.Errorf("%s is not allowed on HTTP/2", f.Name)
			}
			if name == "te" && !strings.EqualFold(strings.TrimSpace(f.Value), "trailers") {
				return errors.New("HTTP/2 TE only supports trailers")
			}
		}
		if name == "host" {
			hosts++
			if !request || hosts > 1 || f.Value == "" || strings.ContainsAny(f.Value, "/?#@ \t\r\n") {
				return errors.New("host must be one nonempty request authority")
			}
			u, err := url.Parse("http://" + f.Value + "/")
			if err != nil || u.Hostname() == "" || u.User != nil {
				return errors.New("invalid Host authority")
			}
			if port := u.Port(); port != "" {
				n, err := strconv.Atoi(port)
				if err != nil || n < 1 || n > 65535 {
					return errors.New("invalid Host port")
				}
			}
		}
	}
	return nil
}

func (m effectiveHTTPMessage) validate(ctx context.Context, d breakpointservice.Decision) (breakpointservice.PreparedDecision, error) {
	request := m.resp == nil
	p := &preparedBreakpointDecision{fields: slices.Clone(m.result.fields), host: m.req.Host, method: m.req.Method, path: m.req.URL.Path, rawPath: m.req.URL.RawPath, rawQuery: m.req.URL.RawQuery}
	if !request {
		p.status = m.resp.StatusCode
	}
	fail := func(err error) (breakpointservice.PreparedDecision, error) { _ = p.Close(); return nil, err }
	if !request && (d.Method != nil || d.Path != nil || d.Query != nil) {
		return fail(errors.New("the request line of a response is read-only"))
	}
	if d.Method != nil {
		if err := validateBreakpointMethod(m.req.Method, *d.Method); err != nil {
			return fail(err)
		}
		p.method = *d.Method
	}
	if d.Path != nil {
		path, rawPath, err := breakpointPath(*d.Path)
		if err != nil {
			return fail(err)
		}
		p.path, p.rawPath = path, rawPath
	}
	if d.Query != nil {
		raw, err := breakpointservice.FormatQuery(m.query, *d.Query)
		if err != nil {
			return fail(err)
		}
		p.rawQuery = raw
	}
	if d.StatusCode != nil {
		if request {
			return fail(errors.New("request status is not editable"))
		}
		p.status = *d.StatusCode
		if p.status != m.resp.StatusCode && !breakpointservice.IsEditableStatus(p.status) {
			return fail(errors.New("new response status must be a registered code from 200 to 599"))
		}
	}
	statusChanged := !request && p.status != m.resp.StatusCode
	bodyless := !request && (m.req.Method == http.MethodHead || p.status == 204 || p.status == 304 || p.status < 200)
	newBody := !request && m.req.Method != http.MethodHead && (m.resp.StatusCode == 204 || m.resp.StatusCode == 304) && !bodyless
	if d.Headers != nil {
		if err := validateBreakpointHeaders(*d.Headers, request, m.req.ProtoMajor, true); err != nil {
			return fail(err)
		}
		p.fields = normalizeBreakpointHeaders(m.result.fields, *d.Headers)
		for _, f := range p.fields {
			if strings.EqualFold(f.Name, "Host") {
				p.host = f.Value
			}
		}
	}
	finalEncoding := breakpointEncoding(p.fields)
	encodingChanged := !slices.Equal(normalizedContentEncodingTokens(breakpointEncoding(m.result.fields)), normalizedContentEncodingTokens(finalEncoding))
	// A bodyless response has nothing to re-encode, so Content-Encoding is an
	// ordinary header there. An empty original is sent empty, like None.
	empty := m.body.buffered && m.body.info.Size == 0
	reencode := d.Body == nil && encodingChanged && !bodyless && !newBody && !empty
	if d.Body != nil || reencode {
		if bodyless {
			return fail(errors.New("this response status/method does not allow an entity body"))
		}
		if !newBody && m.body.info.Availability != "available" {
			return fail(errors.New("this body is not buffered: " + m.body.info.Reason))
		}
		if !request && p.status == 206 {
			return fail(errors.New("change status to 200 before replacing a partial-content body"))
		}
		var err error
		if p.body, p.length, err = m.prepareBody(ctx, d.Body, p.fields, finalEncoding); err != nil {
			return fail(err)
		}
		p.bodyChanged = true
		p.fields = rewrittenBodyFields(p.fields, p.length)
	}
	if statusChanged && bodyless {
		p.body, p.length, p.bodyChanged = http.NoBody, 0, true
		p.fields = stripBreakpointBodyFields(p.fields)
	} else if newBody && !p.bodyChanged {
		p.body, p.length, p.bodyChanged = http.NoBody, 0, true
		p.fields = rewrittenBodyFields(p.fields, 0)
	}
	if statusChanged && m.resp.StatusCode == 206 && p.status == 200 {
		p.fields = removeBreakpointHeader(p.fields, "Content-Range")
	}
	if request && p.method == http.MethodTrace && (p.method != m.req.Method || p.bodyChanged) {
		size := m.body.info.Size
		if p.bodyChanged {
			size = p.length
		}
		if size != 0 {
			return fail(errors.New("a TRACE request cannot carry a body"))
		}
	}
	// Draft framing has been discarded and entity changes have settled. Outgoing
	// ordinary fields still obey the protocol, including HTTP/2's framing ban.
	if err := validateBreakpointHeaders(breakpointOrdinaryHeaders(p.fields), request, m.req.ProtoMajor, false); err != nil {
		return fail(err)
	}
	var requestURI string
	if request {
		copyReq := m.req.Clone(m.req.Context())
		copyReq.Method, copyReq.Host = p.method, p.host
		copyReq.URL.Path, copyReq.URL.RawPath, copyReq.URL.RawQuery = p.path, p.rawPath, p.rawQuery
		requestURI = copyReq.URL.RequestURI()
		p.fields = rewriteRequestFields(copyReq, p.fields)
		// Validate layout on a detached request; retain routing from its context.
		if _, err := mitmproxy.WithRequestHeaderBlock(copyReq, rewriteBlock(p.fields, copyReq.Proto)); err != nil {
			return fail(err)
		}
	} else {
		for i := range p.fields {
			if p.fields[i].Name == ":status" {
				p.fields[i].Value = strconv.Itoa(p.status)
			}
		}
	}
	if m.req.ProtoMajor < 2 {
		var start string
		if request {
			start = p.method + " " + requestURI + " HTTP/1.1\r\n"
		} else {
			status := m.resp.Status
			if statusChanged || status == "" {
				status = strconv.Itoa(p.status) + " " + http.StatusText(p.status)
			}
			start = "HTTP/1.1 " + status + "\r\n"
		}
		size := len(start) + 2
		for _, f := range p.fields {
			if !strings.HasPrefix(f.Name, ":") {
				size += len(f.Name) + len(f.Value) + 4
			}
		}
		if size > 64*1024 {
			return fail(errors.New("HTTP/1 header block exceeds 64 KiB"))
		}
	}
	p.changed = p.bodyChanged || p.method != m.req.Method || p.path != m.req.URL.Path || p.rawPath != m.req.URL.RawPath || p.rawQuery != m.req.URL.RawQuery || p.host != m.req.Host || statusChanged || !slices.Equal(p.fields, m.result.fields)
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	return p, nil
}

func headerValues(fields []HTTPHeaderField, name string) []string {
	var result []string
	for _, f := range fields {
		if strings.EqualFold(f.Name, name) {
			result = append(result, f.Value)
		}
	}
	return result
}
func removeBreakpointHeader(fields []HTTPHeaderField, name string) []HTTPHeaderField {
	return slices.DeleteFunc(fields, func(f HTTPHeaderField) bool { return strings.EqualFold(f.Name, name) })
}
func stripBreakpointBodyFields(fields []HTTPHeaderField) []HTTPHeaderField {
	for _, name := range []string{"Content-Length", "Transfer-Encoding", "Trailer", "Content-MD5", "Digest", "Content-Digest", "Repr-Digest", "Content-Range", "Accept-Ranges"} {
		fields = removeBreakpointHeader(fields, name)
	}
	return fields
}
