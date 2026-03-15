package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/hegner123/stressor/internal/config"
)

// Version is set by the engine at init time for the User-Agent header.
var Version = "dev"

// userAgent identifies stressor traffic so target servers can trace the source.
func userAgent() string {
	return fmt.Sprintf("stressor/%s (load-test)", Version)
}

// setDefaultHeaders applies the User-Agent header and any custom headers.
func setDefaultHeaders(req *http.Request, headers map[string]string) {
	req.Header.Set("User-Agent", userAgent())
	for k, v := range headers {
		req.Header.Set(k, v)
	}
}

// BuildHTTPClient creates an HTTP client tuned for load testing.
func BuildHTTPClient(cfg config.TestConfig) *http.Client {
	keepAlive := cfg.ReuseConnections
	concurrency := int(cfg.Concurrency)

	transport := &http.Transport{
		MaxIdleConns:        concurrency + 10,
		MaxIdleConnsPerHost: concurrency + 10,
		IdleConnTimeout:     90 * time.Second,
		DisableKeepAlives:   !keepAlive,
		ForceAttemptHTTP2:   false,
		// Force HTTP/1.1 by disabling TLS ALPN negotiation for HTTP/2.
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{},
	}

	return &http.Client{
		Transport: transport,
		Timeout:   cfg.Timeout.Duration,
		// Capture redirect responses instead of following them.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// CategorizeError maps a Go error to a stressor error category string.
func CategorizeError(err error) string {
	if err == nil {
		return ""
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "context_cancelled"
	}

	var netErr *net.OpError
	if errors.As(err, &netErr) {
		msg := netErr.Error()
		if strings.Contains(msg, "connection refused") {
			return "connection_refused"
		}
		if strings.Contains(msg, "connection reset") {
			return "connection_reset"
		}
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dns_error"
	}

	msg := err.Error()
	if strings.Contains(msg, "tls") || strings.Contains(msg, "TLS") || strings.Contains(msg, "certificate") {
		return "tls_error"
	}

	return "read_error"
}

// ValidateResponse checks a response against validation rules.
// Returns the error category and whether validation passed.
func ValidateResponse(statusCode int, body []byte, v config.ResponseValidation) (string, bool) {
	// Status code check.
	if v.StatusCode != 0 {
		if statusCode != v.StatusCode {
			return "validation_status", false
		}
	} else {
		// Default: any 2xx is accepted.
		if statusCode < 200 || statusCode >= 300 {
			return "validation_status", false
		}
	}

	// Body substring check.
	if v.BodyContains != "" {
		if !strings.Contains(string(body), v.BodyContains) {
			return "validation_body", false
		}
	}

	return "", true
}

// bodyReadLimit is the maximum response body size read for validation.
const bodyReadLimit = 1 << 20 // 1MB

// ExecuteRequest sends a single HTTP request and returns timing data.
// Reads and discards the response body to free the connection.
func ExecuteRequest(ctx context.Context, client *http.Client, method string, url string, headers map[string]string, body string) (statusCode int, latencyUs int64, errCategory string) {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return 0, 0, CategorizeError(err)
	}

	setDefaultHeaders(req, headers)

	start := time.Now()
	resp, err := client.Do(req)
	latencyUs = time.Since(start).Microseconds()

	if err != nil {
		return 0, latencyUs, CategorizeError(err)
	}
	defer resp.Body.Close()

	// Drain body to allow connection reuse.
	io.Copy(io.Discard, resp.Body)

	return resp.StatusCode, latencyUs, ""
}

// ExecuteRequestWithValidation sends a request and validates the response.
// Reads the body into the provided buffer (up to 1MB) for validation.
func ExecuteRequestWithValidation(ctx context.Context, client *http.Client, method string, url string, headers map[string]string, body string, validation *config.ResponseValidation, buf *bytes.Buffer) (statusCode int, latencyUs int64, errCategory string) {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return 0, 0, CategorizeError(err)
	}

	setDefaultHeaders(req, headers)

	start := time.Now()
	resp, err := client.Do(req)
	latencyUs = time.Since(start).Microseconds()

	if err != nil {
		return 0, latencyUs, CategorizeError(err)
	}
	defer resp.Body.Close()

	if validation == nil {
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, latencyUs, ""
	}

	// Read body into buffer for validation.
	buf.Reset()
	limitedReader := io.LimitReader(resp.Body, bodyReadLimit)
	if _, err := io.Copy(buf, limitedReader); err != nil {
		return resp.StatusCode, latencyUs, "read_error"
	}
	// Drain any remaining body beyond the limit.
	io.Copy(io.Discard, resp.Body)

	category, ok := ValidateResponse(resp.StatusCode, buf.Bytes(), *validation)
	if !ok {
		return resp.StatusCode, latencyUs, category
	}

	return resp.StatusCode, latencyUs, ""
}

// formatURL builds the full URL from hostname and expanded path.
func formatURL(host config.Hostname, path string) string {
	return fmt.Sprintf("%s%s", host.Normalized(), path)
}
