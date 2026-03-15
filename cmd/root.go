package main

import (
	"github.com/spf13/cobra"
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
}

// Execute runs the root command.
func Execute() error {
	return rootCmd.Execute()
}
