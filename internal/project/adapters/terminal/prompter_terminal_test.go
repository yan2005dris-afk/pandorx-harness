package terminal_test

import (
	"bytes"
	"context"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/terminal"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func TestPrompterTerminalWithoutTerminal(t *testing.T) {
	question, ok := project.QuestionFor(project.StageSystemNature)
	if !ok {
		t.Fatal("missing question for system_nature")
	}
	proposal := project.StageProposal{
		Stage:    project.StageSystemNature,
		Option:   "D",
		Label:    "CLI / Developer Tool",
		Evidence: []string{"cmd/pandorx/main.go"},
	}

	newPipeWithData := func(t *testing.T, data string) io.Reader {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		t.Cleanup(func() { _ = r.Close() })
		if data != "" {
			if _, err := io.WriteString(w, data); err != nil {
				t.Fatalf("write pipe: %v", err)
			}
		}
		_ = w.Close()
		return r
	}

	tests := []struct {
		name string
		in   func(t *testing.T) io.Reader
		call func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error)
	}{
		{
			name: "ask fails on pipe input even when data is buffered",
			in:   func(t *testing.T) io.Reader { return newPipeWithData(t, "D\n") },
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Ask(ctx, question)
			},
		},
		{
			name: "confirm fails on pipe input even when data is buffered",
			in:   func(t *testing.T) io.Reader { return newPipeWithData(t, "y\n") },
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Confirm(ctx, proposal, question)
			},
		},
		{
			name: "ask fails on empty reader without terminal",
			in:   func(_ *testing.T) io.Reader { return strings.NewReader("") },
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Ask(ctx, question)
			},
		},
		{
			name: "confirm fails on empty reader without terminal",
			in:   func(_ *testing.T) io.Reader { return strings.NewReader("") },
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Confirm(ctx, proposal, question)
			},
		},
		{
			name: "ask fails on nil reader",
			in:   func(_ *testing.T) io.Reader { return nil },
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Ask(ctx, question)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			prompter := terminal.NewPrompterTerminal(tt.in(t), &out)

			_, err := tt.call(context.Background(), prompter)
			if err == nil {
				t.Fatal("expected an error when no terminal is available, got nil")
			}
			if !strings.Contains(err.Error(), "terminal") {
				t.Errorf("error %q does not mention terminal", err.Error())
			}
			if !strings.Contains(err.Error(), "init stage") {
				t.Errorf("error %q does not mention init stage", err.Error())
			}
		})
	}
}

func TestPrompterTerminalWithReaderInput(t *testing.T) {
	question, ok := project.QuestionFor(project.StageSystemNature)
	if !ok {
		t.Fatal("missing question for system_nature")
	}
	proposal := project.StageProposal{
		Stage:    project.StageSystemNature,
		Option:   "D",
		Label:    "CLI / Developer Tool",
		Evidence: []string{"cmd/pandorx/main.go"},
	}

	tests := []struct {
		name       string
		input      string
		call       func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error)
		wantOption string
		wantOther  string
	}{
		{
			name:  "ask reads selected option",
			input: "D\n",
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Ask(ctx, question)
			},
			wantOption: "D",
		},
		{
			name:  "ask reads free text detail",
			input: "F\ncustom runtime\n",
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Ask(ctx, question)
			},
			wantOption: "F",
			wantOther:  "custom runtime",
		},
		{
			name:  "confirm keeps proposal on yes",
			input: "y\n",
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Confirm(ctx, proposal, question)
			},
			wantOption: "D",
		},
		{
			name:  "confirm falls back to ask on no",
			input: "n\nA\n",
			call: func(ctx context.Context, p *terminal.PrompterTerminal) (jobs.Answer, error) {
				return p.Confirm(ctx, proposal, question)
			},
			wantOption: "A",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			prompter := terminal.NewPrompterTerminal(strings.NewReader(tt.input), &out)

			got, err := tt.call(context.Background(), prompter)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Option != tt.wantOption {
				t.Fatalf("option = %q, want %q", got.Option, tt.wantOption)
			}
			if got.Other != tt.wantOther {
				t.Fatalf("other = %q, want %q", got.Other, tt.wantOther)
			}
		})
	}
}
