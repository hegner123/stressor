package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/metrics"
	"github.com/hegner123/stressor/internal/server"
)

// testServerSetup creates a stressor HTTP server and a target HTTP server
// for the engine to hit.
func testServerSetup(t *testing.T) (*httptest.Server, *httptest.Server) {
	t.Helper()

	// Target server the engine will stress.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("ok"))
	}))
	t.Cleanup(target.Close)

	// Stressor API server.
	log := testServerLogger()
	mgr := server.NewTestManager(1, log)
	handlers := server.NewHandlers(mgr, log,
		config.Rate(100000),
		config.Concurrency(10000),
		config.HumanDuration{Duration: time.Hour},
	)
	srv := server.NewServer(":0", "test-key", handlers, log)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	return ts, target
}

func testServerLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// authenticatedRequest creates a request with the test API key.
func authenticatedRequest(method, url string, body string) *http.Request {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, url, reader)
	req.Header.Set("X-API-Key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	return req
}

// TestServerIntegration_HappyPath verifies POST → poll status → GET metrics.
func TestServerIntegration_HappyPath(t *testing.T) {
	stressor, target := testServerSetup(t)
	client := &http.Client{Timeout: 10 * time.Second}

	// POST test.
	cfg := fmt.Sprintf(`{
		"host": %q,
		"endpoint": "/test",
		"rate": 10,
		"concurrency": 2,
		"duration": "1s"
	}`, target.URL)

	req := authenticatedRequest("POST", stressor.URL+"/api/v1/test", cfg)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 201 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST status = %d, want 201\nbody: %s", resp.StatusCode, body)
	}

	var createResp map[string]string
	json.NewDecoder(resp.Body).Decode(&createResp)
	testID := createResp["test_id"]
	if testID == "" {
		t.Fatal("missing test_id in response")
	}

	// Poll status until complete.
	var phase string
	for range 20 {
		time.Sleep(200 * time.Millisecond)
		req := authenticatedRequest("GET", fmt.Sprintf("%s/api/v1/test/%s", stressor.URL, testID), "")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET status: %v", err)
		}
		var statusResp map[string]any
		json.NewDecoder(resp.Body).Decode(&statusResp)
		resp.Body.Close()
		phase = statusResp["phase"].(string)
		if phase == "complete" || phase == "failed" {
			break
		}
	}

	if phase != "complete" {
		t.Fatalf("phase = %q, want complete", phase)
	}

	// GET metrics.
	req = authenticatedRequest("GET", fmt.Sprintf("%s/api/v1/test/%s/metrics", stressor.URL, testID), "")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("GET metrics: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("GET metrics status = %d, want 200", resp.StatusCode)
	}

	var snap metrics.Snapshot
	json.NewDecoder(resp.Body).Decode(&snap)
	if snap.TotalRequests <= 0 {
		t.Errorf("TotalRequests = %d, want > 0", snap.TotalRequests)
	}
	if snap.Phase != "complete" {
		t.Errorf("Phase = %q, want complete", snap.Phase)
	}
}

// TestServerIntegration_MaxConcurrent verifies 409 when at capacity.
func TestServerIntegration_MaxConcurrent(t *testing.T) {
	stressor, target := testServerSetup(t)
	client := &http.Client{Timeout: 10 * time.Second}

	// Start a long test.
	cfg := fmt.Sprintf(`{
		"host": %q,
		"endpoint": "/test",
		"rate": 5,
		"concurrency": 1,
		"duration": "5s"
	}`, target.URL)

	req := authenticatedRequest("POST", stressor.URL+"/api/v1/test", cfg)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST 1: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST 1 status = %d, want 201", resp.StatusCode)
	}

	// Second test should be rejected.
	req = authenticatedRequest("POST", stressor.URL+"/api/v1/test", cfg)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("POST 2: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 409 {
		t.Errorf("POST 2 status = %d, want 409", resp.StatusCode)
	}
}

// TestServerIntegration_Cancellation verifies DELETE cancels a running test.
func TestServerIntegration_Cancellation(t *testing.T) {
	stressor, target := testServerSetup(t)
	client := &http.Client{Timeout: 10 * time.Second}

	cfg := fmt.Sprintf(`{
		"host": %q,
		"endpoint": "/test",
		"rate": 5,
		"concurrency": 1,
		"duration": "10s"
	}`, target.URL)

	req := authenticatedRequest("POST", stressor.URL+"/api/v1/test", cfg)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	var createResp map[string]string
	json.NewDecoder(resp.Body).Decode(&createResp)
	resp.Body.Close()
	testID := createResp["test_id"]

	// Brief pause then cancel.
	time.Sleep(500 * time.Millisecond)

	req = authenticatedRequest("DELETE", fmt.Sprintf("%s/api/v1/test/%s", stressor.URL, testID), "")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("DELETE status = %d, want 200", resp.StatusCode)
	}

	// Wait for engine to finish.
	time.Sleep(500 * time.Millisecond)

	// Check phase is cancelled.
	req = authenticatedRequest("GET", fmt.Sprintf("%s/api/v1/test/%s", stressor.URL, testID), "")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("GET status: %v", err)
	}
	var statusResp map[string]any
	json.NewDecoder(resp.Body).Decode(&statusResp)
	resp.Body.Close()

	if statusResp["phase"] != "cancelled" {
		t.Errorf("phase = %v, want cancelled", statusResp["phase"])
	}
}

// TestServerIntegration_AuthEnforcement verifies 401 without API key.
func TestServerIntegration_AuthEnforcement(t *testing.T) {
	stressor, _ := testServerSetup(t)
	client := &http.Client{Timeout: 5 * time.Second}

	// POST without auth.
	resp, err := client.Post(stressor.URL+"/api/v1/test", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("POST without auth: status = %d, want 401", resp.StatusCode)
	}

	// GET without auth.
	resp, err = client.Get(stressor.URL + "/api/v1/test/fake-id")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("GET without auth: status = %d, want 401", resp.StatusCode)
	}

	// Health should work without auth.
	resp, err = client.Get(stressor.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("health: status = %d, want 200", resp.StatusCode)
	}
}
