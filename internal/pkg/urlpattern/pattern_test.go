package urlpattern

import (
	"slices"
	"strings"
	"testing"
)

func TestCapturesAndCaseBoundaries(t *testing.T) {
	for _, tt := range []struct {
		pattern, input string
		captures       []string
	}{
		{`HTTPS://API.EXAMPLE.COM/Users/*?token=*`, `https://api.example.com/Users/A%2fb?token=MiXeD`, []string{"A%2fb", "MiXeD"}},
		{`https://example.com/**`, `https://EXAMPLE.com/`, []string{"", ""}},
		{`https://example.com/**`, `https://example.com/Ab`, []string{"", "Ab"}},
		{`*://*.EXAMPLE.COM/Case/*`, `HTTPS://Sub.example.com/Case/X`, []string{"HTTPS", "Sub", "X"}},
		{`https://example.com/\*?a=*`, `https://example.com/*?a=`, []string{""}},
		{`https://example.com/exact`, `https://EXAMPLE.COM/exact`, []string{}},
		{`*EXAMPLE.COM/Case`, `https://example.com/Case`, []string{"https://"}},
		{`https://example.com/Case`, `https://example.com/case`, nil},
		{`https://example.com/?A=*`, `https://example.com/?a=x`, nil},
		{`https://example.com/a?b`, `https://example.com/axb`, nil},
		{`https://example.com/exact`, `https://example.com/exact/more`, nil},
		{`abc`, `xabc`, nil},
	} {
		t.Run(tt.input+"/"+tt.pattern, func(t *testing.T) {
			m, err := Compile(tt.pattern)
			if err != nil {
				t.Fatal(err)
			}
			got := m.FindStringSubmatch(tt.input)
			if tt.captures == nil {
				if got != nil {
					t.Fatalf("unexpected match: %q", got)
				}
				return
			}
			if len(got) == 0 || got[0] != tt.input || !slices.Equal(got[1:], tt.captures) {
				t.Fatalf("got %q, want original and captures %q", got, tt.captures)
			}
			if m.NumSubexp() != len(tt.captures) {
				t.Fatalf("capture count: %d", m.NumSubexp())
			}
		})
	}
}

func TestPatternValidation(t *testing.T) {
	for _, pattern := range []string{"", `a\?`, `a\`, string([]byte{0xff}), strings.Repeat("a", 16385)} {
		if _, err := Compile(pattern); err == nil {
			t.Fatalf("accepted %q", pattern)
		}
	}
	if _, err := Compile(strings.Repeat("a", 16384)); err != nil {
		t.Fatal(err)
	}
}
