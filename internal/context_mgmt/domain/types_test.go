package domain

import (
	"testing"
)

// --- ContextWindow tests ---

func TestContextWindowValidate(t *testing.T) {
	tests := []struct {
		name    string
		window  *ContextWindow
		wantErr string
	}{
		{
			name: "valid window",
			window: &ContextWindow{
				MaxTokens:     128000,
				CurrentTokens: 50000,
				Threshold:     0.75,
			},
			wantErr: "",
		},
		{
			name:    "nil window",
			window:  nil,
			wantErr: "context_mgmt: ContextWindow is nil",
		},
		{
			name: "zero MaxTokens",
			window: &ContextWindow{
				MaxTokens:     0,
				CurrentTokens: 0,
				Threshold:     0.75,
			},
			wantErr: "context_mgmt: ContextWindow.MaxTokens must be > 0, got 0",
		},
		{
			name: "negative MaxTokens",
			window: &ContextWindow{
				MaxTokens:     -100,
				CurrentTokens: 0,
				Threshold:     0.75,
			},
			wantErr: "context_mgmt: ContextWindow.MaxTokens must be > 0, got -100",
		},
		{
			name: "negative CurrentTokens",
			window: &ContextWindow{
				MaxTokens:     128000,
				CurrentTokens: -1,
				Threshold:     0.75,
			},
			wantErr: "context_mgmt: ContextWindow.CurrentTokens must be >= 0, got -1",
		},
		{
			name: "threshold too low",
			window: &ContextWindow{
				MaxTokens:     128000,
				CurrentTokens: 0,
				Threshold:     -0.1,
			},
			wantErr: "context_mgmt: ContextWindow.Threshold must be in [0,1], got -0.100000",
		},
		{
			name: "threshold too high",
			window: &ContextWindow{
				MaxTokens:     128000,
				CurrentTokens: 0,
				Threshold:     1.5,
			},
			wantErr: "context_mgmt: ContextWindow.Threshold must be in [0,1], got 1.500000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.window.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("ContextWindow.Validate() unexpected error: %v", err)
				}
			} else {
				if err == nil {
					t.Errorf("ContextWindow.Validate() expected error containing %q, got nil", tt.wantErr)
				} else if err.Error() != tt.wantErr {
					t.Errorf("ContextWindow.Validate() error = %q, want %q", err.Error(), tt.wantErr)
				}
			}
		})
	}
}

func TestContextWindowThresholdTokens(t *testing.T) {
	tests := []struct {
		name          string
		window        ContextWindow
		wantThreshold int
	}{
		{
			name: "75 percent threshold",
			window: ContextWindow{
				MaxTokens: 1000,
				Threshold: 0.75,
			},
			wantThreshold: 750,
		},
		{
			name: "70 percent threshold",
			window: ContextWindow{
				MaxTokens: 128000,
				Threshold: 0.70,
			},
			wantThreshold: 89600,
		},
		{
			name: "zero threshold defaults to 70 percent",
			window: ContextWindow{
				MaxTokens: 1000,
				Threshold: 0,
			},
			wantThreshold: 700,
		},
		{
			name: "invalid threshold defaults to 70 percent",
			window: ContextWindow{
				MaxTokens: 1000,
				Threshold: 2.0,
			},
			wantThreshold: 700,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.window.ThresholdTokens()
			if got != tt.wantThreshold {
				t.Errorf("ThresholdTokens() = %d, want %d", got, tt.wantThreshold)
			}
		})
	}
}

