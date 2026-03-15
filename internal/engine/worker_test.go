package engine

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hegner123/stressor/internal/config"
)

// TestBuildHTTPClient verifies transport configuration based on config.
func TestBuildHTTPClient(t *testing.T) {
	t.Run("keep-alive enabled", func(t *testing.T) {
		cfg := config.TestConfig{
			ReuseConnections: true,
			Concurrency:      10,
			Timeout:          config.HumanDuration{Duration: 5 * time.Second},
		}
		client := BuildHTTPClient(cfg)
		tr := client.Transport.(*http.Transport)
		if tr.DisableKeepAlives {
			t.Error("DisableKeepAlives should be false when ReuseConnections=true")
		}
		if tr.ForceAttemptHTTP2 {
			t.Error("ForceAttemptHTTP2 should be false")
		}
	})

	t.Run("keep-alive disabled", func(t *testing.T) {
		cfg := config.TestConfig{
			ReuseConnections: false,
			Concurrency:      5,
			Timeout:          config.HumanDuration{Duration: 5 * time.Second},
		}
		client := BuildHTTPClient(cfg)
		tr := client.Transport.(*http.Transport)
		if !tr.DisableKeepAlives {
			t.Error("DisableKeepAlives should be true when ReuseConnections=false")
		}
	})

	t.Run("redirect capture", func(t *testing.T) {
		cfg := config.TestConfig{
			Concurrency: 1,
			Timeout:     config.HumanDuration{Duration: 5 * time.Second},
		}
		client := BuildHTTPClient(cfg)

		// Create a server that redirects.
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/other", http.StatusMovedPermanently)
		}))
		defer srv.Close()

		resp, err := client.Get(srv.URL)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusMovedPermanently {
			t.Errorf("status = %d, want 301 (redirect captured, not followed)", resp.StatusCode)
		}
	})
}

// TestExecuteRequest_UserAgent verifies that all outgoing requests include
// the stressor User-Agent header for traffic identification.
func TestExecuteRequest_UserAgent(t *testing.T) {
	var receivedUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedUA = r.Header.Get("User-Agent")
		w.WriteHeader(200)
	}))
	defer srv.Close()

	cfg := config.TestConfig{
		Concurrency: 1,
		Timeout:     config.HumanDuration{Duration: 5 * time.Second},
	}
	client := BuildHTTPClient(cfg)

	ExecuteRequest(context.Background(), client, "GET", srv.URL, nil, "")

	if !strings.Contains(receivedUA, "stressor/") {
		t.Errorf("User-Agent = %q, want to contain 'stressor/'", receivedUA)
	}
	if !strings.Contains(receivedUA, "(load-test)") {
		t.Errorf("User-Agent = %q, want to contain '(load-test)'", receivedUA)
	}
}

// TestCategorizeError verifies error classification.
func TestCategorizeError(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		if got := CategorizeError(nil); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("deadline exceeded", func(t *testing.T) {
		if got := CategorizeError(context.DeadlineExceeded); got != "timeout" {
			t.Errorf("got %q, want timeout", got)
		}
	})

	t.Run("context canceled", func(t *testing.T) {
		if got := CategorizeError(context.Canceled); got != "context_cancelled" {
			t.Errorf("got %q, want context_cancelled", got)
		}
	})
}

