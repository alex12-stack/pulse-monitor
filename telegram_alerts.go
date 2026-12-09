package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

type telegramSender struct {
	client *http.Client
	url    string
	chatID string
}

func (s telegramSender) sendWithRetry(ctx context.Context, notification alertNotification) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		var retry bool
		var delay time.Duration
		retry, delay, err = s.send(ctx, notification)
		if !retry || attempt == 3 {
			return err
		}
		if delay <= 0 {
			delay = time.Duration(attempt) * time.Second
		}
		if err := waitForAlertRetry(ctx, delay); err != nil {
			return err
		}
	}
	return err
}

func (s telegramSender) send(ctx context.Context, n alertNotification) (bool, time.Duration, error) {
	var message string
	switch n.Event {
	case alertDown:
		message = fmt.Sprintf("🔴 Pulse: монитор #%d недоступен. Три проверки подряд завершились с ошибкой.", n.MonitorID)
	case alertRecovered:
		duration := n.CheckedAt.Sub(n.OpenedAt).Round(time.Second)
		message = fmt.Sprintf("🟢 Pulse: монитор #%d восстановился. Инцидент длился %s.", n.MonitorID, duration)
	default:
		return false, 0, fmt.Errorf("unknown alert event %q", n.Event)
	}
	body, err := json.Marshal(map[string]string{"chat_id": s.chatID, "text": message})
	if err != nil {
		return false, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return false, 0, errors.New("invalid Telegram request URL")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return false, 0, ctx.Err()
		}
		// http.Client errors can include the bot token from the URL.
		return true, 0, errors.New("Telegram request failed")
	}
	defer resp.Body.Close()

	var result struct {
		OK         bool `json:"ok"`
		ErrorCode  int  `json:"error_code"`
		Parameters struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	decodeErr := json.NewDecoder(resp.Body).Decode(&result)
	if resp.StatusCode == http.StatusOK && decodeErr == nil && result.OK {
		return false, 0, nil
	}
	code := resp.StatusCode
	if code == http.StatusOK {
		if decodeErr != nil {
			return true, 0, errors.New("invalid Telegram response")
		}
		code = result.ErrorCode
	}
	retry := code == http.StatusTooManyRequests || code >= http.StatusInternalServerError
	return retry, time.Duration(result.Parameters.RetryAfter) * time.Second, fmt.Errorf("Telegram API rejected message (code %d)", code)
}

func waitForAlertRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
