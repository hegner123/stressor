package metrics

import (
	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"
)

const (
	// Histogram range: 1 microsecond to 60 seconds.
	histogramMinUs = 1
	histogramMaxUs = 60_000_000
	// 3 significant figures gives sub-microsecond precision at the tail.
	histogramSigFigs = 3
)

// NewHistogram creates an HDR histogram configured for latency measurement.
// Records values in microseconds. Range: 1μs to 60s.
func NewHistogram() *hdrhistogram.Histogram {
	return hdrhistogram.New(histogramMinUs, histogramMaxUs, histogramSigFigs)
}
