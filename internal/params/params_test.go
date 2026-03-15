package params

import (
	"strings"
	"testing"

	"github.com/hegner123/stressor/internal/config"
)

// TestResolvePool verifies range-to-string expansion and value passthrough.
func TestResolvePool(t *testing.T) {
	t.Run("range expansion", func(t *testing.T) {
		p := config.ParamPool{RangeMin: 1, RangeMax: 5}
		got, err := ResolvePool(p)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"1", "2", "3", "4", "5"}
		if len(got) != len(want) {
			t.Fatalf("len = %d, want %d", len(got), len(want))
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("got[%d] = %q, want %q", i, got[i], want[i])
			}
		}
	})

	t.Run("values passthrough", func(t *testing.T) {
		p := config.ParamPool{Values: []string{"a", "b"}}
		got, err := ResolvePool(p)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 2 || got[0] != "a" || got[1] != "b" {
			t.Errorf("got %v, want [a b]", got)
		}
	})

	t.Run("invalid pool returns error", func(t *testing.T) {
		p := config.ParamPool{}
		_, err := ResolvePool(p)
		if err == nil {
			t.Fatal("expected error for empty pool")
		}
	})
}

// TestSequentialSelector verifies cursor wrapping behavior.
func TestSequentialSelector(t *testing.T) {
	s := NewSequentialSelector([]string{"a", "b", "c"})
	want := []string{"a", "b", "c", "a", "b"}
	for i, w := range want {
		got := s.Next()
		if got != w {
			t.Errorf("call %d: got %q, want %q", i, got, w)
		}
	}
}

// TestRandomSelector verifies that all values appear in 100 draws.
func TestRandomSelector(t *testing.T) {
	s := NewRandomSelector([]string{"a", "b", "c"})
	seen := map[string]bool{}
	for range 100 {
		seen[s.Next()] = true
	}
	for _, v := range []string{"a", "b", "c"} {
		if !seen[v] {
			t.Errorf("value %q never appeared in 100 draws", v)
		}
	}
}

// TestNewSelector_Factory verifies the factory returns correct types
// and errors on unknown strategies.
func TestNewSelector_Factory(t *testing.T) {
	t.Run("sequential", func(t *testing.T) {
		sel, err := NewSelector([]string{"x"}, "sequential")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := sel.(*SequentialSelector); !ok {
			t.Errorf("expected *SequentialSelector, got %T", sel)
		}
	})

	t.Run("random", func(t *testing.T) {
		sel, err := NewSelector([]string{"x"}, "random")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := sel.(*RandomSelector); !ok {
			t.Errorf("expected *RandomSelector, got %T", sel)
		}
	})

	t.Run("empty defaults to sequential", func(t *testing.T) {
		sel, err := NewSelector([]string{"x"}, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := sel.(*SequentialSelector); !ok {
			t.Errorf("expected *SequentialSelector for empty strategy, got %T", sel)
		}
	})

	t.Run("unknown strategy", func(t *testing.T) {
		_, err := NewSelector([]string{"x"}, "weighted")
		if err == nil || !strings.Contains(err.Error(), "unknown strategy") {
			t.Fatalf("expected unknown strategy error, got: %v", err)
		}
	})
}