// TestValidateResponse verifies status code and body substring checks.
func TestValidateResponse(t *testing.T) {
	t.Run("exact status match", func(t *testing.T) {
		cat, ok := ValidateResponse(200, nil, config.ResponseValidation{StatusCode: 200})
		if !ok {
			t.Error("expected pass")
		}
		if cat != "" {
			t.Errorf("category = %q, want empty", cat)
		}
	})

	t.Run("status mismatch", func(t *testing.T) {
		cat, ok := ValidateResponse(404, nil, config.ResponseValidation{StatusCode: 200})
		if ok {
			t.Error("expected fail")
		}
		if cat != "validation_status" {
			t.Errorf("category = %q, want validation_status", cat)
		}
	})

	t.Run("default 2xx check pass", func(t *testing.T) {
		_, ok := ValidateResponse(201, nil, config.ResponseValidation{})
		if !ok {
			t.Error("expected pass for 201 with default check")
		}
	})

	t.Run("default 2xx check fail", func(t *testing.T) {
		cat, ok := ValidateResponse(500, nil, config.ResponseValidation{})
		if ok {
			t.Error("expected fail for 500 with default check")
		}
		if cat != "validation_status" {
			t.Errorf("category = %q, want validation_status", cat)
		}
	})

	t.Run("body contains pass", func(t *testing.T) {
		_, ok := ValidateResponse(200, []byte(`{"status":"ok"}`), config.ResponseValidation{BodyContains: "ok"})
		if !ok {
			t.Error("expected pass")
		}
	})

	t.Run("body contains fail", func(t *testing.T) {
		cat, ok := ValidateResponse(200, []byte(`{"status":"ok"}`), config.ResponseValidation{BodyContains: "missing"})
		if ok {
			t.Error("expected fail")
		}
		if cat != "validation_body" {
			t.Errorf("category = %q, want validation_body", cat)
		}
	})
}

// TestExecuteRequest verifies end-to-end request execution against a test server.
func TestExecuteRequest(t *testing.T) {
	t.Run("200 OK", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(200)
			w.Write([]byte("ok"))
		}))
		defer srv.Close()

		cfg := config.TestConfig{
			Concurrency: 1,
			Timeout:     config.HumanDuration{Duration: 5 * time.Second},
		}
		client := BuildHTTPClient(cfg)

		code, latency, errCat := ExecuteRequest(context.Background(), client, "GET", srv.URL, nil, "")
		if code != 200 {
			t.Errorf("status = %d, want 200", code)
		}
		if latency <= 0 {
			t.Errorf("latency = %d, want > 0", latency)
		}
		if errCat != "" {
			t.Errorf("errCategory = %q, want empty", errCat)
		}
	})

	t.Run("500 error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
		}))
		defer srv.Close()

		cfg := config.TestConfig{
			Concurrency: 1,
			Timeout:     config.HumanDuration{Duration: 5 * time.Second},
		}
		client := BuildHTTPClient(cfg)

		code, _, errCat := ExecuteRequest(context.Background(), client, "GET", srv.URL, nil, "")
		if code != 500 {
			t.Errorf("status = %d, want 500", code)
		}
		if errCat != "" {
			t.Errorf("errCategory = %q, want empty (500 is not a transport error)", errCat)
		}
	})

	t.Run("connection refused", func(t *testing.T) {
		cfg := config.TestConfig{
			Concurrency: 1,
			Timeout:     config.HumanDuration{Duration: 1 * time.Second},
		}
		client := BuildHTTPClient(cfg)

		_, _, errCat := ExecuteRequest(context.Background(), client, "GET", "http://127.0.0.1:1", nil, "")
		if errCat != "connection_refused" {
			t.Errorf("errCategory = %q, want connection_refused", errCat)
		}
	})
}

// TestExecuteRequestWithValidation verifies validation integration.
func TestExecuteRequestWithValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	cfg := config.TestConfig{
		Concurrency: 1,
		Timeout:     config.HumanDuration{Duration: 5 * time.Second},
	}
	client := BuildHTTPClient(cfg)

	t.Run("validation pass", func(t *testing.T) {
		v := &config.ResponseValidation{StatusCode: 200, BodyContains: "ok"}
		var buf bytes.Buffer
		code, _, errCat := ExecuteRequestWithValidation(context.Background(), client, "GET", srv.URL, nil, "", v, &buf)
		if code != 200 {
			t.Errorf("status = %d, want 200", code)
		}
		if errCat != "" {
			t.Errorf("errCategory = %q, want empty", errCat)
		}
	})

	t.Run("body validation fail", func(t *testing.T) {
		v := &config.ResponseValidation{StatusCode: 200, BodyContains: "missing"}
		var buf bytes.Buffer
		_, _, errCat := ExecuteRequestWithValidation(context.Background(), client, "GET", srv.URL, nil, "", v, &buf)
		if errCat != "validation_body" {
			t.Errorf("errCategory = %q, want validation_body", errCat)
		}
	})
}
