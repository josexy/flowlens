package proxyservice

import (
	"bufio"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

func attachConditions(t *testing.T, s *ProxyService) conditions.State {
	t.Helper()
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "conditions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc := conditions.New(db)
	SetNetworkConditions(s, svc)
	svc.ServiceStartup(t.Context())
	t.Cleanup(func() { svc.ServiceShutdown() })
	c, err := svc.GetState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConditionPhases(t *testing.T) {
	svc := newTestProxyService(t, nil)
	c := attachConditions(t, svc)
	c.Enabled = true
	c.Global = conditions.Profile{Preset: conditions.Custom, DownloadKbps: conditions.Unlimited, UploadKbps: conditions.Unlimited, LatencyMS: 401, JitterMS: 50}
	for _, offset := range []int64{-50, 50, 0} {
		if offset == 0 {
			c.Global.JitterMS = 0
		}
		var err error
		c, err = svc.conditions.Apply(c)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Test(t, func(t *testing.T) {
			l := newConditionListener(t.Context(), svc.conditions)
			draws := 0
			l.draw = func(n int64) int64 {
				draws++
				if n != 101 {
					t.Fatal(n)
				}
				return offset + 50
			}
			req := httptest.NewRequest("GET", "https://example.com/", nil)
			sim := l.selectRequest(req, req.URL.String())
			if sim == nil {
				t.Fatal("no selection")
			}
			defer sim.finish()
			sim.wait.release = make(chan struct{}) // keep timed waits inside the synctest clock
			req.Method = "DELETE"
			req.URL.Host = "other"
			if err := sim.delay(true); err != nil {
				t.Fatal(err)
			}
			if err := sim.delay(false); err != nil {
				t.Fatal(err)
			}
			total := 401 + offset
			if (offset == 0 && draws != 0) || (offset != 0 && draws != 1) || sim.upload.snapshot().DelayMicros != total/2*1000 || sim.download.snapshot().DelayMicros != (total-total/2)*1000 {
				t.Fatal(draws, sim.upload.snapshot(), sim.download.snapshot())
			}
		})
	}
}

func TestConditionProxyRestart(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	c := attachConditions(t, s)
	c.Enabled = true
	c.Global = conditions.Profile{Preset: conditions.Custom, UploadKbps: 1, DownloadKbps: 1, LatencyMS: 60000}
	if _, err := s.conditions.Apply(c); err != nil {
		t.Fatal(err)
	}
	client := startRecordingTestProxy(t, s)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer origin.Close()
	done := make(chan error, 1)
	go func() {
		resp, err := client.Get(origin.URL)
		if err == nil {
			resp.Body.Close()
		}
		done <- err
	}()
	deadline := time.Now().Add(time.Second)
	for len(s.trafficEntries.Values()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("not admitted")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := s.Restart(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("old transfer continued")
	}
	_, l := newestLifecycle(t, s)
	requireSettled(t, l)
	if _, ok := s.conditions.Match("GET", origin.URL); !ok {
		t.Fatal("restart disabled policy")
	}
}

func enableConditionRule(t *testing.T, s *ProxyService, method, pattern string, delay int64) conditions.State {
	t.Helper()
	c := attachConditions(t, s)
	c.Mode = conditions.ByRules
	c.Enabled = true
	c.Rules = []conditions.Rule{{Meta: ruleset.Meta{Name: "original", Enabled: true, URLPattern: pattern}, Method: method, Profile: conditions.Profile{Preset: conditions.Custom, DownloadKbps: 800, UploadKbps: 800, LatencyMS: delay}}}
	c, err := s.conditions.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConditionMixedPathEncoding(t *testing.T) {
	svc := newTestProxyService(t, nil)
	c := attachConditions(t, svc)
	c.Enabled, c.Mode = true, conditions.ByRules
	rule := func(name, pattern string) conditions.Rule {
		return conditions.Rule{Meta: ruleset.Meta{Name: name, Enabled: true, URLPattern: pattern}, Method: "GET", Profile: conditions.Preset("3g")}
	}
	c.Rules = []conditions.Rule{
		rule("slash", "*/a/b*"),
		rule("unicode", "https://example.org/%E4%B8%AD/a%2Fb?x=%2f&x=2"),
		rule("braces", "*/a%7Bb%7D/a%2fb"),
		rule("fallback", "*"),
	}
	if _, err := svc.conditions.Apply(c); err != nil {
		t.Fatal(err)
	}
	listener := newConditionListener(t.Context(), svc.conditions)
	for _, tc := range []struct{ target, want string }{
		{"/中/a%2Fb?x=%2f&x=2", "unicode"},
		{"/%E4%B8%AD/a%2Fb?x=%2f&x=2", "unicode"},
		{"/a{b}/a%2fb", "braces"},
		{"/中/a/b?x=%2f&x=2", "slash"},
		{"/中/a%2fb?x=%2f&x=2", "fallback"},
		{"/中/a%2Fb?x=2&x=%2f", "fallback"},
	} {
		req := httptest.NewRequest("GET", "https://example.org"+tc.target, nil)
		before := *req.URL
		sim := listener.selectRequest(req, req.URL.String())
		if sim == nil {
			t.Fatalf("%s: missing selection", tc.target)
		}
		sim.finish()
		if got := sim.selection.RuleName; got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.target, got, tc.want)
		}
		if *req.URL != before {
			t.Errorf("%s: matching changed the request URL", tc.target)
		}
	}
}

func TestConditionProxyRoute(t *testing.T) {
	setTestConfigDir(t)
	svc := newTestProxyService(t, nil)
	c := enableConditionRule(t, svc, "GET", "*/limited", 45)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("X-Path", r.URL.Path); w.WriteHeader(204) }))
	defer origin.Close()
	client := startRecordingTestProxy(t, svc)
	p, _ := client.Transport.(*http.Transport).Proxy(nil)
	url := origin.URL + "/limited"
	for _, proxied := range []bool{false, true} {
		cfg := SendRequestConfig{TimeoutMs: 3000, ProxyMode: SendRequestProxyModeNone}
		if proxied {
			cfg.ProxyMode = SendRequestProxyModeCustom
			cfg.CustomProxy = p.String()
		}
		if _, err := svc.SendHTTPRequest(t.Context(), cfg, "GET", url, nil, SendRequestBody{BodyType: SendRequestBodyTypeNone}, nil); err != nil {
			t.Fatal(err)
		}
		e := &TrafficEntry{Type: "http", Method: "GET", URL: url, Request: &HTTPMessage{Proto: "HTTP/1.1"}}
		if result, err := svc.ResendRequestWithTrafficEntry(t.Context(), ResendConfig{Count: 1, UseProxy: proxied}, e, nil); err != nil || result.Success != 1 {
			t.Fatal(err, result)
		}
		if !proxied && len(svc.GetTraffic()) != 0 {
			t.Fatal("direct sends captured")
		}
	}
	if len(svc.GetTraffic()) != 2 {
		t.Fatal(len(svc.GetTraffic()))
	}
	for _, e := range svc.GetTraffic() {
		requireSettled(t, e.lifecycle)
		e, _ = svc.trafficEntries.Get(e.ID)
		o := e.NetworkConditions
		if o == nil || o.RuleName != "original" || o.Upload.DelayMicros <= 0 || o.Download.DelayMicros <= 0 || o.Response.BodySize != 0 || o.Download.BandwidthMicros != 0 {
			t.Fatal(o)
		}
	}
	if _, err := svc.SetRecordingPaused(true); err != nil {
		t.Fatal(err)
	}
	if err := svc.ClearTraffic(); err != nil {
		t.Fatal(err)
	}
	if err := svc.RestartCapture(false); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if time.Since(start) < 35*time.Millisecond || len(svc.GetTraffic()) != 0 {
		t.Fatal("paused admission", time.Since(start))
	}
	if _, err := svc.SetRecordingPaused(false); err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", p.Host, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\n\r\nGET %s/fast HTTP/1.1\r\nHost: %s\r\n\r\n", url, strings.TrimPrefix(origin.URL, "http://"), origin.URL, strings.TrimPrefix(origin.URL, "http://"))
	br := bufio.NewReader(conn)
	for _, path := range []string{"/limited", "/fast"} {
		res, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.Header.Get("X-Path") != path {
			t.Fatal(res.Header)
		}
	}
	c.Enabled = false
	if _, err := svc.conditions.Apply(c); err != nil {
		t.Fatal(err)
	}
	l := newConditionListener(t.Context(), svc.conditions)
	if l.selectRequest(httptest.NewRequest("GET", url, nil), url) != nil || l.scheduler.budgets != nil {
		t.Fatal("disabled shaping")
	}
}