func TestContextWindowIsCompactionNeeded(t *testing.T) {
	tests := []struct {
		name   string
		window ContextWindow
		want   bool
	}{
		{
			name: "below threshold",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 500,
				Threshold:     0.75,
			},
			want: false,
		},
		{
			name: "at threshold",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 750,
				Threshold:     0.75,
			},
			want: true,
		},
		{
			name: "above threshold",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 900,
				Threshold:     0.75,
			},
			want: true,
		},
		{
			name: "at max tokens",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 1000,
				Threshold:     0.75,
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.window.IsCompactionNeeded()
			if got != tt.want {
				t.Errorf("IsCompactionNeeded() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestContextWindowRemainingTokens(t *testing.T) {
	tests := []struct {
		name   string
		window ContextWindow
		want   int
	}{
		{
			name: "normal remaining",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 300,
			},
			want: 700,
		},
		{
			name: "zero remaining",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 1000,
			},
			want: 0,
		},
		{
			name: "over max clamps to zero",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 1500,
			},
			want: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.window.RemainingTokens()
			if got != tt.want {
				t.Errorf("RemainingTokens() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestContextWindowUtilization(t *testing.T) {
	tests := []struct {
		name   string
		window ContextWindow
		want   float64
	}{
		{
			name: "half utilized",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 500,
			},
			want: 0.5,
		},
		{
			name: "zero utilization",
			window: ContextWindow{
				MaxTokens:     1000,
				CurrentTokens: 0,
			},
			want: 0.0,
		},
		{
			name: "zero max tokens",
			window: ContextWindow{
				MaxTokens:     0,
				CurrentTokens: 500,
			},
			want: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.window.Utilization()
			if got != tt.want {
				t.Errorf("Utilization() = %f, want %f", got, tt.want)
			}
		})
	}
}

// --- Budget tests ---

func TestBudgetValidate(t *testing.T) {
	tests := []struct {
		name    string
		budget  *Budget
		wantErr string
	}{
		{
			name: "valid budget",
			budget: &Budget{
				AllocatedTokens: 10000,
				UsedTokens:      3000,
				ReserveTokens:   500,
			},
			wantErr: "",
		},
		{
			name:    "nil budget",
			budget:  nil,
			wantErr: "context_mgmt: Budget is nil",
		},
		{
			name: "negative allocated",
			budget: &Budget{
				AllocatedTokens: -100,
			},
			wantErr: "context_mgmt: Budget.AllocatedTokens must be >= 0, got -100",
		},
		{
			name: "negative used",
			budget: &Budget{
				AllocatedTokens: 1000,
				UsedTokens:      -1,
			},
			wantErr: "context_mgmt: Budget.UsedTokens must be >= 0, got -1",
		},
		{
			name: "negative reserve",
			budget: &Budget{
				AllocatedTokens: 1000,
				ReserveTokens:   -1,
			},
			wantErr: "context_mgmt: Budget.ReserveTokens must be >= 0, got -1",
		},
		{
			name: "used exceeds allocated",
			budget: &Budget{
				AllocatedTokens: 100,
				UsedTokens:      200,
			},
			wantErr: "context_mgmt: Budget.UsedTokens (200) exceeds AllocatedTokens (100)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.budget.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("Budget.Validate() unexpected error: %v", err)
				}
			} else {
				if err == nil {
					t.Errorf("Budget.Validate() expected error containing %q, got nil", tt.wantErr)
				} else if err.Error() != tt.wantErr {
					t.Errorf("Budget.Validate() error = %q, want %q", err.Error(), tt.wantErr)
				}
			}
		})
	}
}

