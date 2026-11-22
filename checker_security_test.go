package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestCheckerClientDisablesProxy(t *testing.T) {
	if NewCheckerClient().Transport.(*http.Transport).Proxy != nil {
		t.Fatal("checker transport must not use environment proxies")
	}
}

func TestCheckerRejectsPrivateTargets(t *testing.T) {
	for _, target := range []string{"http://127.0.0.1", "http://10.0.0.1", "http://169.254.169.254", "http://[::1]", "http://[::ffff:127.0.0.1]", "http://192.0.2.1", "http://224.0.0.1", "http://[2001:db8::1]", "http://user:pass@example.com"} {
		t.Run(target, func(t *testing.T) {
			_, err := NewHTTPChecker(NewCheckerClient()).Check(context.Background(), target)
			if err == nil {
				t.Fatal("unsafe URL accepted")
			}
		})
	}
}

func TestCheckerDNSPinsValidatedAddress(t *testing.T) {
	lookups := 0
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		lookups++
		if lookups > 1 {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}
	sentinel := errors.New("dial stopped")
	dial := checkerDialContext(lookup, func(_ context.Context, _, address string) (net.Conn, error) {
		if address != "8.8.8.8:80" {
			t.Fatalf("dialed unresolved address: %s", address)
		}
		return nil, sentinel
	})
	if _, err := dial(context.Background(), "tcp", "rebinding.example:80"); !errors.Is(err, sentinel) {
		t.Fatalf("error = %v", err)
	}
	if lookups != 1 {
		t.Fatalf("resolved %d times", lookups)
	}
}

func TestCheckerRejectsMixedDNSAnswersBeforeDial(t *testing.T) {
	dial := checkerDialContext(func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("10.0.0.1")}, nil
	}, func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unsafe DNS set dialed")
		return nil, nil
	})
	if _, err := dial(context.Background(), "tcp", "mixed.example:80"); err == nil {
		t.Fatal("mixed DNS set accepted")
	}
}

func TestCheckerRedirectPrivateDestination(t *testing.T) {
	client := NewCheckerClient()
	// Simulate an initial public response without requiring external networking;
	// all subsequent hops use the real protected transport.
	protected := client.Transport
	client.Transport = checkerRedirectTransport{protected: protected}
	_, err := NewHTTPChecker(client).Check(context.Background(), "http://public.example")
	if err == nil || !strings.Contains(err.Error(), "not public") {
		t.Fatalf("redirect error = %v", err)
	}
}

type checkerRedirectTransport struct{ protected http.RoundTripper }

func (r checkerRedirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "public.example" {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"http://127.0.0.1/secret"}}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	}
	return r.protected.RoundTrip(req)
}

func TestCheckerSpecialPurposeAddresses(t *testing.T) {
	for _, value := range []string{"0.1.2.3", "100.64.0.1", "192.0.0.8", "192.88.99.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "240.0.0.1", "255.255.255.255", "::", "fc00::1", "fe80::1", "ff02::1", "64:ff9b::a00:1", "2002:7f00:1::1", "3fff::1"} {
		if checkerPublicIP(netip.MustParseAddr(value)) {
			t.Errorf("accepted %s", value)
		}
	}
	for _, value := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if !checkerPublicIP(netip.MustParseAddr(value)) {
			t.Errorf("rejected public %s", value)
		}
	}
}

func TestCheckerRejectsUnsafeRedirectURLs(t *testing.T) {
	client := NewCheckerClient()
	for _, target := range []string{"ftp://example.com", "http://user:pass@example.com"} {
		u, _ := url.Parse(target)
		if err := client.CheckRedirect(&http.Request{URL: u}, nil); err == nil {
			t.Errorf("accepted %s", target)
		}
	}
	u, _ := url.Parse("https://example.com")
	if err := client.CheckRedirect(&http.Request{URL: u}, make([]*http.Request, 10)); err == nil {
		t.Fatal("unbounded redirects")
	}
}
