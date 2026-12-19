package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBoundOutputKeepsShortContentWhole(t *testing.T) {
	content := "a short verdict"
	preview, summary := BoundOutput(content, DefaultPreviewBytes)
	if preview != content {
		t.Fatalf("preview = %q, want the whole content", preview)
	}
	if summary.Truncated || summary.Marker("") != "" {
		t.Fatalf("short content was declared truncated: %+v", summary)
	}
}

func TestBoundOutputDeclaresTheCut(t *testing.T) {
	content := strings.Repeat("the plan line\n", 2000)
	preview, summary := BoundOutput(content, DefaultPreviewBytes)
	if !summary.Truncated {
		t.Fatal("a large output must be declared truncated")
	}
	if len(preview) > DefaultPreviewBytes || len(preview) >= len(content) {
		t.Fatalf("preview has %d bytes, want at most %d and fewer than the source", len(preview), DefaultPreviewBytes)
	}
	if summary.StoredBytes != len(preview) {
		t.Errorf("stored_bytes = %d, want %d", summary.StoredBytes, len(preview))
	}
	if summary.SourceBytes != len(content) {
		t.Errorf("source_bytes = %d, want %d", summary.SourceBytes, len(content))
	}
	if summary.SourceHash != ArtifactHash([]byte(content)) {
		t.Errorf("source_hash = %q, want the identity of the whole source", summary.SourceHash)
	}
	if !strings.HasPrefix(content, preview) {
		t.Error("the preview must be a prefix of the source")
	}
	marker := summary.Marker("pandorx lineage show lin --output st")
	for _, want := range []string{"truncated", summary.SourceHash, "pandorx lineage show lin --output st"} {
		if !strings.Contains(marker, want) {
			t.Errorf("marker %q does not declare %q", marker, want)
		}
	}
}

func TestBoundOutputNeverSplitsARune(t *testing.T) {
	content := strings.Repeat("é", 10) // two bytes per rune
	preview, summary := BoundOutput(content, 5)
	if !summary.Truncated {
		t.Fatal("expected a declared cut")
	}
	if !utf8.ValidString(preview) {
		t.Fatalf("preview %q split a rune", preview)
	}
	if len(preview) > 5 {
		t.Fatalf("preview has %d bytes, want at most 5", len(preview))
	}
}
