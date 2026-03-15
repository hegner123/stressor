package engine

import (
	"fmt"
	"strings"
)

// Placeholder represents a {name} token found in a URL template.
type Placeholder struct {
	Start int    // byte offset of '{'
	End   int    // byte offset after '}'
	Name  string // parameter name without braces
}

// ParsedTemplate is a pre-parsed URL template with extracted placeholder positions.
type ParsedTemplate struct {
	Raw          string
	Placeholders []Placeholder
}

// ParseTemplate scans a template string for {name} placeholders.
// No regex — scans for '{' and '}' delimiters.
func ParseTemplate(template string) (ParsedTemplate, error) {
	var placeholders []Placeholder
	i := 0

	for i < len(template) {
		open := strings.IndexByte(template[i:], '{')
		if open < 0 {
			break
		}
		open += i // absolute position

		close := strings.IndexByte(template[open:], '}')
		if close < 0 {
			return ParsedTemplate{}, fmt.Errorf("unclosed '{' at position %d in %q", open, template)
		}
		close += open // absolute position

		name := template[open+1 : close]
		if name == "" {
			return ParsedTemplate{}, fmt.Errorf("empty placeholder at position %d in %q", open, template)
		}

		placeholders = append(placeholders, Placeholder{
			Start: open,
			End:   close + 1,
			Name:  name,
		})

		i = close + 1
	}

	return ParsedTemplate{Raw: template, Placeholders: placeholders}, nil
}

// Expand substitutes placeholder values by index into the template.
// Panics if a required param key is missing (trusted caller — precondition).
func (pt ParsedTemplate) Expand(params map[string]string) string {
	if len(pt.Placeholders) == 0 {
		return pt.Raw
	}

	var b strings.Builder
	b.Grow(len(pt.Raw))

	prev := 0
	for _, p := range pt.Placeholders {
		b.WriteString(pt.Raw[prev:p.Start])
		val, ok := params[p.Name]
		if !ok {
			panic(fmt.Sprintf("Expand: missing param %q", p.Name))
		}
		b.WriteString(val)
		prev = p.End
	}
	b.WriteString(pt.Raw[prev:])

	return b.String()
}
