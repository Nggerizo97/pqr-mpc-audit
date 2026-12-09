package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

// ErrBlockedDestination is returned when an outbound call targets a private,
// loopback or link-local address (e.g. the 169.254.169.254 metadata service).
var ErrBlockedDestination = errors.New("destination address is not allowed")

// ValidateMcpURL checks a tenant-configured MCP endpoint. HTTPS is required
// unless allowLocal is set (local development only).
func ValidateMcpURL(raw string, allowLocal bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid URL")
	}
	if u.User != nil {
		return fmt.Errorf("credentials in URL are not allowed")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowLocal {
			return fmt.Errorf("MCP endpoint must use https")
		}
	default:
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	return nil
}

func blockedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.Equal(net.IPv4bcast) ||
		// 100.64.0.0/10 carrier-grade NAT
		(ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xc0 == 64)
}

// SafeHTTPClient returns an http.Client whose dialer refuses non-public
// destinations at connect time (after DNS resolution, so DNS rebinding cannot
// bypass it) unless allowLocal is set.
func SafeHTTPClient(timeout time.Duration, allowLocal bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !allowLocal {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); ip == nil || blockedIP(ip) {
				return ErrBlockedDestination
			}
			return nil
		}
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           func(ctx context.Context, n, a string) (net.Conn, error) { return dialer.DialContext(ctx, n, a) },
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConnsPerHost:   8,
	}
	return &http.Client{Timeout: timeout, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // never follow redirects to other hosts
	}}
}
