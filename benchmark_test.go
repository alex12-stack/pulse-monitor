package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The injected trusted test client allows loopback; production uses NewCheckerClient.
func BenchmarkHTTPChecker(b *testing.B) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer server.Close()
	client := server.Client()
	defer client.CloseIdleConnections()
	checker := NewHTTPChecker(client)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := checker.Check(context.Background(), server.URL)
		if err != nil {
			b.Fatal(err)
		}
		if result.StatusCode != http.StatusNoContent {
			b.Fatalf("status=%d", result.StatusCode)
		}
	}
}
