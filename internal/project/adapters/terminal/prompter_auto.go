package terminal

import (
	"context"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/wizard"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var _ wizard.Prompter = (*PrompterAuto)(nil)

// PrompterAuto accepts detected proposals and chooses a deterministic option
// when no repository evidence is available.
type PrompterAuto struct{}

// NewPrompterAuto returns a non-interactive prompter for CI and piped input.
func NewPrompterAuto() *PrompterAuto { return &PrompterAuto{} }

// Confirm accepts a repository-derived proposal when it matches the question.
func (p *PrompterAuto) Confirm(ctx context.Context, proposal project.StageProposal, question project.Question) (project.Answer, error) {
	if err := ctx.Err(); err != nil {
		return project.Answer{}, err
	}
	if _, ok := question.Find(proposal.Option); ok {
		return project.Answer{Option: proposal.Option}, nil
	}
	return p.Ask(ctx, question)
}

// Ask chooses the first option that does not require user-supplied text. If a
// question only offers free text, it selects that option with an empty detail
// rather than blocking on stdin.
func (p *PrompterAuto) Ask(ctx context.Context, question project.Question) (project.Answer, error) {
	if err := ctx.Err(); err != nil {
		return project.Answer{}, err
	}
	for _, option := range question.Options {
		if !option.FreeText {
			return project.Answer{Option: option.Letter}, nil
		}
	}
	if len(question.Options) > 0 {
		return project.Answer{Option: question.Options[0].Letter}, nil
	}
	return project.Answer{}, fmt.Errorf("prompt: question %q has no options", question.ID)
}
