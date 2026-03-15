package main

import (
	"github.com/spf13/cobra"

	"github.com/hegner123/stressor/internal/engine"
)

// Global flags.
var (
	flagJSON    bool
	flagVerbose bool
)

var rootCmd = &cobra.Command{
	Use:   "stressor",
	Short: "CMS load testing tool",
	Long:  "Stressor is a dual-mode load testing tool for CMS APIs. Run tests from the CLI or deploy as an HTTP server in remote data centers.",
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&flagJSON, "json", false, "output results as JSON")
	rootCmd.PersistentFlags().BoolVar(&flagVerbose, "verbose", false, "enable verbose request logging")

	// Propagate build version to the engine for User-Agent header.
	cobra.OnInitialize(func() {
		if version != "" {
			engine.Version = version
		}
	})
}

// Execute runs the root command.
func Execute() error {
	return rootCmd.Execute()
}
