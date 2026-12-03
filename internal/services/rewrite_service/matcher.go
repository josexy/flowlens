package rewriteservice

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/josexy/flowlens/internal/pkg/ruleset"
	"github.com/josexy/flowlens/internal/pkg/urlpattern"
)

// compiledRule is what matching an available rule needs.
type compiledRule struct {
	matcher *urlpattern.Matcher
	body    *bodyRegex
}

// Snapshot is immutable after publication. Match returns detached rule values.
type Snapshot ruleset.Snapshot[Rule, compiledRule]

type Match struct {
	Rule     Rule
	captures []string
	body     *bodyRegex
}

// CloneRule detaches a rule's header and query lists; strings are shared.
func CloneRule(r Rule) Rule {
	r.Action.Headers = slices.Clone(r.Action.Headers)
	r.Action.Query = slices.Clone(r.Action.Query)
	return r
}
func (s *Snapshot) Match(method, rawURL string) []Match {
	if s == nil || !s.State.Enabled || method == "CONNECT" {
		return nil
	}
	var matches []Match
	for _, entry := range s.Entries {
		rule := entry.Rule
		if !rule.Enabled || (rule.Method != "ALL" && rule.Method != method) {
			continue
		}
		captures := entry.Compiled.matcher.FindStringSubmatch(rawURL)
		if captures != nil {
			matches = append(matches, Match{CloneRule(rule), captures[1:], entry.Compiled.body})
		}
	}
	return matches
}
func (m Match) TargetURL() (string, error) {
	target, err := expandTarget(m.Rule.Action.TargetURL, m.captures)
	if err != nil {
		return "", err
	}
	if err := validateTarget(target); err != nil {
		return "", err
	}
	return target, nil
}

func expandTarget(template string, captures []string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(template); {
		if template[i] != '$' {
			b.WriteByte(template[i])
			i++
			continue
		}
		if i+1 < len(template) && template[i+1] == '$' {
			b.WriteByte('$')
			i += 2
			continue
		}
		if i+1 >= len(template) || template[i+1] != '{' {
			return "", errors.New("target captures must use ${1}; use $$ for a literal dollar")
		}
		end := strings.IndexByte(template[i+2:], '}')
		if end < 0 {
			return "", errors.New("unclosed target capture")
		}
		end += i + 2
		n, err := strconv.Atoi(template[i+2 : end])
		if err != nil || n < 1 || n > len(captures) {
			return "", errors.New("target capture is outside URL pattern capture range")
		}
		b.WriteString(captures[n-1])
		i = end + 1
	}
	return b.String(), nil
}

