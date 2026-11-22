package main

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

type CheckResult struct {
	StatusCode int
	Duration   time.Duration
}

type HTTPChecker struct {
	client *http.Client
}

// NewHTTPChecker accepts a trusted client for tests. Production callers must use
// NewCheckerClient to enforce public-only destinations and redirect protection.
func NewHTTPChecker(client *http.Client) *HTTPChecker {
	return &HTTPChecker{client: client}
}

func (c *HTTPChecker) Check(ctx context.Context, targetURL string) (CheckResult, error) {
	start := time.Now()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		targetURL,
		nil,
	)
	if err != nil {
		return CheckResult{
			Duration: time.Since(start),
		}, fmt.Errorf("create HTTP request: %w", err)
	}

	if err := validateCheckerURL(req.URL); err != nil {
		return CheckResult{Duration: time.Since(start)}, fmt.Errorf("validate HTTP request: %w", err)
	}

	resp, err := c.client.Do(req)

	if err != nil {
		return CheckResult{
			StatusCode: 0,
			Duration:   time.Since(start),
		}, fmt.Errorf("execute HTTP request: %w", err)
	}

	defer resp.Body.Close()

	return CheckResult{
		StatusCode: resp.StatusCode,
		Duration:   time.Since(start),
	}, nil
}
