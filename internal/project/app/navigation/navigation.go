// Package navigation provides types and a service for code navigation queries
// resolved via an LSP server (definition, references, implementations).
package navigation

import "context"

// NavigateRequest describes a code navigation query.
type NavigateRequest struct {
	// FilePath is the relative path to the source file within the workspace.
	FilePath string `json:"file_path"`
	// Line is the 1-based line number.
	Line int `json:"line"`
	// Column is the 1-based column (Unicode code point offset).
	Column int `json:"column"`
	// Operation is one of: "definition", "references", "implementation".
	Operation string `json:"operation"`
	// MaxResults caps the number of locations returned. Default 20, max 100.
	MaxResults int `json:"max_results,omitempty"`
	// MaxBytes caps the serialized response size. Default 8192 (8 KiB), max 32768 (32 KiB).
	MaxBytes int `json:"max_bytes,omitempty"`
}

// NavigateLocation describes one result location.
type NavigateLocation struct {
	// FilePath is the relative path within the workspace.
	FilePath string `json:"file_path"`
	// StartLine is the 1-based start line.
	StartLine int `json:"start_line"`
	// EndLine is the 1-based end line.
	EndLine int `json:"end_line"`
	// StartColumn is the 1-based start column.
	StartColumn int `json:"start_column"`
	// EndColumn is the 1-based end column.
	EndColumn int `json:"end_column"`
	// Snippet is an optional preview of the source line(s). May be empty.
	Snippet string `json:"snippet,omitempty"`
}

// NavigateStatus distinguishes outcome categories.
type NavigateStatus string

const (
	NavigateOK            NavigateStatus = "ok"
	NavigateDisabled      NavigateStatus = "disabled"
	NavigateServerMissing NavigateStatus = "server_missing"
	NavigateUnsupported   NavigateStatus = "unsupported"
	NavigateIncomplete    NavigateStatus = "incomplete"
)

// NavigateResult is the structured response.
type NavigateResult struct {
	// Status is the outcome category.
	Status NavigateStatus `json:"status"`
	// Locations are the matched positions, deduplicated and sorted.
	Locations []NavigateLocation `json:"locations"`
	// Truncated is true when results were cut by MaxResults or MaxBytes.
	Truncated bool `json:"truncated,omitempty"`
	// ResultBytes is the serialized byte size of the Locations array.
	ResultBytes int `json:"result_bytes,omitempty"`
	// Error is set when status is not "ok".
	Error string `json:"error,omitempty"`
}

// Navigator resolves code navigation queries via an LSP server.
type Navigator interface {
	// Navigate resolves definition, references or implementations at a position.
	Navigate(ctx context.Context, req NavigateRequest) NavigateResult
}
