package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

var ErrInvalidMonitor = errors.New("invalid monitor configuration")
var ErrMonitorNotFound = errors.New("monitor not found")
var ErrCheckJobAlreadySaved = errors.New("check job already saved")

type MonitorChecker interface {
	Check(ctx context.Context, targetURL string) (CheckResult, error)
}

type MonitorRepository interface {
	Create(ctx context.Context, url string, intervalSeconds int) (MonitorRecord, error)
	List(ctx context.Context) ([]MonitorRecord, error)
	UpdateInterval(ctx context.Context, id int64, intervalSeconds int) (MonitorRecord, error)
	Delete(ctx context.Context, id int64) (bool, error)
	GetByID(ctx context.Context, id int64) (MonitorRecord, error)
	SaveCheck(ctx context.Context, result CheckRecord) (CheckRecord, error)
	ListChecks(ctx context.Context, monitorID int64) ([]CheckRecord, error)
}

type MonitorService struct {
	repo    MonitorRepository
	checker MonitorChecker
	cache   MonitorCache
}

func NewMonitorService(repo MonitorRepository, checker MonitorChecker, cache MonitorCache) *MonitorService {
	return &MonitorService{repo: repo, checker: checker, cache: cache}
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

	if err := validateCheckerURL(parsedURL); err != nil {
		return MonitorRecord{}, fmt.Errorf("%w: %v", ErrInvalidMonitor, err)
	}

	if intervalSeconds < 10 || intervalSeconds > 3600 {
		return MonitorRecord{}, fmt.Errorf(
			"%w: interval must be between 10 and 3600 seconds, got %d",
			ErrInvalidMonitor,
			intervalSeconds,
		)
	}

	monitor, err := s.repo.Create(ctx, cleanURL, intervalSeconds)
	if err != nil {
		return MonitorRecord{}, fmt.Errorf(
			"create monitor in repository: %w",
			err,
		)
	}

	s.invalidateMonitorList(ctx)
	return monitor, nil
}

func (s *MonitorService) List(ctx context.Context) ([]MonitorRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.cache != nil {
		monitors, found, err := s.cache.GetList(ctx)
		if err != nil {
			slog.Warn("read monitor list cache", "error", err)
		} else if found {
			return monitors, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	monitors, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list monitors: %w", err)
	}
	if s.cache != nil {
		if err := s.cache.SetList(ctx, monitors); err != nil {
			slog.Warn("write monitor list cache", "error", err)
		}
	}
	return monitors, nil
}

func (s *MonitorService) UpdateInterval(ctx context.Context, id int64, intervalSeconds int) (MonitorRecord, error) {
	if id <= 0 {
		return MonitorRecord{}, fmt.Errorf(
			"%w: ID must be positive",
			ErrInvalidMonitor,
		)
	}
	if intervalSeconds < 10 || intervalSeconds > 3600 {
		return MonitorRecord{}, fmt.Errorf(
			"%w: interval seconds must be in 10..3600",
			ErrInvalidMonitor,
		)
	}
	monitor, err := s.repo.UpdateInterval(ctx, id, intervalSeconds)
	if err != nil {
		return MonitorRecord{}, fmt.Errorf(
			"update monitor %d interval: %w",
			id,
			err,
		)
	}

	s.invalidateMonitorList(ctx)
	return monitor, nil
}

func (s *MonitorService) Delete(ctx context.Context, id int64) (bool, error) {
	if id <= 0 {
		return false, fmt.Errorf(
			"%w: ID must be greater than 0",
			ErrInvalidMonitor,
		)
	}
	deleted, err := s.repo.Delete(ctx, id)
	if err != nil {
		return false, fmt.Errorf("delete monitor %d: %w", id, err)
	}
	if deleted {
		s.invalidateMonitorList(ctx)
	}
	return deleted, nil

}

func (s *MonitorService) Check(ctx context.Context, id int64) (CheckRecord, error) {
	return s.check(ctx, id, "")
}

func (s *MonitorService) check(
	ctx context.Context,
	id int64,
	jobID string,
) (CheckRecord, error) {
	if id <= 0 {
		return CheckRecord{}, ErrInvalidMonitor
	}

	monitor, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return CheckRecord{}, fmt.Errorf("get monitor %d: %w", id, err)
	}

	result, checkErr := s.checker.Check(ctx, monitor.URL)

	record := CheckRecord{
		MonitorID:  monitor.ID,
		DurationMS: result.Duration.Milliseconds(),
		JobID:      jobID,
	}

	if checkErr != nil {
		record.Error = checkErr.Error()
	} else {
		record.StatusCode = &result.StatusCode
	}

	if err := ctx.Err(); err != nil {
		return CheckRecord{}, fmt.Errorf("check monitor %d: %w", id, err)
	}

	saved, err := s.repo.SaveCheck(ctx, record)
	if err != nil {
		return CheckRecord{}, fmt.Errorf(
			"save check for monitor %d: %w",
			id,
			err,
		)
	}

	return saved, nil
}

func (s *MonitorService) ListChecks(ctx context.Context, monitorID int64) ([]CheckRecord, error) {
	if monitorID <= 0 {
		return nil, ErrInvalidMonitor
	}
	_, err := s.repo.GetByID(ctx, monitorID)
	if err != nil {
		return nil, fmt.Errorf("repo get by id %w", err)
	}

	records, err := s.repo.ListChecks(ctx, monitorID)
	if err != nil {
		return nil, fmt.Errorf("repo list checks %w", err)
	}
	return records, nil

}

// A committed mutation must still invalidate cache if the HTTP request was cancelled.
// Cleanup has its own short deadline; a Redis error must not hide database success.
func (s *MonitorService) invalidateMonitorList(ctx context.Context) {
	if s.cache == nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 200*time.Millisecond)
	defer cancel()
	if err := s.cache.InvalidateList(cleanupCtx); err != nil {
		slog.Warn("invalidate monitor list cache", "error", err)
	}
}