func TestBudgetAvailableTokens(t *testing.T) {
	tests := []struct {
		name   string
		budget Budget
		want   int
	}{
		{
			name: "normal available",
			budget: Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
				ReserveTokens:   100,
			},
			want: 700,
		},
		{
			name: "zero available",
			budget: Budget{
				AllocatedTokens: 1000,
				UsedTokens:      900,
				ReserveTokens:   100,
			},
			want: 0,
		},
		{
			name: "negative clamps to zero",
			budget: Budget{
				AllocatedTokens: 100,
				UsedTokens:      80,
				ReserveTokens:   50,
			},
			want: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.budget.AvailableTokens()
			if got != tt.want {
				t.Errorf("AvailableTokens() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestBudgetIsExhausted(t *testing.T) {
	tests := []struct {
		name   string
		budget Budget
		want   bool
	}{
		{
			name: "not exhausted",
			budget: Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
				ReserveTokens:   100,
			},
			want: false,
		},
		{
			name: "exhausted",
			budget: Budget{
				AllocatedTokens: 1000,
				UsedTokens:      900,
				ReserveTokens:   100,
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.budget.IsExhausted()
			if got != tt.want {
				t.Errorf("IsExhausted() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBudgetCanAllocate(t *testing.T) {
	tests := []struct {
		name      string
		budget    Budget
		requested int
		want      bool
	}{
		{
			name: "can allocate",
			budget: Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
				ReserveTokens:   100,
			},
			requested: 500,
			want:      true,
		},
		{
			name: "cannot allocate",
			budget: Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
				ReserveTokens:   100,
			},
			requested: 800,
			want:      false,
		},
		{
			name: "exact fit",
			budget: Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
				ReserveTokens:   100,
			},
			requested: 700,
			want:      true,
		},
		{
			name: "zero requested",
			budget: Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
				ReserveTokens:   100,
			},
			requested: 0,
			want:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.budget.CanAllocate(tt.requested)
			if got != tt.want {
				t.Errorf("CanAllocate(%d) = %v, want %v", tt.requested, got, tt.want)
			}
		})
	}
}

func TestBudgetAllocate(t *testing.T) {
	tests := []struct {
		name      string
		budget    *Budget
		requested int
		wantErr   string
		wantUsed  int
	}{
		{
			name: "successful allocation",
			budget: &Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
				ReserveTokens:   100,
			},
			requested: 300,
			wantErr:   "",
			wantUsed:  500,
		},
		{
			name:      "nil budget",
			budget:    nil,
			requested: 100,
			wantErr:   "context_mgmt: Budget is nil",
		},
		{
			name: "negative requested",
			budget: &Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
			},
			requested: -1,
			wantErr:   "context_mgmt: requested tokens must be >= 0, got -1",
		},
		{
			name: "exceeds available",
			budget: &Budget{
				AllocatedTokens: 1000,
				UsedTokens:      200,
				ReserveTokens:   100,
			},
			requested: 800,
			wantErr:   "context_mgmt: cannot allocate 800 tokens, only 700 available",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.budget.Allocate(tt.requested)
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("Allocate() unexpected error: %v", err)
				}
				if tt.budget.UsedTokens != tt.wantUsed {
					t.Errorf("UsedTokens = %d, want %d", tt.budget.UsedTokens, tt.wantUsed)
				}
			} else {
				if err == nil {
					t.Errorf("Allocate() expected error containing %q, got nil", tt.wantErr)
				} else if err.Error() != tt.wantErr {
					t.Errorf("Allocate() error = %q, want %q", err.Error(), tt.wantErr)
				}
			}
		})
	}
}

// --- HeuristicCounter tests ---

func TestHeuristicCounterCountTokens(t *testing.T) {
	counter := NewHeuristicCounter()

	tests := []struct {
		name string
		text string
		// We check ranges rather than exact values since this is an estimator.
		minTokens int
		maxTokens int
	}{
		{
			name:      "empty string",
			text:      "",
			minTokens: 0,
			maxTokens: 0,
		},
		{
			name:      "single short word",
			text:      "hello",
			minTokens: 1,
			maxTokens: 2,
		},
		{
			name:      "short sentence",
			text:      "The quick brown fox",
			minTokens: 4,
			maxTokens: 6,
		},
		{
			name:      "longer English sentence",
			text:      "This is a longer sentence with multiple words to test the token estimation heuristic.",
			minTokens: 12,
			maxTokens: 30,
		},
		{
			name:      "Spanish text",
			text:      "Este es un texto en español para probar el contador de tokens determinista.",
			minTokens: 11,
			maxTokens: 30,
		},
		{
			name:      "code snippet",
			text:      "func main() { fmt.Println(\"hello world\") }",
			minTokens: 6,
			maxTokens: 20,
		},
		{
			name:      "long identifier",
			text:      "VeryLongFunctionNameWithManyWords",
			minTokens: 3,
			maxTokens: 15,
		},
		{
			name:      "punctuation heavy",
			text:      "...!!!???---",
			minTokens: 1,
			maxTokens: 4,
		},
		{
			name:      "digits and hash",
			text:      "abc123def456",
			minTokens: 1,
			maxTokens: 3,
		},
		{
			name:      "very long digit sequence",
			text:      "12345678901234567890",
			minTokens: 2,
			maxTokens: 10,
		},
		{
			name:      "whitespace only",
			text:      "   \t\n  ",
			minTokens: 0,
			maxTokens: 3,
		},
		{
			name:      "multiple paragraphs",
			text:      "First paragraph here.\n\nSecond paragraph with more content to test multi-paragraph token counting.",
			minTokens: 13,
			maxTokens: 35,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := counter.CountTokens(tt.text)
			if got < tt.minTokens || got > tt.maxTokens {
				t.Errorf("CountTokens(%q) = %d, want between %d and %d", tt.text, got, tt.minTokens, tt.maxTokens)
			}
		})
	}
}

