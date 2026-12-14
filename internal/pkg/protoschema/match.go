package protoschema

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Ref links calls, captures and drafts to a definition set by its stable ID.
type Ref struct {
	SetID string `json:"setID"`
}

type Binding struct {
	ID, Endpoint string
	// Scope is empty for the entire endpoint, a qualified service or a full method path.
	Scope   string
	Enabled bool
}

func (b *Binding) Normalize() error {
	endpoint, err := Endpoint(b.Endpoint)
	if err != nil {
		return err
	}
	b.Endpoint = endpoint
	if _, _, valid := ParseMethod(b.Scope); b.Scope != "" && !valid && !protoreflect.FullName(b.Scope).IsValid() {
		return fmt.Errorf("invalid binding scope %q", b.Scope)
	}
	return nil
}

// Endpoint canonicalizes the connection target without consulting DNS or
// conflating a TLS connection with a cleartext one.
func Endpoint(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || u.Hostname() == "" || u.Path != "" && u.Path != "/" || strings.ContainsAny(raw, "?#") || strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("invalid gRPC endpoint")
	}
	host := u.Hostname()
	if ip, e := netip.ParseAddr(host); e == nil {
		if ip.Zone() != "" || ip.Is6() != strings.HasPrefix(u.Host, "[") {
			return "", fmt.Errorf("invalid IP authority")
		}
		host = ip.String()
	} else {
		if strings.HasPrefix(u.Host, "[") {
			return "", fmt.Errorf("invalid IP authority")
		}
		host, err = idna.Lookup.ToASCII(host)
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		if err != nil || host == "" || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
			return "", fmt.Errorf("invalid DNS name")
		}
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	} else {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", fmt.Errorf("invalid endpoint port")
		}
		port = strconv.Itoa(int(n))
	}
	return u.Scheme + "://" + net.JoinHostPort(host, port), nil
}

type MatchState string

const (
	Unmatched   MatchState = "unmatched"
	Matched     MatchState = "matched"
	Ambiguous   MatchState = "ambiguous"
	Unavailable MatchState = "unavailable"
)

type Match struct {
	State     MatchState
	Reason    string
	BindingID string
	Ref       Ref
}

type Target struct {
	Ref     Ref
	Methods []Method
	Binding Binding
	// Unbound sets alone are eligible for global fallback.
	Unbound bool
}

type candidate struct {
	ref     Ref
	ruleID  string
	methods map[string]bool
}

type matchKey struct{ endpoint, scope string }

// Catalog is immutable after publication. The proxy reads it without locking
// the library or touching SQLite.
type Catalog struct {
	bindings map[matchKey][]candidate
	fallback map[string][]candidate
}

func NewCatalog(targets []Target) *Catalog {
	c := &Catalog{bindings: make(map[matchKey][]candidate), fallback: make(map[string][]candidate)}
	methods := make(map[Ref]map[string]bool)
	for _, t := range targets {
		if !t.Unbound && !t.Binding.Enabled {
			continue
		}
		paths := methods[t.Ref]
		if paths == nil {
			paths = make(map[string]bool, len(t.Methods))
			for _, m := range t.Methods {
				paths[m.Path] = true
			}
			methods[t.Ref] = paths
		}
		item := candidate{ref: t.Ref, ruleID: t.Binding.ID, methods: paths}
		if t.Unbound {
			for path := range paths {
				c.fallback[path] = append(c.fallback[path], item)
			}
		} else {
			k := matchKey{t.Binding.Endpoint, t.Binding.Scope}
			c.bindings[k] = append(c.bindings[k], item)
		}
	}
	return c
}

func (c *Catalog) candidates(endpoint, path string) ([]candidate, string) {
	svc, _, ok := ParseMethod(path)
	if !ok {
		return nil, "path"
	}
	target, err := Endpoint(endpoint)
	if err != nil {
		return nil, "authority"
	}
	if c == nil {
		return nil, "library"
	}
	for i, scope := range [...]string{path, string(svc), ""} {
		if list := c.bindings[matchKey{target, scope}]; len(list) > 0 {
			return list, [...]string{"method", "service", "endpoint"}[i]
		}
	}
	return c.fallback[path], "unbound"
}

func (c *Catalog) Resolve(endpoint, path string) Match {
	list, reason := c.candidates(endpoint, path)
	if len(list) == 0 {
		return Match{State: Unmatched, Reason: reason}
	}
	selected := list[0]
	for _, candidate := range list[1:] {
		if selected.ref != candidate.ref {
			return Match{State: Ambiguous, Reason: reason}
		}
	}
	m := Match{State: Matched, Reason: reason, Ref: selected.ref, BindingID: selected.ruleID}
	if selected.ref.SetID == "" || !selected.methods[path] {
		m.State = Unavailable
	}
	return m
}

func (c *Catalog) Candidates(endpoint, path string) []Ref {
	list, _ := c.candidates(endpoint, path)
	var refs []Ref
	seen := map[Ref]bool{}
	for _, item := range list {
		if !seen[item.ref] {
			refs = append(refs, item.ref)
			seen[item.ref] = true
		}
	}
	return refs
}
