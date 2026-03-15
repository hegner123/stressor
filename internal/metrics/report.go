package metrics

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// FormatHumanReport produces the human-readable stress test report.
func FormatHumanReport(snap Snapshot) string {
	var b strings.Builder

	warmupNote := ""
	if snap.WarmupDuration.Duration > 0 {
		warmupNote = fmt.Sprintf(" (warmup: %s excluded)", snap.WarmupDuration)
	}

	fmt.Fprintf(&b, "=== Stress Test Results ===\n")
	fmt.Fprintf(&b, "Duration:    %s%s\n", snap.Duration, warmupNote)
	fmt.Fprintf(&b, "Requests:    %d total | %d errors (%.2f%%)\n",
		snap.TotalRequests, snap.TotalErrors, snap.ErrorRate*100)
	fmt.Fprintf(&b, "Throughput:  %.1f req/s (target: %.0f)\n",
		snap.ActualRPS, snap.TargetRPS)

	fmt.Fprintf(&b, "\nLatency:\n")
	fmt.Fprintf(&b, "  p50    %s\n", formatLatencyUs(snap.Latency.P50))
	fmt.Fprintf(&b, "  p95   %s\n", formatLatencyUs(snap.Latency.P95))
	fmt.Fprintf(&b, "  p99   %s\n", formatLatencyUs(snap.Latency.P99))
	fmt.Fprintf(&b, "  p99.9 %s\n", formatLatencyUs(snap.Latency.P999))
	fmt.Fprintf(&b, "  max   %s\n", formatLatencyUs(snap.Latency.Max))

	if len(snap.StatusCodes) > 0 {
		fmt.Fprintf(&b, "\nStatus Codes:\n")
		codes := sortedIntKeys(snap.StatusCodes)
		for _, code := range codes {
			count := snap.StatusCodes[code]
			pct := 0.0
			if snap.TotalRequests > 0 {
				pct = float64(count) / float64(snap.TotalRequests) * 100
			}
			fmt.Fprintf(&b, "  %d  %d (%.1f%%)\n", code, count, pct)
		}
	}

	if len(snap.Errors) > 0 {
		fmt.Fprintf(&b, "\nErrors:\n")
		cats := sortedStringKeys(snap.Errors)
		for _, cat := range cats {
			fmt.Fprintf(&b, "  %-20s %d\n", cat, snap.Errors[cat])
		}
	}

	return b.String()
}

// FormatJSON marshals the snapshot to indented JSON.
func FormatJSON(snap Snapshot) ([]byte, error) {
	return json.MarshalIndent(snap, "", "  ")
}

// formatLatencyUs converts microseconds to a human-readable string.
func formatLatencyUs(us int64) string {
	if us < 1000 {
		return fmt.Sprintf("%dμs", us)
	}
	ms := float64(us) / 1000.0
	if ms < 1000 {
		return fmt.Sprintf("%.1fms", ms)
	}
	s := ms / 1000.0
	return fmt.Sprintf("%.2fs", s)
}

func sortedIntKeys(m map[int]int64) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

func sortedStringKeys(m map[string]int64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