func TestHeuristicCounterDeterministic(t *testing.T) {
	counter := NewHeuristicCounter()
	text := "The quick brown fox jumps over the lazy dog. 123!@# $%^&*()"

	// Running the same text multiple times should yield the same result.
	first := counter.CountTokens(text)
	for i := 0; i < 10; i++ {
		got := counter.CountTokens(text)
		if got != first {
			t.Errorf("CountTokens() not deterministic: first=%d, iteration %d=%d", first, i, got)
			break
		}
	}
}

func TestHeuristicCounterMonotonicity(t *testing.T) {
	counter := NewHeuristicCounter()

	// Adding more text should not decrease the token count.
	base := "hello world"
	baseCount := counter.CountTokens(base)

	extended := base + " this is more text"
	extendedCount := counter.CountTokens(extended)

	if extendedCount <= baseCount {
		t.Errorf("Monotonicity violated: CountTokens(%q)=%d >= CountTokens(%q)=%d", base, baseCount, extended, extendedCount)
	}
}

func TestHeuristicCounterImplementsTokenCounter(t *testing.T) {
	var _ TokenCounter = NewHeuristicCounter()
}

// --- Integration: ContextWindow with TokenCounter ---

func TestContextWindowWithTokenCounter(t *testing.T) {
	counter := NewHeuristicCounter()
	window := ContextWindow{
		MaxTokens: 1000,
		Threshold: 0.75,
	}

	// Simulate adding messages.
	messages := []string{
		"System: You are a helpful assistant.",
		"User: Please write a Go function to sort a slice.",
		"Assistant: Here's a simple bubble sort implementation in Go.",
	}

	for _, msg := range messages {
		tokens := counter.CountTokens(msg)
		window.CurrentTokens += tokens
	}

	// Validate the window state.
	if err := window.Validate(); err != nil {
		t.Errorf("ContextWindow.Validate() after token accumulation: %v", err)
	}

	// Check that compaction is not needed for small messages.
	if window.IsCompactionNeeded() {
		t.Errorf("IsCompactionNeeded() = true, expected false for small messages (tokens=%d, threshold=%d)",
			window.CurrentTokens, window.ThresholdTokens())
	}
}

func TestBudgetWithTokenCounter(t *testing.T) {
	counter := NewHeuristicCounter()
	budget := Budget{
		AllocatedTokens: 500,
		ReserveTokens:   50,
	}

	texts := []string{
		"First message content here.",
		"Second message with more content.",
	}

	for _, text := range texts {
		tokens := counter.CountTokens(text)
		err := budget.Allocate(tokens)
		if err != nil {
			t.Fatalf("Budget.Allocate(%d) failed: %v", tokens, err)
		}
	}

	if budget.UsedTokens == 0 {
		t.Error("Budget.UsedTokens should be > 0 after allocations")
	}

	if err := budget.Validate(); err != nil {
		t.Errorf("Budget.Validate() after allocations: %v", err)
	}
}