func TestConditionExclusions(t *testing.T) {
	svc := newTestProxyService(t, nil)
	enableConditionRule(t, svc, "ALL", "*", 60000)
	l := newConditionListener(t.Context(), svc.conditions)
	for _, kind := range []string{"grpc", "ws", "connect", "http10"} {
		r := httptest.NewRequest("POST", "https://example.test/rpc", nil)
		switch kind {
		case "grpc":
			r.ProtoMajor = 2
			r.Header.Set("Content-Type", "application/grpc+proto")
		case "ws":
			r.Header.Set("Upgrade", "websocket")
		case "connect":
			r.Method = "CONNECT"
		case "http10":
			r.ProtoMinor = 0
		}
		if l.selectRequest(r, r.URL.String()) != nil {
			t.Fatal(kind)
		}
	}
}

func TestConditionOffDoesNotResolvePause(t *testing.T) {
	setTestConfigDir(t)
	s := newTestProxyService(t, nil)
	c := enableConditionRule(t, s, "ALL", "*", 60000)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer origin.Close()
	rules := attachBreakpointRules(t, s, breakpointservice.Rule{Name: "pause", URLPattern: "*", BreakRequest: true})
	client := startRecordingTestProxy(t, s)
	t.Cleanup(func() { rules.Broker.ResolveAll(breakpointservice.Abort) })
	for _, action := range []breakpointservice.Action{breakpointservice.Execute, breakpointservice.Abort} {
		done := make(chan error, 1)
		go func() {
			resp, err := client.Get(origin.URL)
			if err == nil {
				resp.Body.Close()
			}
			done <- err
		}()
		item := waitBreakpoint(t, rules.Broker, 0)
		for _, v := range []bool{false, true} {
			c.Enabled = v
			var err error
			c, err = s.conditions.Apply(c)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := rules.Broker.Resolve(item.PauseID, breakpointservice.Decision{Action: action}); err != nil {
			t.Fatal(err)
		}
		if err := <-done; (action == breakpointservice.Execute) != (err == nil) {
			t.Fatal(err)
		}
		_, life := newestLifecycle(t, s)
		requireSettled(t, life)
	}
}

func TestConditionPassthrough(t *testing.T) {
	setTestConfigDir(t)
	svc := newTestProxyService(t, nil)
	enableConditionRule(t, svc, "ALL", "*", 60000)
	client := startRecordingTestProxy(t, svc, "127.0.0.1")
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer origin.Close()
	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, e := range svc.GetTraffic() {
		if e.NetworkConditions != nil || e.Type != "tcp" {
			t.Fatal(e)
		}
	}
}
