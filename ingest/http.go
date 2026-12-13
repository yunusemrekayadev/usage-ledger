package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"
)

func (store Store) Handler(dashboard http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", store.health)
	mux.HandleFunc("POST /api/events", store.record)
	mux.HandleFunc("POST /api/replay", store.replay)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	})
	mux.Handle("/", dashboard)

	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		protected.ServeHTTP(w, r.WithContext(ctx))
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, err error) {
	code, status := "service_unavailable", http.StatusServiceUnavailable
	switch {
	case errors.Is(err, ErrInvalid):
		code, status = ErrInvalid.Error(), http.StatusBadRequest
	case errors.Is(err, ErrUnknown):
		code, status = ErrUnknown.Error(), http.StatusNotFound
	case errors.Is(err, ErrConflict):
		code, status = ErrConflict.Error(), http.StatusConflict
	default:
		slog.Warn("ledger request failed", "error", err)
	}
	writeJSON(w, status, map[string]string{"error": code})
}

func decode(w http.ResponseWriter, r *http.Request, data any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(data); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return ErrInvalid
	}
	return nil
}

func (store Store) health(w http.ResponseWriter, r *http.Request) {
	var ready bool
	if err := store.DB.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM meter)").Scan(&ready); err != nil || !ready {
		if err == nil {
			err = errors.New("meter catalog missing")
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (store Store) record(w http.ResponseWriter, r *http.Request) {
	var event Event
	if err := decode(w, r, &event); err != nil {
		writeError(w, err)
		return
	}
	event, err := event.Normalize(time.Now())
	if err != nil {
		writeError(w, err)
		return
	}
	receipt, err := store.Record(r.Context(), event)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusAccepted
	if receipt.State == "duplicate" {
		status = http.StatusOK
	}
	writeJSON(w, status, receipt)
}

func (store Store) replay(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Account string `json:"account"`
		Period  string `json:"period"`
	}
	if err := decode(w, r, &request); err != nil {
		writeError(w, err)
		return
	}
	count, err := store.Replay(r.Context(), request.Account, request.Period)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]int64{"hours_queued": count})
}
