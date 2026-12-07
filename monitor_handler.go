package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

type MonitorHTTPHandler struct {
	service    *MonitorService
	listChecks func(context.Context, int64) ([]CheckRecord, error)
}

func NewMonitorHTTPHandler(service *MonitorService) *MonitorHTTPHandler {
	return &MonitorHTTPHandler{
		service:    service,
		listChecks: service.ListChecks,
	}
}

func (h *MonitorHTTPHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req CreateMonitorRequest

	err := decodeJSON(w, r, &req)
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

func (h *MonitorHTTPHandler) List(w http.ResponseWriter, r *http.Request) {
	monitors, err := h.service.List(r.Context())

	if err != nil {
		slog.Error("list monitors", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	err = json.NewEncoder(w).Encode(monitors)
	if err != nil {
		slog.Error("write monitors response", "error", err)
	}

}

func (h *MonitorHTTPHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid monitor ID", http.StatusBadRequest)
		return
	}
	deleted, err := h.service.Delete(r.Context(), int64(id))
	if errors.Is(err, ErrInvalidMonitor) {
		http.Error(w, "invalid monitor ID", http.StatusBadRequest)
		return
	}
	if err != nil {
		slog.Error("delete monitor", "monitor_id", id, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if !deleted {
		http.Error(w, "monitor not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *MonitorHTTPHandler) UpdateInterval(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid monitor ID", http.StatusBadRequest)
		return
	}
	var newMonitor UpdateMonitorIntervalRequest
	err = decodeJSON(w, r, &newMonitor)
	if err != nil {
		http.Error(w, "invalid JSON request body", http.StatusBadRequest)
		return
	}

	monitor, err := h.service.UpdateInterval(
		r.Context(),
		int64(id),
		newMonitor.IntervalSeconds,
	)

	if errors.Is(err, ErrInvalidMonitor) {
		http.Error(w, "invalid monitor ID or interval", http.StatusBadRequest)
		return
	}

	if errors.Is(err, ErrMonitorNotFound) {
		http.Error(w, "monitor not found", http.StatusNotFound)
		return
	}

	if err != nil {
		slog.Error("update monitor interval", "monitor_id", id, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(monitor); err != nil {
		slog.Error("write updated monitor response", "error", err)
	}
}

func (h *MonitorHTTPHandler) Check(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid monitor ID", http.StatusBadRequest)
		return
	}

	result, err := h.service.Check(r.Context(), id)

	if errors.Is(err, ErrInvalidMonitor) {
		http.Error(w, "invalid monitor ID", http.StatusBadRequest)
		return
	}

	if errors.Is(err, ErrMonitorNotFound) {
		http.Error(w, "monitor not found", http.StatusNotFound)
		return
	}

	if err != nil {
		slog.Error("check monitor", "monitor_id", id, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)

	if err := json.NewEncoder(w).Encode(result); err != nil {
		slog.Error("write check response", "error", err)
	}
}

func (h *MonitorHTTPHandler) EnqueueCheck(publish checkPublisher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "invalid monitor ID", http.StatusBadRequest)
			return
		}

		ctx := r.Context()
		if _, err := h.service.repo.GetByID(ctx, id); err != nil {
			if errors.Is(err, ErrMonitorNotFound) {
				http.Error(w, "monitor not found", http.StatusNotFound)
				return
			}
			slog.Error("look up monitor", "monitor_id", id, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		jobID, err := randomToken()
		if err != nil {
			http.Error(w, "could not create job ID", http.StatusInternalServerError)
			return
		}
		job := CheckJob{
			JobID:     jobID,
			MonitorID: id,
			OwnerID:   ownerID(ctx),
		}

		publishCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()

		if err := publish(publishCtx, job); err != nil {
			slog.Error("publish check job", "job_id", jobID, "error", err)
			http.Error(w, "could not confirm check job", http.StatusServiceUnavailable)
			return
		}

		respondJSON(w, http.StatusAccepted, struct {
			JobID string `json:"job_id"`
		}{JobID: jobID})
	}
}

func (h *MonitorHTTPHandler) ListChecks(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid monitor ID", http.StatusBadRequest)
		return
	}

	result, err := h.listChecks(r.Context(), id)

	if errors.Is(err, ErrInvalidMonitor) {
		http.Error(w, "invalid monitor ID", http.StatusBadRequest)
		return
	}

	if errors.Is(err, ErrMonitorNotFound) {
		http.Error(w, "monitor not found", http.StatusNotFound)
		return
	}

	if err != nil {
		slog.Error("check monitor", "monitor_id", id, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	if err := json.NewEncoder(w).Encode(result); err != nil {
		slog.Error("write check response", "error", err)
	}
}
