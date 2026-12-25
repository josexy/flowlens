package proxyservice

import (
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"slices"
	"testing"

	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	http "github.com/josexy/xhttp"
	"github.com/josexy/xhttp/httptest"
)

// testKeyExchangeGroups are the groups that Go clients offer by default.
var testKeyExchangeGroups = []tls.CurveID{
	tls.X25519MLKEM768,
	tls.SecP256r1MLKEM768,
	tls.SecP384r1MLKEM1024,
	tls.X25519,
	tls.CurveP256,
	tls.CurveP384,
	tls.CurveP521,
}

// newKeyExchangeServer starts an HTTPS server that accepts a single key
// exchange group and responds with the negotiated one. The channel reports
// whether each ClientHello offered the group.
func newKeyExchangeServer(t *testing.T, group tls.CurveID) (*httptest.Server, <-chan bool) {
	t.Helper()
	offered := make(chan bool, 16)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, r.TLS.CurveID)
	}))
	server.EnableHTTP2 = true
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.TLS = &tls.Config{
		CurvePreferences: []tls.CurveID{group},
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			offered <- slices.Contains(hello.SupportedCurves, group)
			return nil, nil
		},
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server, offered
}

func assertNegotiatedKeyExchange(t *testing.T, transport http.RoundTripper, target string, want tls.CurveID) {
	t.Helper()
	response, err := (&http.Client{Transport: transport}).Get(target)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if string(body) != want.String() {
		t.Fatalf("status = %d, negotiated group = %q, want %q", response.StatusCode, body, want)
	}
}

// A server may select any group a profile lists, including one that needs a
// key share other than the first or a HelloRetryRequest.
func TestSyntheticProfilesCompleteOfferedKeyExchanges(t *testing.T) {
	profiles := []TLSClientHelloID{
		TLSClientHelloGolang,
		TLSClientHelloChromeAuto,
		TLSClientHelloFirefoxAuto,
		TLSClientHelloSafariAuto,
		TLSClientHelloEdgeAuto,
		TLSClientHelloIOSAuto,
		TLSClientHelloAndroid11OkHTTP,
	}
	// Explicit protocols build the ClientHello early to patch its ALPN.
	protocols := []SendRequestProtocol{SendRequestProtocolAuto, SendRequestProtocolHTTP1, SendRequestProtocolHTTP2}

	for _, group := range testKeyExchangeGroups {
		for _, profile := range profiles {
			server, offered := newKeyExchangeServer(t, group)
			probe := newSyntheticRoundTripper(true, SendRequestProtocolAuto, nil, profile)
			if response, err := (&http.Client{Transport: probe}).Get(server.URL); err == nil {
				_ = response.Body.Close()
			}
			probe.CloseIdleConnections()
			if !<-offered {
				continue
			}
			for _, protocol := range protocols {
				t.Run(fmt.Sprintf("%s/%s/%s", group, profile, protocol), func(t *testing.T) {
					transport := newSyntheticRoundTripper(true, protocol, nil, profile)
					defer transport.CloseIdleConnections()
					assertNegotiatedKeyExchange(t, transport, server.URL, group)
				})
			}
		}
	}
}

// The proxy mirrors the client's key shares upstream, so it must hold a private
// key for every share the origin can select.
func TestMITMCompletesKeyExchangesOfferedByGoClients(t *testing.T) {
	certDir := t.TempDir()
	svc := newTestProxyService(t, &settingservice.ProxyConfig{
		Mode:          settingservice.ProxyModeHTTP,
		Host:          "127.0.0.1",
		Port:          reserveTestTCPPort(t),
		CACertPath:    certDir + "/ca.crt",
		CAKeyPath:     certDir + "/ca.key",
		DisableProxy:  true,
		SkipVerifyTLS: true,
	})
	t.Cleanup(svc.baseCancel)
	writeCustomTestCA(t, svc.settingService)
	status, err := svc.Start()
	if err != nil {
		t.Fatalf("start MITM proxy: %v", err)
	}
	t.Cleanup(func() {
		if _, err := svc.Stop(); err != nil {
			t.Errorf("stop MITM proxy: %v", err)
		}
	})

	for _, group := range testKeyExchangeGroups {
		t.Run(group.String(), func(t *testing.T) {
			server, _ := newKeyExchangeServer(t, group)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatalf("parse server URL: %v", err)
			}
			target.Host = net.JoinHostPort("localhost", target.Port())
			transport := &http.Transport{
				Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: status.Address}),
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
			}
			defer transport.CloseIdleConnections()
			assertNegotiatedKeyExchange(t, transport, target.String(), group)
		})
	}
}
