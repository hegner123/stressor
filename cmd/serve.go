package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/server"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the HTTP server for remote test execution",
	RunE:  serveExecute,
}

var (
	flagAddr           string
	flagAPIKey         string
	flagDB             string
	flagMaxRate        int
	flagMaxConcurrency int
	flagMaxDuration    string
	flagMaxTests       int
)

func init() {
	f := serveCmd.Flags()
	f.StringVar(&flagAddr, "addr", ":8080", "listen address")
	f.StringVar(&flagAPIKey, "api-key", "", "API key for authentication (required)")
	f.StringVar(&flagDB, "db", "", "Postgres connection string (or set STRESSOR_DB_URL)")
	f.IntVar(&flagMaxRate, "max-rate", 100000, "maximum allowed rate per test")
	f.IntVar(&flagMaxConcurrency, "max-concurrency", 10000, "maximum allowed concurrency per test")
	f.StringVar(&flagMaxDuration, "max-duration", "1h", "maximum allowed test duration")
	f.IntVar(&flagMaxTests, "max-tests", 1, "maximum concurrent tests")

	rootCmd.AddCommand(serveCmd)
}

func serveExecute(cmd *cobra.Command, args []string) error {
	// API key is required.
	if flagAPIKey == "" {
		return fmt.Errorf("--api-key is required")
	}

	// Parse max duration.
	maxDur, err := time.ParseDuration(flagMaxDuration)
	if err != nil {
		return fmt.Errorf("invalid --max-duration %q: %w", flagMaxDuration, err)
	}

	// Check for DB URL from env if not set via flag.
	dbURL := flagDB
	if dbURL == "" {
		dbURL = os.Getenv("STRESSOR_DB_URL")
	}

	// Set up logger.
	logLevel := slog.LevelInfo
	if flagVerbose {
		logLevel = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel}))

	// Create manager and handlers.
	mgr := server.NewTestManager(flagMaxTests, log)
	handlers := server.NewHandlers(mgr, log,
		config.Rate(flagMaxRate),
		config.Concurrency(flagMaxConcurrency),
		config.HumanDuration{Duration: maxDur},
	)

	srv := server.NewServer(flagAddr, flagAPIKey, handlers, log)

	// Graceful shutdown.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Info("shutdown signal received")
		cancel()
		// Second signal = immediate exit.
		<-sigCh
		os.Exit(1)
	}()

	_ = dbURL // Storage integration will use this in Phase 7.

	return srv.ListenAndServe(ctx)
}
