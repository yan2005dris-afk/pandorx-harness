package terminal

import (
	"context"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/wizard"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var _ wizard.Prompter = (*PrompterTUI)(nil)

// PrompterTUI asks onboarding questions in an interactive Bubble Tea program.
type PrompterTUI struct {
	in  io.Reader
	out io.Writer
}

// NewPrompterTUI wires the TUI to terminal input and output.
func NewPrompterTUI(in io.Reader, out io.Writer) *PrompterTUI {
	return &PrompterTUI{in: in, out: out}
}

// Ask presents the question and returns the selected answer.
func (p *PrompterTUI) Ask(ctx context.Context, question project.Question) (jobs.Answer, error) {
	return p.run(ctx, newPrompterTUIModel(question, nil))
}

// Confirm presents a detected answer as the initial selection. The human can
// accept it with Enter or choose a different option.
func (p *PrompterTUI) Confirm(ctx context.Context, proposal project.StageProposal, question project.Question) (jobs.Answer, error) {
	return p.run(ctx, newPrompterTUIModel(question, &proposal))
}

func (p *PrompterTUI) run(ctx context.Context, model *prompterTUIModel) (jobs.Answer, error) {
	if err := ctx.Err(); err != nil {
		return jobs.Answer{}, err
	}
	if p == nil || p.in == nil || p.out == nil {
		return jobs.Answer{}, fmt.Errorf("prompt: TUI input and output are required")
	}
	program := tea.NewProgram(model,
		tea.WithInput(p.in),
		tea.WithOutput(p.out),
		tea.WithContext(ctx),
	)
	final, err := program.Run()
	if err != nil {
		return jobs.Answer{}, fmt.Errorf("prompt: TUI: %w", err)
	}
	result, ok := final.(*prompterTUIModel)
	if !ok {
		return jobs.Answer{}, fmt.Errorf("prompt: TUI returned an unexpected model")
	}
	if result.cancelled {
		return jobs.Answer{}, errPromptCancelled
	}
	if !result.done {
		return jobs.Answer{}, fmt.Errorf("prompt: TUI ended without an answer")
	}
	return result.answer, nil
}

var errPromptCancelled = fmt.Errorf("prompt: cancelled")

type prompterTUIModel struct {
	question  project.Question
	proposal  *project.StageProposal
	cursor    int
	textInput bool
	input     []rune
	answer    jobs.Answer
	done      bool
	cancelled bool
}

func newPrompterTUIModel(question project.Question, proposal *project.StageProposal) *prompterTUIModel {
	model := &prompterTUIModel{question: question, proposal: proposal}
	if proposal != nil {
		for i, option := range question.Options {
			if option.Letter == proposal.Option {
				model.cursor = i
				break
			}
		}
	}
	return model
}

func (m *prompterTUIModel) Init() tea.Cmd { return nil }

func (m *prompterTUIModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	if m.done || m.cancelled {
		return m, tea.Quit
	}
	key, ok := message.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
		m.cancelled = true
		return m, tea.Quit
	}

	if m.textInput {
		switch key.Type {
		case tea.KeyEnter:
			m.answer.Other = strings.TrimSpace(string(m.input))
			m.done = true
			return m, tea.Quit
		case tea.KeyBackspace:
			if len(m.input) > 0 {
				m.input = m.input[:len(m.input)-1]
			}
		case tea.KeySpace:
			m.input = append(m.input, ' ')
		case tea.KeyRunes:
			m.input = append(m.input, key.Runes...)
		}
		return m, nil
	}

	switch key.Type {
	case tea.KeyUp:
		m.move(-1)
	case tea.KeyDown:
		m.move(1)
	case tea.KeyEnter:
		if m.cursor < 0 || m.cursor >= len(m.question.Options) {
			return m, nil
		}
		option := m.question.Options[m.cursor]
		m.answer.Option = option.Letter
		if option.FreeText {
			m.textInput = true
			return m, nil
		}
		m.done = true
		return m, tea.Quit
	case tea.KeyRunes:
		if len(key.Runes) == 1 {
			switch key.Runes[0] {
			case 'j':
				m.move(1)
			case 'k':
				m.move(-1)
			}
		}
	}
	return m, nil
}

func (m *prompterTUIModel) move(delta int) {
	if len(m.question.Options) == 0 {
		return
	}
	m.cursor += delta
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(m.question.Options) {
		m.cursor = len(m.question.Options) - 1
	}
}

func (m *prompterTUIModel) View() string {
	var view strings.Builder
	if m.cancelled {
		return "Setup cancelled.\n"
	}
	if stage := stageHeader(m.question.ID); stage != "" {
		fmt.Fprintf(&view, "%s\n", stage)
	} else {
		view.WriteString("Pandorx setup\n")
	}
	fmt.Fprintf(&view, "\n%s\n%s\n", m.question.Title, m.question.Text)
	if m.proposal != nil {
		fmt.Fprintf(&view, "\nDetected recommendation: [%s] %s\n", m.proposal.Option, m.proposal.Label)
		for _, evidence := range m.proposal.Evidence {
			fmt.Fprintf(&view, "  - %s\n", evidence)
		}
	}
	if m.textInput {
		fmt.Fprintf(&view, "\nSpecify: %s▏\n", string(m.input))
		view.WriteString("Enter to continue · Esc to cancel\n")
		return view.String()
	}
	view.WriteString("\n")
	for i, option := range m.question.Options {
		marker := "  "
		if i == m.cursor {
			marker = "› "
		}
		fmt.Fprintf(&view, "%s[%s] %s\n", marker, option.Letter, option.Label)
		if option.Detail != "" {
			fmt.Fprintf(&view, "    %s\n", option.Detail)
		}
	}
	view.WriteString("\n↑/k and ↓/j to move · Enter to select · Esc to cancel\n")
	return view.String()
}

func stageHeader(questionID string) string {
	for index, stage := range project.Stages {
		key := string(stage)
		if questionID != key && !strings.HasPrefix(questionID, key+".") {
			continue
		}
		return fmt.Sprintf("Stage %d/8", index+1)
	}
	return ""
}
