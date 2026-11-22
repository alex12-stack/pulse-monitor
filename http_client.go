package main

import (
	"fmt"
	"net"
	"net/http"
	"time"
)

func NewCheckerClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{
		Timeout: 2 * time.Second,
	}

	transport.Proxy = nil
	transport.DialContext = checkerDialContext(net.DefaultResolver.LookupNetIP, dialer.DialContext)
	transport.TLSHandshakeTimeout = 2 * time.Second
	transport.ResponseHeaderTimeout = 3 * time.Second
	transport.IdleConnTimeout = 60 * time.Second

	return &http.Client{Transport: transport, Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("checker exceeded 10 redirects")
			}
			return validateCheckerURL(req.URL)
		},
	}
}
