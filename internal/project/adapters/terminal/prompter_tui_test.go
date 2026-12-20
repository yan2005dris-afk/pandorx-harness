package terminal

import (
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func TestPrompterTUIModelTransitions(t *testing.T) {
	question, ok := project.QuestionFor(project.StageSystemNature)
	if !ok {
		t.Fatal("missing system nature question")
	}
	freeTextQuestion := project.Question{
		ID:    "scope_mvp.features",
		Title: "Features",
		Text:  "Describe the features.",
		Options: []project.Option{
			{Letter: "A", Label: "Write details", FreeText: true},
		},
	}
	proposal := &project.StageProposal{
		Stage:    project.StageSystemNature,
		Option:   "D",
		Label:    "CLI tool",
		Evidence: []string{"go.mod"},
	}

	tests := []struct {
		name          string
		question      project.Question
		proposal      *project.StageProposal
		keys          []tea.KeyMsg
		wantCursor    int
		wantTextInput bool
		wantDone      bool
		wantCancelled bool
		wantAnswer    jobs.Answer
		viewContains  []string
	}{
		{
			name:         "initial state renders stage title and question",
			question:     question,
			viewContains: []string{"Stage 1/8", question.Title, question.Text, "[A]"},
		},
		{
			name:       "down arrow moves selection",
			question:   question,
			keys:       []tea.KeyMsg{{Type: tea.KeyDown}},
			wantCursor: 1,
		},
		{
			name:       "j moves selection",
			question:   question,
			keys:       []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune{'j'}}},
			wantCursor: 1,
		},
		{
			name:       "k and up stay at the first option",
			question:   question,
			keys:       []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune{'k'}}, {Type: tea.KeyUp}},
			wantCursor: 0,
		},
		{
			name:       "enter selects an option",
			question:   question,
			keys:       []tea.KeyMsg{{Type: tea.KeyEnter}},
			wantDone:   true,
			wantAnswer: jobs.Answer{Option: "A"},
		},
		{
			name:         "free text option enters and completes text input",
			question:     freeTextQuestion,
			keys:         []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyRunes, Runes: []rune("custom details")}, {Type: tea.KeyEnter}},
			wantDone:     true,
			wantAnswer:   jobs.Answer{Option: "A", Other: "custom details"},
			viewContains: []string{"Specify:"},
		},
		{
			name:          "escape cancels",
			question:      question,
			keys:          []tea.KeyMsg{{Type: tea.KeyEsc}},
			wantCancelled: true,
			viewContains:  []string{"Setup cancelled"},
		},
		{
			name:          "control c cancels",
			question:      question,
			keys:          []tea.KeyMsg{{Type: tea.KeyCtrlC}},
			wantCancelled: true,
		},
		{
			name:         "detected proposal is selected initially",
			question:     question,
			proposal:     proposal,
			keys:         []tea.KeyMsg{{Type: tea.KeyEnter}},
			wantCursor:   3,
			wantDone:     true,
			wantAnswer:   jobs.Answer{Option: "D"},
			viewContains: []string{"Detected recommendation: [D] CLI tool", "go.mod"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := newPrompterTUIModel(tt.question, tt.proposal)
			if cmd := model.Init(); cmd != nil {
				t.Fatal("Init() returned a command, want nil")
			}
			for _, key := range tt.keys {
				updated, _ := model.Update(key)
				model = updated.(*prompterTUIModel)
			}
			if model.cursor != tt.wantCursor {
				t.Errorf("cursor = %d, want %d", model.cursor, tt.wantCursor)
			}
			if model.textInput != tt.wantTextInput && !tt.wantDone {
				t.Errorf("textInput = %v, want %v", model.textInput, tt.wantTextInput)
			}
			if model.done != tt.wantDone {
				t.Errorf("done = %v, want %v", model.done, tt.wantDone)
			}
			if model.cancelled != tt.wantCancelled {
				t.Errorf("cancelled = %v, want %v", model.cancelled, tt.wantCancelled)
			}
			if model.answer != tt.wantAnswer {
				t.Errorf("answer = %#v, want %#v", model.answer, tt.wantAnswer)
			}
			view := model.View()
			for _, expected := range tt.viewContains {
				if !strings.Contains(view, expected) {
					t.Errorf("View() does not contain %q:\n%s", expected, view)
				}
			}
		})
	}
}
