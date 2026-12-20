package terminal

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"io"
	"strings"

	"github.com/mattn/go-isatty"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/wizard"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// The prompter is the adapter of the wizard's port. The assertion makes the
// repartition verifiable by the compiler: if the port changes and this
// adapter stops satisfying it, the build breaks here.
var _ wizard.Prompter = (*PrompterTerminal)(nil)

var errNoTerminal = errors.New(
	"prompt: no terminal available: the interactive wizard requires a terminal; use `pandorx init stage next` and `pandorx init stage answer` to resolve stages non-interactively",
)

type fdReader interface {
	Fd() uintptr
}

// PrompterTerminal asks the human on the terminal.
//
// It is the terminal implementation of the wizard's prompter port. The
// wizard itself never talks to a person, so a test replays a session with a
// scripted prompter and this one only has to be readable.
type PrompterTerminal struct {
	in     io.Reader
	out    io.Writer
	reader *bufio.Reader
}

// NewPrompterTerminal wires the prompter to a reader and a writer.
func NewPrompterTerminal(in io.Reader, out io.Writer) *PrompterTerminal {
	return &PrompterTerminal{in: in, out: out, reader: bufio.NewReader(in)}
}

// Confirm shows a derived proposal with its evidence and asks whether it
// holds. A human that says no gets the open question instead.
func (p *PrompterTerminal) Confirm(ctx context.Context, proposal project.StageProposal, question project.Question) (jobs.Answer, error) {
	if err := ctx.Err(); err != nil {
		return jobs.Answer{}, err
	}
	if err := p.requireTerminal(); err != nil {
		return jobs.Answer{}, err
	}
	fmt.Fprintf(p.out, "\n[%d/8] %s\n", stageNumber(proposal.Stage), question.Title)
	fmt.Fprintf(p.out, "  %s\n\n", question.Text)
	fmt.Fprintf(p.out, "  The repository already answers this stage:\n\n")
	fmt.Fprintf(p.out, "  [%s] %s\n", proposal.Option, proposal.Label)
	if len(proposal.Evidence) > 0 {
		fmt.Fprintf(p.out, "\n  Evidence:\n")
		for _, item := range proposal.Evidence {
			fmt.Fprintf(p.out, "    - %s\n", item)
		}
	}
	fmt.Fprintf(p.out, "\n  Keep it? [Y/n] ")
	line, err := p.readLine()
	if err != nil {
		return jobs.Answer{}, err
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "y", "yes":
		return jobs.Answer{Option: proposal.Option}, nil
	}
	return p.Ask(ctx, question)
}

// Ask shows a question and reads the answer.
func (p *PrompterTerminal) Ask(ctx context.Context, question project.Question) (jobs.Answer, error) {
	if err := ctx.Err(); err != nil {
		return jobs.Answer{}, err
	}
	if err := p.requireTerminal(); err != nil {
		return jobs.Answer{}, err
	}
	fmt.Fprintf(p.out, "\n%s\n", question.Text)
	fmt.Fprintf(p.out, "\n")
	for _, option := range question.Options {
		fmt.Fprintf(p.out, "  [%s] %s\n", option.Letter, option.Label)
		if option.Detail != "" {
			fmt.Fprintf(p.out, "        %s\n", option.Detail)
		}
	}
	fmt.Fprintf(p.out, "\n  Answer: ")
	line, err := p.readLine()
	if err != nil {
		return jobs.Answer{}, err
	}
	answer := jobs.Answer{Option: strings.ToUpper(strings.TrimSpace(line))}
	if _, ok := question.Find(answer.Option); !ok {
		return jobs.Answer{}, fmt.Errorf("prompt: unknown option %q", answer.Option)
	}
	option, _ := question.Find(answer.Option)
	if option.FreeText {
		fmt.Fprintf(p.out, "  Specify: ")
		detail, err := p.readLine()
		if err != nil {
			return jobs.Answer{}, err
		}
		answer.Other = strings.TrimSpace(detail)
	}
	return answer, nil
}

// requireTerminal checks that the input is a terminal before asking the
// human. An OS file descriptor that is not a TTY (for example a pipe or
// /dev/null) cannot run the interactive wizard.
func (p *PrompterTerminal) requireTerminal() error {
	if p == nil || p.in == nil {
		return errNoTerminal
	}
	if f, ok := p.in.(fdReader); ok {
		if !isatty.IsTerminal(f.Fd()) && !isatty.IsCygwinTerminal(f.Fd()) {
			return errNoTerminal
		}
	}
	return nil
}

// readLine reads one line from the input.
func (p *PrompterTerminal) readLine() (string, error) {
	line, err := p.reader.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		if errors.Is(err, io.EOF) {
			return "", errNoTerminal
		}
		return "", fmt.Errorf("prompt: read: %w", err)
	}
	return line, nil
}

// stageNumber returns the one-based position of a stage.
func stageNumber(stage project.Stage) int {
	number, err := project.StageNumber(stage)
	if err != nil {
		return 0
	}
	return number
}
