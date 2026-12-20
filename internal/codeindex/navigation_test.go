package codeindex

import (
	"context"
	"testing"
)

// fakeNavigator records the request it received and returns a fixed result.
type fakeNavigator struct {
	received NavigateRequest
	result   NavigateResult
}

func (f *fakeNavigator) Navigate(_ context.Context, req NavigateRequest) NavigateResult {
	f.received = req
	return f.result
}

func TestServiceNavigateValidation(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name    string
		req     NavigateRequest
		want    NavigateStatus
		wantErr bool
	}{
		{
			name:    "empty file_path returns unsupported",
			req:     NavigateRequest{FilePath: "", Line: 1, Column: 1, Operation: "definition"},
			want:    NavigateUnsupported,
			wantErr: true,
		},
		{
			name:    "whitespace file_path returns unsupported",
			req:     NavigateRequest{FilePath: "  ", Line: 1, Column: 1, Operation: "definition"},
			want:    NavigateUnsupported,
			wantErr: true,
		},
		{
			name:    "line < 1 returns unsupported",
			req:     NavigateRequest{FilePath: "main.go", Line: 0, Column: 1, Operation: "definition"},
			want:    NavigateUnsupported,
			wantErr: true,
		},
		{
			name:    "negative line returns unsupported",
			req:     NavigateRequest{FilePath: "main.go", Line: -1, Column: 1, Operation: "definition"},
			want:    NavigateUnsupported,
			wantErr: true,
		},
		{
			name:    "column < 1 returns unsupported",
			req:     NavigateRequest{FilePath: "main.go", Line: 1, Column: 0, Operation: "definition"},
			want:    NavigateUnsupported,
			wantErr: true,
		},
		{
			name:    "negative column returns unsupported",
			req:     NavigateRequest{FilePath: "main.go", Line: 1, Column: -5, Operation: "definition"},
			want:    NavigateUnsupported,
			wantErr: true,
		},
		{
			name:    "invalid operation returns unsupported",
			req:     NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "hover"},
			want:    NavigateUnsupported,
			wantErr: true,
		},
		{
			name:    "empty operation returns unsupported",
			req:     NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: ""},
			want:    NavigateUnsupported,
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeNavigator{result: NavigateResult{Status: NavigateOK}}
			svc := NewNavigationService(fake)
			got := svc.Navigate(ctx, tc.req)
			if got.Status != tc.want {
				t.Errorf("status = %q, want %q", got.Status, tc.want)
			}
			if tc.wantErr && got.Error == "" {
				t.Error("expected an error message, got empty")
			}
		})
	}
}

func TestServiceNavigateDefaults(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name         string
		req          NavigateRequest
		wantMaxRes   int
		wantMaxBytes int
	}{
		{
			name:         "zero MaxResults defaults to 20",
			req:          NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "definition", MaxResults: 0},
			wantMaxRes:   20,
			wantMaxBytes: 8192,
		},
		{
			name:         "zero MaxBytes defaults to 8192",
			req:          NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "definition", MaxBytes: 0},
			wantMaxRes:   20,
			wantMaxBytes: 8192,
		},
		{
			name:         "both zero defaults to 20 and 8192",
			req:          NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "definition"},
			wantMaxRes:   20,
			wantMaxBytes: 8192,
		},
		{
			name:         "MaxResults capped at 100",
			req:          NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "definition", MaxResults: 500},
			wantMaxRes:   100,
			wantMaxBytes: 8192,
		},
		{
			name:         "MaxBytes capped at 32768",
			req:          NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "definition", MaxBytes: 100000},
			wantMaxRes:   20,
			wantMaxBytes: 32768,
		},
		{
			name:         "valid MaxResults preserved",
			req:          NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "definition", MaxResults: 50},
			wantMaxRes:   50,
			wantMaxBytes: 8192,
		},
		{
			name:         "valid MaxBytes preserved",
			req:          NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "definition", MaxBytes: 4096},
			wantMaxRes:   20,
			wantMaxBytes: 4096,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeNavigator{result: NavigateResult{Status: NavigateOK}}
			svc := NewNavigationService(fake)
			svc.Navigate(ctx, tc.req)
			if fake.received.MaxResults != tc.wantMaxRes {
				t.Errorf("MaxResults = %d, want %d", fake.received.MaxResults, tc.wantMaxRes)
			}
			if fake.received.MaxBytes != tc.wantMaxBytes {
				t.Errorf("MaxBytes = %d, want %d", fake.received.MaxBytes, tc.wantMaxBytes)
			}
		})
	}
}

func TestServiceNavigateOperationNormalization(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name string
		op   string
		want string
	}{
		{"lowercase definition", "definition", "definition"},
		{"uppercase DEFINITION", "DEFINITION", "definition"},
		{"mixed case References", "References", "references"},
		{"whitespace padded", "  implementation  ", "implementation"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeNavigator{result: NavigateResult{Status: NavigateOK}}
			svc := NewNavigationService(fake)
			req := NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: tc.op}
			svc.Navigate(ctx, req)
			if fake.received.Operation != tc.want {
				t.Errorf("Operation = %q, want %q", fake.received.Operation, tc.want)
			}
		})
	}
}

func TestServiceNavigateDelegates(t *testing.T) {
	ctx := context.Background()
	expected := NavigateResult{
		Status:    NavigateOK,
		Locations: []NavigateLocation{{FilePath: "main.go", StartLine: 1, EndLine: 1}},
	}
	fake := &fakeNavigator{result: expected}
	svc := NewNavigationService(fake)
	req := NavigateRequest{FilePath: "main.go", Line: 1, Column: 1, Operation: "definition"}
	got := svc.Navigate(ctx, req)
	if got.Status != expected.Status {
		t.Errorf("status = %q, want %q", got.Status, expected.Status)
	}
	if len(got.Locations) != len(expected.Locations) {
		t.Errorf("locations count = %d, want %d", len(got.Locations), len(expected.Locations))
	}
}
