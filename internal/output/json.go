package output

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/hegner123/stressor/internal/metrics"
)

// WriteJSON marshals the snapshot as indented JSON to the writer.
func WriteJSON(w io.Writer, snap metrics.Snapshot) error {
	b, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("output.WriteJSON: %w", err)
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}