// Validate fixed components strictly, while checking capture-dependent scheme,
// host and port components only after expansion. A complete component stand-in
// is necessary: inserting a number inside a port or IPv6 literal is not valid.
func validateTargetTemplate(template string, count int) error {
	const marker = "\x01"
	if strings.ContainsAny(template, "\x00\x01\r\n\t ") {
		return errors.New("target URL contains control characters or whitespace")
	}
	captures := make([]string, count)
	for i := range captures {
		captures[i] = marker
	}
	masked, err := expandTarget(template, captures)
	if err != nil {
		return err
	}
	if strings.Contains(masked, "#") {
		return errors.New("target URL must not contain a fragment")
	}
	scheme, rest, ok := strings.Cut(masked, "://")
	if !ok {
		if !strings.HasPrefix(masked, marker) {
			return errors.New("target must be an absolute HTTP/HTTPS URL")
		}
		return validateTarget("https://rewrite.invalid" + strings.ReplaceAll(strings.TrimPrefix(masked, marker), marker, "00"))
	}
	if strings.Contains(scheme, marker) {
		scheme = "https"
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority, path := rest[:end], rest[end:]
	if strings.Contains(authority, "@") {
		return errors.New("target URL must not contain credentials")
	}
	host, port := authority, ""
	hasPort := false
	if strings.HasPrefix(authority, "[") {
		close := strings.IndexByte(authority, ']')
		if close < 0 {
			return errors.New("invalid target IPv6 authority")
		}
		host = authority[:close+1]
		if strings.Contains(host, marker) {
			host = "[::1]"
		}
		if close+1 < len(authority) {
			if authority[close+1] != ':' {
				return errors.New("invalid target authority")
			}
			port = authority[close+2:]
			hasPort = true
		}
	} else if colon := strings.LastIndexByte(authority, ':'); colon >= 0 {
		host = authority[:colon]
		port = authority[colon+1:]
		hasPort = true
	}
	if strings.Contains(host, marker) {
		host = "rewrite.invalid"
	}
	if strings.Contains(port, marker) {
		port = "443"
	}
	authority = host
	if hasPort {
		authority += ":" + port
	}
	return validateTarget(scheme + "://" + authority + strings.ReplaceAll(path, marker, "00"))
}

func validateTarget(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || strings.ContainsAny(u.Host, " \t\r\n") {
		return errors.New("target must be an absolute HTTP/HTTPS URL without credentials or fragment")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("invalid target port")
		}
	}
	return nil
}
func compileRule(r Rule) (compiledRule, error) {
	var c compiledRule
	if r.Action.Version != ConfigVersion {
		return c, fmt.Errorf("unsupported action version %d", r.Action.Version)
	}
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 256 {
		return c, errors.New("rule name must contain 1–256 bytes")
	}
	switch r.Method {
	case "ALL", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE":
	default:
		return c, errors.New("unsupported HTTP method")
	}
	var err error
	c.matcher, err = urlpattern.Compile(r.URLPattern)
	if err != nil {
		return c, err
	}
	switch r.Action.Type {
	case ActionRedirect:
		if r.Action.HostPolicy != "target" && r.Action.HostPolicy != "preserve" {
			return c, errors.New("invalid Host policy")
		}
		if err := validateTargetTemplate(r.Action.TargetURL, c.matcher.NumSubexp()); err != nil {
			return c, err
		}

	case ActionRequest, ActionResponse:
		for _, op := range r.Action.Headers {
			if err := validateOperation(op, true, r.Action.Type == ActionRequest); err != nil {
				return c, err
			}
		}
		for _, op := range r.Action.Query {
			if err := validateOperation(op, false, true); err != nil {
				return c, err
			}
		}
		if r.Action.Type == ActionResponse && len(r.Action.Query) != 0 {
			return c, errors.New("response actions cannot modify query")
		}
		c.body, err = compileBodyAction(r.Action.Body)
		if err != nil {
			return c, err
		}
	default:
		return c, errors.New("unsupported rewrite action")
	}
	return c, nil
}
func validateOperation(op FieldOperation, header, request bool) error {
	if op.Operation != "add" && op.Operation != "set" && op.Operation != "delete" {
		return errors.New("invalid field operation")
	}
	if op.Name == "" || !utf8.ValidString(op.Name+op.Value) {
		return errors.New("field name is required and fields must be UTF-8")
	}
	if !header {
		return nil
	}
	for _, b := range []byte(op.Name) {
		valid := b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(b))
		if !valid {
			return errors.New("invalid header name")
		}
	}
	for _, b := range []byte(op.Value) {
		if b == 127 || b < 32 && b != '\t' {
			return errors.New("invalid header value")
		}
	}
	switch strings.ToLower(op.Name) {
	case "host":
		if !request || op.Operation != "set" || strings.TrimSpace(op.Value) == "" || strings.ContainsAny(op.Value, "/?#@ \t") {
			return errors.New("host only supports setting a nonempty request authority")
		}
		if err := validateTarget("http://" + op.Value + "/"); err != nil {
			return errors.New("invalid Host authority")
		}
	case "content-length", "transfer-encoding", "content-encoding", "connection", "proxy-connection", "keep-alive", "upgrade", "te", "trailer", "proxy-authenticate", "proxy-authorization":
		return fmt.Errorf("header %s is managed by the transport", op.Name)
	}
	return nil
}
