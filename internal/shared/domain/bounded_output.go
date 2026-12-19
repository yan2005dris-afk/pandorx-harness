package domain

import (
	"fmt"
	"unicode/utf8"
)

// DefaultPreviewBytes is the bound of an inline output preview: enough to
// read a verdict or the head of a plan, never the whole large artifact.
const DefaultPreviewBytes = 4096

// OutputSummary declares that an inline payload field keeps only a bounded
// preview of a larger source (ADR 0047 D5). A bounded artifact is never a
// silent truncation: the summary says how many bytes were kept, how many the
// source had and the identity of the whole source, while the reference stored
// beside it resolves the rest.
type OutputSummary struct {
	Truncated   bool   `json:"truncated"`
	StoredBytes int    `json:"stored_bytes"`
	SourceBytes int    `json:"source_bytes"`
	SourceHash  string `json:"source_hash"`
}

// BoundOutput returns the preview of content to keep inline and the summary
// that declares the cut. Content at or below limit is returned whole with a
// zero summary. The preview never splits a UTF-8 rune, so it stays readable.
func BoundOutput(content string, limit int) (string, OutputSummary) {
	full := []byte(content)
	if limit <= 0 || len(full) <= limit {
		return content, OutputSummary{}
	}
	end := limit
	for end > 0 && !utf8.RuneStart(full[end]) {
		end--
	}
	return string(full[:end]), OutputSummary{
		Truncated:   true,
		StoredBytes: end,
		SourceBytes: len(full),
		SourceHash:  ArtifactHash(full),
	}
}

// Marker renders the declared cut as one line a reader cannot miss.
// direction, when known, says where the full content can be read.
func (s OutputSummary) Marker(direction string) string {
	if !s.Truncated {
		return ""
	}
	marker := fmt.Sprintf("[pandorx: output truncated: stored %d of %d bytes; full source %s",
		s.StoredBytes, s.SourceBytes, s.SourceHash)
	if direction != "" {
		marker += "; read it with: " + direction
	}
	return marker + "]"
}
