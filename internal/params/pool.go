package params

import (
	"fmt"
	"strconv"

	"github.com/hegner123/stressor/internal/config"
)

// ResolvePool expands a ParamPool into a concrete string slice.
// Range values are converted to strings.
func ResolvePool(p config.ParamPool) ([]string, error) {
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("resolve pool: %w", err)
	}

	if len(p.Values) > 0 {
		return p.Values, nil
	}

	// Range mode.
	size := p.RangeMax - p.RangeMin + 1
	values := make([]string, 0, size)
	for i := p.RangeMin; i <= p.RangeMax; i++ {
		values = append(values, strconv.Itoa(i))
	}
	return values, nil
}
