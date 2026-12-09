package main

import "time"

type alertState struct {
	failures int
	openedAt *time.Time
}

type alertEvent string

const (
	alertDown      alertEvent = "DOWN"
	alertRecovered alertEvent = "RECOVERED"
	alertThreshold            = 3
)

func evaluateAlert(state alertState, success bool, checkedAt time.Time) (alertState, alertEvent) {
	if success {
		if state.openedAt != nil {
			return alertState{}, alertRecovered
		}
		return alertState{}, ""
	}
	if state.openedAt != nil {
		return state, ""
	}
	state.failures++
	if state.failures == alertThreshold {
		state.openedAt = &checkedAt
		return state, alertDown
	}
	return state, ""
}

func (c CheckRecord) succeeded() bool {
	return c.Error == "" && c.StatusCode != nil && *c.StatusCode >= 200 && *c.StatusCode < 400
}

type alertNotification struct {
	CheckID   int64      `json:"check_id"`
	MonitorID int64      `json:"monitor_id"`
	Event     alertEvent `json:"event"`
	OpenedAt  time.Time  `json:"opened_at"`
	CheckedAt time.Time  `json:"checked_at"`
}
