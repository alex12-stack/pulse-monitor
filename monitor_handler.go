package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

type MonitorHTTPHandler struct {
	service *MonitorService
}

func NewMonitorHTTPHandler(service *MonitorService) *MonitorHTTPHandler {
	return &MonitorHTTPHandler{service: service}
}

func (h *MonitorHTTPHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req CreateMonitorRequest

	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		http.Error(w, "invalid JSON request body", http.StatusBadRequest)
		return
	}

	monitor, err := h.service.Create(r.Context(), req.URL, req.IntervalSeconds)
	if errors.Is(err, ErrInvalidMonitor) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)

	if err := json.NewEncoder(w).Encode(monitor); err != nil {
		slog.Error("write created monitor response", "error", err)
	}
}
