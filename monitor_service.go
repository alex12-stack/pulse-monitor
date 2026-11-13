package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var ErrInvalidMonitor = errors.New("invalid monitor configuration")

type MonitorCreator interface {
	Create(ctx context.Context, url string, intervalSeconds int) (MonitorRecord, error)
}

type MonitorService struct {
	creator MonitorCreator
}

func NewMonitorService(creator MonitorCreator) *MonitorService {
	return &MonitorService{creator: creator}
}

func (s *MonitorService) Create(
	ctx context.Context,
	rawURL string,
	intervalSeconds int,
) (MonitorRecord, error) {
	cleanURL := strings.TrimSpace(rawURL)

	if cleanURL == "" {
		return MonitorRecord{}, fmt.Errorf(
			"%w: URL cannot be empty",
			ErrInvalidMonitor,
		)
	}

	parsedURL, err := url.Parse(cleanURL)
	if err != nil {
		return MonitorRecord{}, fmt.Errorf(
			"%w: parse URL: %v",
			ErrInvalidMonitor,
			err,
		)
	}

	if (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") ||
		parsedURL.Hostname() == "" {
		return MonitorRecord{}, fmt.Errorf(
			"%w: URL must use http or https and contain a hostname",
			ErrInvalidMonitor,
		)
	}

	if intervalSeconds < 10 || intervalSeconds > 3600 {
		return MonitorRecord{}, fmt.Errorf(
			"%w: interval must be between 10 and 3600 seconds, got %d",
			ErrInvalidMonitor,
			intervalSeconds,
		)
	}

	monitor, err := s.creator.Create(ctx, cleanURL, intervalSeconds)
	if err != nil {
		return MonitorRecord{}, fmt.Errorf(
			"create monitor in repository: %w",
			err,
		)
	}

	return monitor, nil
}
