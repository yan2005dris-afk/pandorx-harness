package navigation

import (
	"context"
	"strings"
)

// Service wraps a Navigator and applies defaults and validation.
type Service struct {
	navigator Navigator
}

// NewService constructs a navigation Service backed by navigator.
func NewService(navigator Navigator) *Service {
	return &Service{navigator: navigator}
}

// Navigate validates the request and delegates to the navigator.
func (s *Service) Navigate(ctx context.Context, req NavigateRequest) NavigateResult {
	if strings.TrimSpace(req.FilePath) == "" {
		return NavigateResult{Status: NavigateUnsupported, Error: "file_path is required"}
	}
	if req.Line < 1 {
		return NavigateResult{Status: NavigateUnsupported, Error: "line must be >= 1"}
	}
	if req.Column < 1 {
		return NavigateResult{Status: NavigateUnsupported, Error: "column must be >= 1"}
	}
	op := strings.ToLower(strings.TrimSpace(req.Operation))
	if op != "definition" && op != "references" && op != "implementation" {
		return NavigateResult{Status: NavigateUnsupported, Error: "operation must be definition, references or implementation"}
	}
	req.Operation = op
	if req.MaxResults <= 0 {
		req.MaxResults = 20
	}
	if req.MaxResults > 100 {
		req.MaxResults = 100
	}
	if req.MaxBytes <= 0 {
		req.MaxBytes = 8192
	}
	if req.MaxBytes > 32768 {
		req.MaxBytes = 32768
	}
	return s.navigator.Navigate(ctx, req)
}
