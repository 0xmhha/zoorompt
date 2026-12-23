package egress

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrNonLoopbackAddress is returned when a loopback-only request resolves to a non-loopback IP (D-10d, RT-10).
	ErrNonLoopbackAddress = errors.New("resolved IP is not loopback (D-10d)")
	// ErrRedirectRefused is returned when a loopback-only HTTP endpoint emits any 3xx redirect (D-10d, RT-10).
	ErrRedirectRefused = errors.New("HTTP redirect refused on loopback client (D-10d)")
)

// LoopbackResolver abstracts DNS lookup so DNS-rebinding tests (RT-10) can run deterministically offline.
type LoopbackResolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// ValidateLoopbackEndpoint checks scheme and literal IP syntax before dialing.
func ValidateLoopbackEndpoint(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid loopback URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: unsupported scheme %q", ErrNonLoopbackAddress, u.Scheme)
	}
	if u.User != nil {
		return fmt.Errorf("%w: userinfo not allowed in loopback URL", ErrNonLoopbackAddress)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("%w: empty hostname", ErrNonLoopbackAddress)
	}
	if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() {
		return fmt.Errorf("%w: literal IP %s", ErrNonLoopbackAddress, ip.String())
	}
	return nil
}

// NewLoopbackDialContext resolves host via resolver, requires EVERY returned IP to be loopback
// (127.0.0.0/8 or ::1), and dials the verified IP literal directly to eliminate DNS-rebinding TOCTOU (D-10d, RT-10).
func NewLoopbackDialContext(timeout time.Duration, resolver LoopbackResolver) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid address %q: %v", ErrNonLoopbackAddress, addr, err)
		}
		host = strings.Trim(host, "[]")
		if ip := net.ParseIP(host); ip != nil {
			if !ip.IsLoopback() {
				return nil, fmt.Errorf("%w: %s", ErrNonLoopbackAddress, ip.String())
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}

		addrs, err := resolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("%w: lookup %q failed: %v", ErrNonLoopbackAddress, host, err)
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("%w: lookup %q returned no addresses", ErrNonLoopbackAddress, host)
		}
		// Fail closed if ANY resolved IP leaves loopback (blocks split-horizon / dual-stack rebinding).
		for _, ipAddr := range addrs {
			if !ipAddr.IP.IsLoopback() {
				return nil, fmt.Errorf("%w: host %q resolved to non-loopback IP %s", ErrNonLoopbackAddress, host, ipAddr.IP.String())
			}
		}
		target := net.JoinHostPort(addrs[0].IP.String(), port)
		return dialer.DialContext(ctx, network, target)
	}
}

// NewLoopbackHTTPClient builds an *http.Client restricted strictly to dial-time verified loopback IPs
// with proxy disabled and ALL HTTP redirects refused (D-10d, RT-10).
// Defaults to a 5-minute timeout so local Ollama model inference does not abort prematurely (D-16).
func NewLoopbackHTTPClient(timeout time.Duration, resolver LoopbackResolver) *http.Client {
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	transport := &http.Transport{
		Proxy:               nil, // Never obey HTTP_PROXY/HTTPS_PROXY out of loopback.
		DialContext:         NewLoopbackDialContext(15*time.Second, resolver),
		ForceAttemptHTTP2:   false,
		MaxIdleConns:        4,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return fmt.Errorf("%w: attempted redirect to %s", ErrRedirectRefused, req.URL.Redacted())
		},
	}
}
