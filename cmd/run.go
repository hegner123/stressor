package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/hegner123/stressor/internal/config"
	"github.com/hegner123/stressor/internal/engine"
	"github.com/hegner123/stressor/internal/metrics"
)

var runCmd = &cobra.Command{
	Use:   "run",
	Short: "Execute a stress test from the command line",
	RunE:  runExecute,
}

// CLI flags for run command.
var (
	flagHost             string
	flagEndpoint         string
	flagMethod           string
	flagHeaders          []string
	flagRate             int
	flagConcurrency      int
	flagDuration         string
	flagTimeout          string
	flagWarmup           string
	flagConfigFile       string
	flagReuseConnections bool
)

func init() {
	f := runCmd.Flags()
	f.StringVar(&flagHost, "host", "", "target hostname (e.g. https://example.com)")
	f.StringVar(&flagEndpoint, "endpoint", "", "URL template (e.g. /api/{id})")
	f.StringVar(&flagMethod, "method", "", "HTTP method (default: GET)")
	f.StringArrayVar(&flagHeaders, "header", nil, "custom header (repeatable, format: Key: Value)")
	f.IntVar(&flagRate, "rate", 0, "target requests per second")
	f.IntVar(&flagConcurrency, "concurrency", 0, "number of concurrent workers")
	f.StringVar(&flagDuration, "duration", "", "test duration (e.g. 30s, 5m)")
	f.StringVar(&flagTimeout, "timeout", "", "per-request timeout (e.g. 5s)")
	f.StringVar(&flagWarmup, "warmup", "", "warmup period excluded from stats (e.g. 10s)")
	f.StringVar(&flagConfigFile, "config", "", "path to JSON config file")
	f.BoolVar(&flagReuseConnections, "reuse-connections", true, "enable HTTP keep-alive")

	rootCmd.AddCommand(runCmd)
}

// runExecute is the main entry point for the run command.
func runExecute(cmd *cobra.Command, args []string) error {
	cfg, err := buildRunConfig(cmd)
	if err != nil {
		return err
	}

	// Set up logger.
	logLevel := slog.LevelInfo
	if flagVerbose {
		logLevel = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel}))

	// Set up graceful shutdown.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Info("graceful shutdown initiated")
		cancel()
		// Second signal = immediate exit.
		<-sigCh
		os.Exit(1)
	}()

	// Create and run the engine.
	e := engine.New(cfg, log)

	// Live terminal progress.
	isTTY := term.IsTerminal(int(os.Stderr.Fd()))
	startTime := time.Now()

	// Progress ticker.
	var tickerDone chan struct{}
	if isTTY && !flagJSON {
		tickerDone = make(chan struct{})
		go runProgressTicker(ctx, e, startTime, tickerDone)
	}

	snap, err := e.Run(ctx)

	// Stop progress ticker.
	if tickerDone != nil {
		<-tickerDone
		// Clear the progress line.
		fmt.Fprint(os.Stderr, "\r\033[K")
	}

	if err != nil {
		return fmt.Errorf("test execution failed: %w", err)
	}

	// Output results.
	if flagJSON {
		return writeJSONOutput(os.Stdout, snap)
	}
	fmt.Fprint(os.Stdout, metrics.FormatHumanReport(snap))
	return nil
}

// buildRunConfig constructs a TestConfig from CLI flags and optional config file.
// CLI flags take precedence over config file values.
func buildRunConfig(cmd *cobra.Command) (config.TestConfig, error) {
	var cfg config.TestConfig

	// Load config file if specified.
	if flagConfigFile != "" {
		loaded, err := config.LoadConfigFile(flagConfigFile)
		if err != nil {
			return cfg, err
		}
		cfg = loaded
	}

	// Overlay explicitly-set CLI flags.
	if cmd.Flags().Changed("host") {
		cfg.Host = config.Hostname(flagHost)
	}
	if cmd.Flags().Changed("endpoint") {
		cfg.Endpoint = flagEndpoint
	}
	if cmd.Flags().Changed("method") {
		cfg.Method = flagMethod
	}
	if cmd.Flags().Changed("rate") {
		cfg.Rate = config.Rate(flagRate)
	}
	if cmd.Flags().Changed("concurrency") {
		cfg.Concurrency = config.Concurrency(flagConcurrency)
	}
	if cmd.Flags().Changed("reuse-connections") {
		cfg.ReuseConnections = flagReuseConnections
	}

	// Duration flags need parsing.
	if cmd.Flags().Changed("duration") {
		d, err := time.ParseDuration(flagDuration)
		if err != nil {
			return cfg, fmt.Errorf("invalid duration %q: %w", flagDuration, err)
		}
		cfg.Duration = config.HumanDuration{Duration: d}
	}
	if cmd.Flags().Changed("timeout") {
		d, err := time.ParseDuration(flagTimeout)
		if err != nil {
			return cfg, fmt.Errorf("invalid timeout %q: %w", flagTimeout, err)
		}
		cfg.Timeout = config.HumanDuration{Duration: d}
	}
	if cmd.Flags().Changed("warmup") {
		d, err := time.ParseDuration(flagWarmup)
		if err != nil {
			return cfg, fmt.Errorf("invalid warmup %q: %w", flagWarmup, err)
		}
		cfg.Warmup = config.HumanDuration{Duration: d}
	}

	// Parse headers.
	if cmd.Flags().Changed("header") {
		if cfg.Headers == nil {
			cfg.Headers = make(map[string]string)
		}
		for _, h := range flagHeaders {
			parts := strings.SplitN(h, ":", 2)
			if len(parts) != 2 {
				return cfg, fmt.Errorf("invalid header format %q (expected Key: Value)", h)
			}
			cfg.Headers[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}

	// If no config file was loaded, validate now.
	if flagConfigFile == "" {
		if err := cfg.Validate(); err != nil {
			return cfg, err
		}
	}

	return cfg, nil
}

// runProgressTicker prints live progress to stderr every second.
func runProgressTicker(ctx context.Context, e *engine.Engine, startTime time.Time, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			snap := e.CurrentSnapshot(startTime)
			fmt.Fprintf(os.Stderr, "\relapsed=%s requests=%d rps=%.1f errors=%d p99=%s",
				snap.Duration.Duration.Round(time.Second),
				snap.TotalRequests,
				snap.ActualRPS,
				snap.TotalErrors,
				formatLatencyForProgress(snap.Latency.P99),
			)
		}
	}
}

// formatLatencyForProgress converts microseconds to a short display string.
func formatLatencyForProgress(us int64) string {
	if us < 1000 {
		return fmt.Sprintf("%dμs", us)
	}
	return fmt.Sprintf("%.1fms", float64(us)/1000.0)
}

// writeJSONOutput marshals and writes a snapshot to the writer.
func writeJSONOutput(w *os.File, snap metrics.Snapshot) error {
	b, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal JSON: %w", err)
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}
