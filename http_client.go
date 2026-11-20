package main

import (
	"net"
	"net/http"
	"time"
)

func NewCheckerClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{
		Timeout: 2 * time.Second,
	}

	transport.DialContext = dialer.DialContext
	transport.TLSHandshakeTimeout = 2 * time.Second
	transport.ResponseHeaderTimeout = 3 * time.Second
	transport.IdleConnTimeout = 60 * time.Second

	return &http.Client{Transport: transport, Timeout: 5 * time.Second}
}
