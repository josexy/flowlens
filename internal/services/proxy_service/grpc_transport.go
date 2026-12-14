package proxyservice

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/josexy/flowlens/internal/pkg/protoschema"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

type GRPCMetadata struct {
	Enabled bool   `json:"enabled"`
	Name    string `json:"name"`
	Value   string `json:"value"`
}

type GRPCDraft struct {
	Endpoint        string               `json:"endpoint"`
	SkipVerifyTLS   bool                 `json:"skipVerifyTLS"`
	ProxyMode       SendRequestProxyMode `json:"proxyMode"`
	CustomProxy     string               `json:"customProxy"`
	TimeoutMS       int                  `json:"timeoutMS"`
	Compression     string               `json:"compression"`
	SendLimitMiB    int                  `json:"sendLimitMiB"`
	ReceiveLimitMiB int                  `json:"receiveLimitMiB"`
	Metadata        []GRPCMetadata       `json:"metadata"`
	Schema          protoschema.Ref      `json:"schema"`
	Method          string               `json:"method"`
	JSON            string               `json:"json"`
}

func NewGRPCDraft() GRPCDraft {
	return GRPCDraft{Endpoint: "https://", ProxyMode: SendRequestProxyModeNone, TimeoutMS: 30000, SendLimitMiB: 16, ReceiveLimitMiB: 16, Compression: "identity", JSON: "{}"}
}
func (cfg GRPCDraft) Clone() GRPCDraft { cfg.Metadata = slices.Clone(cfg.Metadata); return cfg }

func (cfg GRPCDraft) ValidateOptions() error {
	if cfg.TimeoutMS < 0 || cfg.TimeoutMS > 86400000 {
		return errors.New("gRPC deadline must be between 0 and 86400000 ms")
	}
	if cfg.SendLimitMiB < 1 || cfg.SendLimitMiB > 64 || cfg.ReceiveLimitMiB < 1 || cfg.ReceiveLimitMiB > 64 {
		return errors.New("gRPC message limits must be 1–64 MiB")
	}
	if cfg.Compression != "identity" && cfg.Compression != "gzip" {
		return errors.New("unsupported gRPC compression")
	}
	switch cfg.ProxyMode {
	case SendRequestProxyModeNone, SendRequestProxyModeSystem, SendRequestProxyModeMITM, SendRequestProxyModeCustom:
	default:
		return errors.New("invalid gRPC proxy mode")
	}
	return nil
}

func (s *ProxyService) grpcProxy(cfg GRPCDraft) (*url.URL, error) {
	if cfg.ProxyMode == SendRequestProxyModeMITM {
		s.mu.Lock()
		active, address, start := s.running, s.address, s.startProxyConfig
		s.mu.Unlock()
		if !active || start == nil || address == "" {
			return nil, errors.New("MITM proxy is not running")
		}
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
			host = "127.0.0.1"
			if ip.To4() == nil {
				host = "::1"
			}
		}
		scheme := "http"
		if start.Mode == settingservice.ProxyModeSOCKS5 {
			scheme = "socks5"
		}
		return &url.URL{Scheme: scheme, Host: net.JoinHostPort(host, port)}, nil
	}
	proxy, err := s.resolveSendRequestProxy(SendRequestConfig{ProxyMode: cfg.ProxyMode, CustomProxy: cfg.CustomProxy}, nil)
	if err != nil {
		return nil, err
	}
	if proxy == nil {
		if cfg.ProxyMode == SendRequestProxyModeSystem {
			return nil, errors.New("no system proxy is available")
		}
		return nil, nil
	}
	if proxy.Hostname() == "" || proxy.Path != "" && proxy.Path != "/" || proxy.RawQuery != "" || proxy.Fragment != "" {
		return nil, errors.New("invalid proxy URL")
	}
	switch normalizedProxyScheme(proxy) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, errors.New("unsupported proxy protocol")
	}
	return proxy, nil
}

