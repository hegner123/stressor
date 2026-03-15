package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hegner123/stressor/internal/metrics"
)

// binaryPath returns the path to the compiled stressor binary.
// Builds it once per test run if needed.
func binaryPath(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "stressor")
	cmd := exec.Command("go", "build", "-o", bin, "./")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build stressor: %v\n%s", err, out)
	}
	return bin
}

// TestCLI_HumanReport verifies that the run command produces a human-readable
// report on stdout when run against a test server.
func TestCLI_HumanReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	bin := binaryPath(t)
	cmd := exec.Command(bin, "run",
		"--host", srv.URL,
		"--endpoint", "/test",
		"--rate", "10",
		"--duration", "1s",
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("stressor run failed: %v\n%s", err, out)
	}

	output := string(out)
	if !strings.Contains(output, "Stress Test Results") {
		t.Errorf("expected human report in output:\n%s", output)
	}
}

// TestCLI_JSONOutput verifies that --json produces valid JSON matching
// the Snapshot struct.
func TestCLI_JSONOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()

	bin := binaryPath(t)
	cmd := exec.Command(bin, "run",
		"--host", srv.URL,
		"--endpoint", "/test",
		"--rate", "10",
		"--duration", "1s",
		"--json",
	)

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("stressor run --json failed: %v\n%s", err, out)
	}

	var snap metrics.Snapshot
	if err := json.Unmarshal(out, &snap); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, out)
	}

	if snap.TotalRequests <= 0 {
		t.Errorf("TotalRequests = %d, want > 0", snap.TotalRequests)
	}
	if snap.Phase != "complete" {
		t.Errorf("Phase = %q, want complete", snap.Phase)
	}
}

// TestCLI_ConfigFileWithFlagOverride verifies that CLI flags take precedence
// over config file values.
func TestCLI_ConfigFileWithFlagOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()

	// Write config with rate=5.
	cfgContent := fmt.Sprintf(`{
		"host": %q,
		"endpoint": "/test",
		"rate": 5,
		"duration": "1s"
	}`, srv.URL)

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0644); err != nil {
		t.Fatal(err)
	}

	bin := binaryPath(t)
	cmd := exec.Command(bin, "run",
		"--config", cfgPath,
		"--rate", "20",
		"--json",
	)

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("stressor run --config + --rate failed: %v\n%s", err, out)
	}

	var snap metrics.Snapshot
	if err := json.Unmarshal(out, &snap); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}

	// With rate=20 for 1s, expect ~20 requests (not ~5 from config file).
	if snap.TargetRPS != 20.0 {
		t.Errorf("TargetRPS = %f, want 20.0 (flag should override config file)", snap.TargetRPS)
	}
}
