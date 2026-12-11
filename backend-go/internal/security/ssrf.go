package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// ErrBlockedDestination is returned when an outbound call targets a private,
// loopback or link-local address (e.g. the 169.254.169.254 metadata service).
var ErrBlockedDestination = errors.New("destination address is not allowed")

var reservedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),          // RFC 1122 "this host on this network"
	netip.MustParsePrefix("10.0.0.0/8"),         // RFC 1918 private
	netip.MustParsePrefix("100.64.0.0/10"),      // RFC 6598 carrier-grade NAT
	netip.MustParsePrefix("127.0.0.0/8"),        // RFC 1122 loopback
	netip.MustParsePrefix("169.254.0.0/16"),     // RFC 3927 link-local / AWS IMDSv2
	netip.MustParsePrefix("172.16.0.0/12"),      // RFC 1918 private
	netip.MustParsePrefix("192.0.0.0/24"),       // RFC 6890 IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),       // RFC 5737 TEST-NET-1
	netip.MustParsePrefix("192.168.0.0/16"),     // RFC 1918 private
	netip.MustParsePrefix("198.18.0.0/15"),      // RFC 2544 benchmarking / internal cloud ranges
	netip.MustParsePrefix("198.51.100.0/24"),    // RFC 5737 TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),     // RFC 5737 TEST-NET-3
	netip.MustParsePrefix("224.0.0.0/4"),        // multicast
	netip.MustParsePrefix("240.0.0.0/4"),        // Class E reserved / broadcast
	netip.MustParsePrefix("::/128"),             // unspecified
	netip.MustParsePrefix("::1/128"),            // loopback
	netip.MustParsePrefix("64:ff9b::/96"),       // RFC 6052 NAT64 well-known prefix
	netip.MustParsePrefix("64:ff9b:1::/48"),     // RFC 8215 NAT64 local-use prefix
	netip.MustParsePrefix("100::/64"),           // RFC 6666 discard-only
	netip.MustParsePrefix("2001:db8::/32"),      // RFC 3849 documentation
	netip.MustParsePrefix("fc00::/7"),           // RFC 4193 ULA (incl. AWS fd00:ec2::254)
	netip.MustParsePrefix("fe80::/10"),          // link-local
	netip.MustParsePrefix("ff00::/8"),           // multicast
}

// ValidateMcpURL checks a tenant-configured MCP endpoint. HTTPS is required
// and private/local hosts are rejected unless allowLocal is set (local dev only).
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
	if !allowLocal {
		host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
			strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return ErrBlockedDestination
		}
		if ip := net.ParseIP(host); ip != nil && blockedIP(ip) {
			return ErrBlockedDestination
		}
	}
	return nil
}

func blockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsLoopback() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	// NAT64 addresses embed an IPv4 target in their trailing 32 bits; block them via reservedPrefixes.
	for _, p := range reservedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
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
		Proxy:                 nil,
		DialContext:           func(ctx context.Context, n, a string) (net.Conn, error) { return dialer.DialContext(ctx, n, a) },
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConnsPerHost:   8,
	}
	return &http.Client{Timeout: timeout, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // never follow redirects to other hosts
	}}
}