// grpcConnection is the only transport entry point for typed calls and
// discovery. grpc-go handles TLS to the target after our tunnel is established.
func (s *ProxyService) grpcConnection(cfg GRPCDraft, roots *x509.CertPool, extra ...grpc.DialOption) (*grpc.ClientConn, error) {
	if err := cfg.ValidateOptions(); err != nil {
		return nil, err
	}
	endpoint, err := protoschema.Endpoint(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(endpoint)
	proxy, err := s.grpcProxy(cfg)
	if err != nil {
		return nil, err
	}
	dialer := s.networkDialer(&net.Dialer{})
	creds := insecure.NewCredentials()
	if u.Scheme == "https" {
		creds = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, InsecureSkipVerify: cfg.SkipVerifyTLS})
	}
	opts := []grpc.DialOption{
		grpc.WithAuthority(u.Host), grpc.WithTransportCredentials(creds), grpc.WithNoProxy(), grpc.WithDisableServiceConfig(), grpc.WithDisableRetry(),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return dialSyntheticPath(ctx, "tcp", u.Host, proxy, resolveUTLSClientHelloID(TLSClientHelloGolang), false, dialer)
		}),
		grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(cfg.SendLimitMiB<<20), grpc.MaxCallRecvMsgSize(cfg.ReceiveLimitMiB<<20))}
	return grpc.NewClient("passthrough:///"+u.Host, append(opts, extra...)...)
}

func grpcMetadataName(raw string) (string, error) {
	name := strings.ToLower(raw)
	if name == "" || strings.HasPrefix(name, "grpc-") {
		return "", errors.New("invalid or reserved metadata name")
	}
	switch name {
	case "host", "connection", "keep-alive", "transfer-encoding", "upgrade", "content-length", "content-type", "content-encoding", "accept-encoding", "te", "trailer", "user-agent", "proxy-authorization", "proxy-connection":
		return "", errors.New("transport-owned metadata")
	}
	for _, c := range raw {
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' {
			continue
		}
		return "", errors.New("invalid metadata name")
	}
	return name, nil
}

func grpcMetadata(rows []GRPCMetadata) (metadata.MD, error) {
	md := metadata.MD{}
	total := 0
	for i, r := range rows {
		if !r.Enabled {
			continue
		}
		name, err := grpcMetadataName(r.Name)
		if err != nil {
			return nil, fmt.Errorf("metadata row %d: %w", i+1, err)
		}
		total += len(name) + len(r.Value) + 32
		if total > 1<<20 {
			return nil, errors.New("gRPC metadata exceeds 1 MiB")
		}
		value := r.Value
		if strings.HasSuffix(name, "-bin") {
			if strings.ContainsAny(value, "\r\n") {
				return nil, fmt.Errorf("invalid base64 metadata row %d", i+1)
			}
			raw, err := base64.StdEncoding.Strict().DecodeString(value)
			if err != nil {
				raw, err = base64.RawStdEncoding.Strict().DecodeString(value)
			}
			if err != nil {
				return nil, fmt.Errorf("invalid base64 metadata row %d", i+1)
			}
			value = string(raw)
		} else {
			for _, c := range value {
				if c < 32 || c > 126 {
					return nil, fmt.Errorf("metadata row %d requires printable ASCII", i+1)
				}
			}
		}
		md.Append(name, value)
	}
	return md, nil
}

func CapturedGRPCMetadata(e *TrafficEntry) []GRPCMetadata {
	var out []GRPCMetadata
	if !IsGRPC(e) {
		return nil
	}
	for _, h := range e.Request.HeaderFields {
		name, err := grpcMetadataName(h.Name)
		if err != nil {
			continue
		}
		values := []string{h.Value}
		if strings.HasSuffix(name, "-bin") {
			values = strings.Split(h.Value, ",")
		}
		for _, v := range values {
			row := GRPCMetadata{Enabled: true, Name: name, Value: v}
			if _, err := grpcMetadata([]GRPCMetadata{row}); err == nil {
				out = append(out, row)
			}
		}
	}
	return out
}
