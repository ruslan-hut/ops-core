package documents

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"
)

// Image and document URLs come from people and from the pages they import, and
// the server fetching them sits next to services that trust the local network.
// So every outbound connection is checked at the moment of connecting, against
// the address actually dialled. That covers what a check on the URL wouldn't:
// redirects, and a name that resolves to something else by the time it's used.

// nonPublic lists what isn't the internet beyond what net/netip already names.
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64, reaches IPv4 inside
	netip.MustParsePrefix("2002::/16"),       // 6to4, reaches IPv4 inside
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
}

// checkPublicAddress refuses anything but a public address on a web port.
func checkPublicAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("bad address")
	}
	if p, err := strconv.Atoi(port); err != nil || (p != 80 && p != 443) {
		return fmt.Errorf("port %s not allowed", port)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("bad address")
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return fmt.Errorf("address not allowed")
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return fmt.Errorf("address not allowed")
		}
	}
	return nil
}

// guardedClient is an HTTP client whose every connection, redirects included,
// must pass check. No proxy: it would dial on the client's behalf, unchecked.
func guardedClient(timeout time.Duration, check func(address string) error) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error { return check(address) },
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: timeout,
			IdleConnTimeout:       30 * time.Second,
			MaxIdleConns:          10,
		},
	}
}
