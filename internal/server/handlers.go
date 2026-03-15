package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/metrics"
)

// Handlers holds dependencies for HTTP handlers.
type Handlers struct {
	manager        *TestManager
	log            *slog.Logger
	rateLimitMax   config.Rate
	concurrencyMax config.Concurrency
	durationMax    config.HumanDuration
}

// NewHandlers creates a handler set.
func NewHandlers(manager *TestManager, log *slog.Logger, rateLimitMax config.Rate, concurrencyMax config.Concurrency, durationMax config.HumanDuration) *Handlers {
	return &Handlers{
		manager:        manager,
		log:            log,
		rateLimitMax:   rateLimitMax,
		concurrencyMax: concurrencyMax,
		durationMax:    durationMax,
	}
}

// HandleHealth returns 200 with {"status":"ok"}.
func (h *Handlers) HandleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// HandleCreateTest reads a TestConfig from the POST body and launches a test.
func (h *Handlers) HandleCreateTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// Limit request body to 1MB.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var cfg config.TestConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		respondError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	if err := cfg.Validate(); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := config.ValidateServerBounds(cfg, h.rateLimitMax, h.concurrencyMax, h.durationMax); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	id, err := h.manager.StartTest(cfg, h.log)
	if err != nil {
		if strings.Contains(err.Error(), "max concurrent") {
			respondError(w, http.StatusConflict, err.Error())
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{
		"test_id": string(id),
		"status":  "running",
	})
}

// HandleGetTestStatus returns the phase and progress of a test.
func (h *Handlers) HandleGetTestStatus(w http.ResponseWriter, r *http.Request) {
	id := extractTestID(r)
	if id == "" {
		respondError(w, http.StatusBadRequest, "missing test ID")
		return
	}

	rt, err := h.manager.GetStatus(config.TestID(id))
	if err != nil {
		respondError(w, http.StatusNotFound, err.Error())
		return
	}

	elapsed := time.Since(rt.Started)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"test_id": string(rt.ID),
		"phase":   string(rt.Phase),
		"elapsed": elapsed.Round(time.Millisecond).String(),
	})
}

// HandleGetTestMetrics returns the full Snapshot for a test.
func (h *Handlers) HandleGetTestMetrics(w http.ResponseWriter, r *http.Request) {
	id := extractTestID(r)
	if id == "" {
		respondError(w, http.StatusBadRequest, "missing test ID")
		return
	}

	snap, err := h.manager.GetMetrics(config.TestID(id))
	if err != nil {
		respondError(w, http.StatusNotFound, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(snap)
}

// HandleDeleteTest cancels a running test.
func (h *Handlers) HandleDeleteTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		respondError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	id := extractTestID(r)
	if id == "" {
		respondError(w, http.StatusBadRequest, "missing test ID")
		return
	}

	if err := h.manager.CancelTest(config.TestID(id)); err != nil {
		respondError(w, http.StatusNotFound, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "cancelled"})
}

// respondError writes a JSON error response.
func respondError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// extractTestID pulls the test ID from the URL path.
// Expects paths like /api/v1/test/{id} or /api/v1/test/{id}/metrics.
func extractTestID(r *http.Request) string {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/test/")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) == 0 || parts[0] == "" {
		return ""
	}
	return parts[0]
}

// responseForSnapshot is a type alias to avoid import cycles in tests.
type responseForSnapshot = metrics.Snapshot
