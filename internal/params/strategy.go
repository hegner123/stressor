package params

import (
	"fmt"
	"math/rand"
)

// Selector picks the next value from a pool.
type Selector interface {
	Next() string
}

// SequentialSelector walks through values in order, wrapping at the end.
type SequentialSelector struct {
	values []string
	cursor int
}

// NewSequentialSelector creates a sequential selector with a per-instance cursor.
func NewSequentialSelector(values []string) *SequentialSelector {
	return &SequentialSelector{values: values}
}

// Next returns the next value in sequence, wrapping at the end.
func (s *SequentialSelector) Next() string {
	v := s.values[s.cursor]
	s.cursor = (s.cursor + 1) % len(s.values)
	return v
}

// RandomSelector picks uniformly random values from the pool.
type RandomSelector struct {
	values []string
}

// NewRandomSelector creates a random selector.
func NewRandomSelector(values []string) *RandomSelector {
	return &RandomSelector{values: values}
}

// Next returns a uniformly random value from the pool.
func (r *RandomSelector) Next() string {
	return r.values[rand.Intn(len(r.values))]
}

// NewSelector creates a Selector based on the strategy name.
func NewSelector(values []string, strategy string) (Selector, error) {
	if strategy == "" {
		strategy = "sequential"
	}

	switch strategy {
	case "sequential":
		return NewSequentialSelector(values), nil
	case "random":
		return NewRandomSelector(values), nil
	default:
		return nil, fmt.Errorf("unknown strategy %q", strategy)
	}
}
