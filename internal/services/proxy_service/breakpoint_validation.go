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
	fields               []HTTPHeaderField
	rawQuery, host       string
	status               int
	body                 io.ReadCloser
	length               int64
	changed, bodyChanged bool
}

func (p *preparedBreakpointDecision) Close() error {
	if p.body == nil {
		return nil
	}
	err := p.body.Close()
	p.body = nil
	return err
}

func breakpointQuery(raw string) []breakpointservice.QueryParam {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "&")
	rows := make([]breakpointservice.QueryParam, len(parts))
	for i, part := range parts {
		key, value, equals := strings.Cut(part, "=")
		decodedKey, err := url.QueryUnescape(key)
		if err != nil {
			decodedKey = key
		}
		decodedValue, err := url.QueryUnescape(value)
		if err != nil {
			decodedValue = value
		}
		rows[i] = breakpointservice.QueryParam{RowID: uint64(i + 1), Key: decodedKey, Value: decodedValue, RawSegment: part, HasEquals: equals}
	}
	return rows
}
func breakpointRawQuery(original, edited []breakpointservice.QueryParam) (string, error) {
	byID := make(map[uint64]breakpointservice.QueryParam, len(original))
	for _, row := range original {
		byID[row.RowID] = row
	}
	seen := make(map[uint64]bool, len(edited))
	parts := make([]string, 0, len(edited))
	for _, row := range edited {
		if row.RowID == 0 || seen[row.RowID] {
			return "", errors.New("query row IDs must be unique and nonzero")
		}
		seen[row.RowID] = true
		if old, ok := byID[row.RowID]; ok && old.Key == row.Key && old.Value == row.Value && old.HasEquals == row.HasEquals {
			parts = append(parts, old.RawSegment)
			continue
		}
		part := url.QueryEscape(row.Key)
		if row.HasEquals || row.Value != "" {
			part += "=" + url.QueryEscape(row.Value)
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "&"), nil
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

func validateBreakpointHeaders(fields []breakpointservice.HeaderField, request bool, proto int) error {
	hosts := 0
	for _, f := range fields {
		if !httpguts.ValidHeaderFieldName(f.Name) || strings.HasPrefix(f.Name, ":") {
			return fmt.Errorf("invalid ordinary header name %q", f.Name)
		}
		if !httpguts.ValidHeaderFieldValue(f.Value) {
			return fmt.Errorf("invalid header value for %s", f.Name)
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
	p := &preparedBreakpointDecision{fields: slices.Clone(m.result.fields), host: m.req.Host, rawQuery: m.req.URL.RawQuery}
	if !request {
		p.status = m.resp.StatusCode
	}
	fail := func(err error) (breakpointservice.PreparedDecision, error) { _ = p.Close(); return nil, err }
	if d.Query != nil {
		if !request {
			return fail(errors.New("response query is read-only"))
		}
		raw, err := breakpointRawQuery(m.query, *d.Query)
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
		if p.status != m.resp.StatusCode && (p.status < 200 || p.status > 599) {
			return fail(errors.New("new response status must be 200–599"))
		}
	}
	statusChanged := !request && p.status != m.resp.StatusCode
	bodyless := !request && (m.req.Method == http.MethodHead || p.status == 204 || p.status == 304 || p.status < 200)
	newBody := !request && m.req.Method != http.MethodHead && (m.resp.StatusCode == 204 || m.resp.StatusCode == 304) && !bodyless
	if d.Headers != nil {
		if err := validateBreakpointHeaders(*d.Headers, request, m.req.ProtoMajor); err != nil {
			return fail(err)
		}
		p.fields = nil
		// Internal pseudo-header order is retained, never exposed to the editor.
		for _, f := range m.result.fields {
			if strings.HasPrefix(f.Name, ":") {
				p.fields = append(p.fields, f)
			}
		}
		for _, f := range *d.Headers {
			p.fields = append(p.fields, HTTPHeaderField{Name: f.Name, Value: f.Value})
			if strings.EqualFold(f.Name, "Host") {
				p.host = f.Value
			}
		}
		// Framing remains transport-owned when no entity edit replaces it.
		for _, name := range []string{"Content-Length", "Transfer-Encoding", "Trailer"} {
			if !slices.Equal(headerValues(p.fields, name), headerValues(m.result.fields, name)) && d.BodyText == nil && (!statusChanged || !bodyless) {
				return fail(fmt.Errorf("%s is managed by the transport", name))
			}
		}
	}
	originalEncoding, finalEncoding := breakpointEncoding(m.result.fields), breakpointEncoding(p.fields)
	encodingChanged := !slices.Equal(normalizedContentEncodingTokens(originalEncoding), normalizedContentEncodingTokens(finalEncoding))
	if bodyless && d.BodyText != nil && *d.BodyText != "" {
		return fail(errors.New("this response status/method does not allow an entity body"))
	}
	// A bodyless response has nothing to re-encode, so Content-Encoding is an
	// ordinary header there.
	if d.BodyText != nil || encodingChanged && !bodyless {
		if bodyless {
			return fail(errors.New("this response body is read-only"))
		}
		if !newBody && !m.body.info.Editable {
			return fail(errors.New("this body is read-only: " + m.body.info.Reason))
		}
		if !newBody {
			if err := validateBreakpointTextType(m.body.info.ContentType); err != nil {
				return fail(err)
			}
		}
		if err := validateBreakpointTextType(firstHeaderFieldValue(p.fields, "Content-Type")); err != nil {
			return fail(err)
		}
		text := ""
		if d.BodyText != nil {
			text = *d.BodyText
		} else {
			data, err := rewritePayloadBytes(m.body.decoded)
			if err != nil {
				return fail(err)
			}
			text = string(data)
		}
		if !request && p.status == 206 {
			return fail(errors.New("change status to 200 before editing a partial-content body"))
		}
		var err error
		p.body, p.length, err = prepareBreakpointText(ctx, text, finalEncoding)
		if err != nil {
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
	if request {
		copyReq := m.req.Clone(m.req.Context())
		copyReq.Host, copyReq.URL.RawQuery = p.host, p.rawQuery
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
			u := *m.req.URL
			u.RawQuery = p.rawQuery
			start = m.req.Method + " " + u.RequestURI() + " HTTP/1.1\r\n"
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
	p.changed = p.bodyChanged || p.rawQuery != m.req.URL.RawQuery || p.host != m.req.Host || statusChanged || !slices.Equal(p.fields, m.result.fields)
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
