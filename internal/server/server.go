package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// Server is the stressor HTTP server.
type Server struct {
	addr    string
	handler http.Handler
	log     *slog.Logger
}

// NewServer creates a server with routes and middleware.
// Health bypasses API key authentication.
func NewServer(addr string, apiKey string, handlers *Handlers, log *slog.Logger) *Server {
	mux := http.NewServeMux()

	// Health endpoint: no auth.
	mux.HandleFunc("/api/v1/health", handlers.HandleHealth)

	// Protected endpoints.
	protected := http.NewServeMux()
	protected.HandleFunc("POST /api/v1/test", handlers.HandleCreateTest)
	protected.HandleFunc("GET /api/v1/test/{id}", handlers.HandleGetTestStatus)
	protected.HandleFunc("GET /api/v1/test/{id}/metrics", handlers.HandleGetTestMetrics)
	protected.HandleFunc("DELETE /api/v1/test/{id}", handlers.HandleDeleteTest)

	// Apply middleware chain: recovery → request-ID → API key → handler.
	authed := RecoveryMiddleware(log)(
		RequestIDMiddleware()(
			APIKeyMiddleware(apiKey)(protected),
		),
	)

	mux.Handle("/api/v1/test", authed)
	mux.Handle("/api/v1/test/", authed)

	return &Server{
		addr:    addr,
		handler: mux,
		log:     log,
	}
}

// Handler returns the server's HTTP handler for testing.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// ListenAndServe starts the HTTP server with graceful shutdown wired to context.
func (s *Server) ListenAndServe(ctx context.Context) error {
	srv := &http.Server{
		Addr:         s.addr,
		Handler:      s.handler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		s.log.Info("server starting", "addr", s.addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		s.log.Info("shutting down server")
		shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return srv.Shutdown(shutCtx)
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}
