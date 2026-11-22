package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// Only globally routable unicast destinations are suitable monitoring targets.
// These special-purpose ranges must be excluded in addition to IsGlobalUnicast.
var checkerBlockedNetworks = []netip.Prefix{
	netip.MustParsePrefix("168.63.129.16/32"), // Azure platform virtual IP
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func checkerPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range checkerBlockedNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func validateCheckerURL(u *url.URL) error {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("checker URL must use http or https")
	}
	if u.User != nil {
		return fmt.Errorf("checker URL must not contain credentials")
	}
	if u.Hostname() == "" {
		return fmt.Errorf("checker URL must contain a host")
	}
	return nil
}

type checkerLookup func(context.Context, string, string) ([]netip.Addr, error)
type checkerDial func(context.Context, string, string) (net.Conn, error)

// Resolve once, validate every answer before dialing any, and pass only a
// validated numeric address to the dialer: DNS cannot change between these steps.
func checkerDialContext(lookup checkerLookup, dial checkerDial) checkerDial {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("checker address: %w", err)
		}
		var ips []netip.Addr
		if ip, err := netip.ParseAddr(host); err == nil {
			ips = []netip.Addr{ip}
		} else {
			ips, err = lookup(ctx, "ip", host)
			if err != nil {
				return nil, fmt.Errorf("resolve checker host: %w", err)
			}
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("checker host has no addresses")
		}
		for _, ip := range ips {
			if !checkerPublicIP(ip) {
				return nil, fmt.Errorf("checker destination is not public: %s", ip)
			}
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
			if ctx.Err() != nil {
				break
			}
		}
		return nil, fmt.Errorf("dial checker destination %s: %w", strings.TrimSuffix(host, "."), lastErr)
	}
}
