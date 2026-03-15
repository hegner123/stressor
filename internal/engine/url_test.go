package engine

import (
	"strings"
	"testing"
)

// TestParseTemplate verifies placeholder extraction from URL templates.
func TestParseTemplate(t *testing.T) {
	t.Run("two placeholders", func(t *testing.T) {
		pt, err := ParseTemplate("/api/{datatype}?limit={limit}")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(pt.Placeholders) != 2 {
			t.Fatalf("len(Placeholders) = %d, want 2", len(pt.Placeholders))
		}
		if pt.Placeholders[0].Name != "datatype" {
			t.Errorf("placeholder[0].Name = %q, want %q", pt.Placeholders[0].Name, "datatype")
		}
		if pt.Placeholders[1].Name != "limit" {
			t.Errorf("placeholder[1].Name = %q, want %q", pt.Placeholders[1].Name, "limit")
		}
	})

	t.Run("no placeholders", func(t *testing.T) {
		pt, err := ParseTemplate("/no/placeholders")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(pt.Placeholders) != 0 {
			t.Errorf("len(Placeholders) = %d, want 0", len(pt.Placeholders))
		}
	})

	t.Run("unclosed brace", func(t *testing.T) {
		_, err := ParseTemplate("/api/{unclosed")
		if err == nil || !strings.Contains(err.Error(), "unclosed") {
			t.Fatalf("expected unclosed error, got: %v", err)
		}
	})

	t.Run("empty placeholder", func(t *testing.T) {
		_, err := ParseTemplate("/api/{}")
		if err == nil || !strings.Contains(err.Error(), "empty placeholder") {
			t.Fatalf("expected empty placeholder error, got: %v", err)
		}
	})
}

// TestParsedTemplate_Expand verifies value substitution by index.
func TestParsedTemplate_Expand(t *testing.T) {
	pt, err := ParseTemplate("/api/{datatype}?limit={limit}")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	got := pt.Expand(map[string]string{"datatype": "posts", "limit": "10"})
	want := "/api/posts?limit=10"
	if got != want {
		t.Errorf("Expand = %q, want %q", got, want)
	}
}

// TestParsedTemplate_Expand_NoPlaceholders verifies passthrough when no
// placeholders exist.
func TestParsedTemplate_Expand_NoPlaceholders(t *testing.T) {
	pt, err := ParseTemplate("/health")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := pt.Expand(nil)
	if got != "/health" {
		t.Errorf("Expand = %q, want %q", got, "/health")
	}
}

// TestParsedTemplate_Expand_MissingParam verifies that missing params
// trigger a panic (trusted caller precondition).
func TestParsedTemplate_Expand_MissingParam(t *testing.T) {
	pt, err := ParseTemplate("/api/{id}")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic for missing param, got none")
		}
	}()

	pt.Expand(map[string]string{}) // should panic
}
