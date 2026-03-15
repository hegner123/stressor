package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
)

// testHandlers creates a Handlers with a test manager and a background HTTP
// server that the engine can hit.
func testHandlers(t *testing.T) (*Handlers, *httptest.Server) {
	t.Helper()
	// Target server for the engine to hit.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("ok"))
	}))
	t.Cleanup(target.Close)

	mgr := NewTestManager(1, testLogger())
	h := NewHandlers(mgr, testLogger(),
		config.Rate(100000),
		config.Concurrency(10000),
		config.HumanDuration{Duration: time.Hour},
	)
	return h, target
}

func validTestConfig(targetURL string) config.TestConfig {
	return config.TestConfig{
		Host:             config.Hostname(targetURL),
		Endpoint:         "/test",
		Method:           "GET",
		Rate:             10,
		Concurrency:      2,
		Duration:         config.HumanDuration{Duration: 1 * time.Second},
		Timeout:          config.HumanDuration{Duration: 5 * time.Second},
		ReuseConnections: true,
	}
}

// TestHandleHealth verifies the health endpoint returns 200.
func TestHandleHealth(t *testing.T) {
	h, _ := testHandlers(t)
	req := httptest.NewRequest("GET", "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	h.HandleHealth(rec, req)

	if rec.Code != 200 {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	var body map[string]string
	json.NewDecoder(rec.Body).Decode(&body)
	if body["status"] != "ok" {
		t.Errorf("status = %q, want ok", body["status"])
	}
}

// TestHandleCreateTest_Success verifies launching a test returns 201.
func TestHandleCreateTest_Success(t *testing.T) {
	h, target := testHandlers(t)
	cfg := validTestConfig(target.URL)
	body, _ := json.Marshal(cfg)

	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.HandleCreateTest(rec, req)

	if rec.Code != 201 {
		t.Fatalf("status = %d, want 201\nbody: %s", rec.Code, rec.Body.String())
	}

	var resp map[string]string
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["test_id"] == "" {
		t.Error("response missing test_id")
	}
	if len(resp["test_id"]) != 26 {
		t.Errorf("test_id = %q, want 26-char ULID", resp["test_id"])
	}
}

// TestHandleCreateTest_InvalidJSON verifies 400 on bad JSON.
func TestHandleCreateTest_InvalidJSON(t *testing.T) {
	h, _ := testHandlers(t)
	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader("{invalid"))
	rec := httptest.NewRecorder()
	h.HandleCreateTest(rec, req)

	if rec.Code != 400 {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

// TestHandleCreateTest_MissingFields verifies 400 on validation failure.
func TestHandleCreateTest_MissingFields(t *testing.T) {
	h, _ := testHandlers(t)
	body := `{"method":"GET"}`
	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleCreateTest(rec, req)

	if rec.Code != 400 {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	var resp map[string]string
	json.NewDecoder(rec.Body).Decode(&resp)
	if !strings.Contains(resp["error"], "validation") {
		t.Errorf("error = %q, want to contain 'validation'", resp["error"])
	}
}

// TestHandleCreateTest_MaxConcurrent verifies 409 when at capacity.
func TestHandleCreateTest_MaxConcurrent(t *testing.T) {
	h, target := testHandlers(t)

	// Start first test (uses 3s duration to stay running).
	cfg := validTestConfig(target.URL)
	cfg.Duration = config.HumanDuration{Duration: 3 * time.Second}
	body, _ := json.Marshal(cfg)

	req1 := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(string(body)))
	rec1 := httptest.NewRecorder()
	h.HandleCreateTest(rec1, req1)
	if rec1.Code != 201 {
		t.Fatalf("first test: status = %d, want 201", rec1.Code)
	}

	// Try second test — should get 409.
	req2 := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(string(body)))
	rec2 := httptest.NewRecorder()
	h.HandleCreateTest(rec2, req2)
	if rec2.Code != 409 {
		t.Errorf("second test: status = %d, want 409", rec2.Code)
	}
}

// TestManagerAndHandlers_Lifecycle verifies start → status → metrics → cancel.
func TestManagerAndHandlers_Lifecycle(t *testing.T) {
	h, target := testHandlers(t)

	// Start a test.
	cfg := validTestConfig(target.URL)
	cfg.Duration = config.HumanDuration{Duration: 5 * time.Second}
	body, _ := json.Marshal(cfg)

	reqCreate := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(string(body)))
	recCreate := httptest.NewRecorder()
	h.HandleCreateTest(recCreate, reqCreate)

	var createResp map[string]string
	json.NewDecoder(recCreate.Body).Decode(&createResp)
	testID := createResp["test_id"]

	// Brief pause to let the engine start.
	time.Sleep(200 * time.Millisecond)

	// Get status.
	reqStatus := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/test/%s", testID), nil)
	recStatus := httptest.NewRecorder()
	h.HandleGetTestStatus(recStatus, reqStatus)

	if recStatus.Code != 200 {
		t.Fatalf("status: code = %d, want 200", recStatus.Code)
	}

	// Get metrics (in-progress).
	reqMetrics := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/test/%s/metrics", testID), nil)
	recMetrics := httptest.NewRecorder()
	h.HandleGetTestMetrics(recMetrics, reqMetrics)

	if recMetrics.Code != 200 {
		t.Fatalf("metrics: code = %d, want 200", recMetrics.Code)
	}

	// Cancel the test.
	reqDelete := httptest.NewRequest("DELETE", fmt.Sprintf("/api/v1/test/%s", testID), nil)
	recDelete := httptest.NewRecorder()
	h.HandleDeleteTest(recDelete, reqDelete)

	if recDelete.Code != 200 {
		t.Errorf("delete: code = %d, want 200", recDelete.Code)
	}

	// Wait for the engine to finish after cancellation.
	time.Sleep(500 * time.Millisecond)

	// Verify cancelled phase.
	rt, err := h.manager.GetStatus(config.TestID(testID))
	if err != nil {
		t.Fatalf("GetStatus after cancel: %v", err)
	}
	if rt.Phase != config.PhaseCancelled {
		t.Errorf("phase = %q, want cancelled", rt.Phase)
	}
}

// TestHandleGetTestStatus_NotFound verifies 404 for unknown test ID.
func TestHandleGetTestStatus_NotFound(t *testing.T) {
	h, _ := testHandlers(t)
	req := httptest.NewRequest("GET", "/api/v1/test/NONEXISTENT", nil)
	rec := httptest.NewRecorder()
	h.HandleGetTestStatus(rec, req)

	if rec.Code != 404 {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

// TestNewServer_HealthNoAuth verifies health endpoint does not require auth.
func TestNewServer_HealthNoAuth(t *testing.T) {
	h, _ := testHandlers(t)
	srv := NewServer(":0", "secret", h, testLogger())

	ts := httptest.NewServer(srv.handler)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("health request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Errorf("health status = %d, want 200 (no auth required)", resp.StatusCode)
	}
}

// TestNewServer_ProtectedRequiresAuth verifies test endpoints require auth.
func TestNewServer_ProtectedRequiresAuth(t *testing.T) {
	h, _ := testHandlers(t)
	srv := NewServer(":0", "secret", h, testLogger())

	ts := httptest.NewServer(srv.handler)
	defer ts.Close()

	// POST without auth.
	resp, err := http.Post(ts.URL+"/api/v1/test", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 401 {
		t.Errorf("status = %d, want 401 (no API key)", resp.StatusCode)
	}
}

// TestNewServer_ListenAndServe verifies server starts and stops cleanly.
func TestNewServer_ListenAndServe(t *testing.T) {
	h, _ := testHandlers(t)
	srv := NewServer(":0", "secret", h, testLogger())

	ctx, cancel := context.WithCancel(context.Background())

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe(ctx)
	}()

	// Give server time to start.
	time.Sleep(100 * time.Millisecond)

	// Cancel context to trigger shutdown.
	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Errorf("ListenAndServe: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down within 5 seconds")
	}
}
