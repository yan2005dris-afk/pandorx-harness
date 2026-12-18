package delegate_jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"strings"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var (
	// ErrCheckpointObsolete means the pause the answer names was answered,
	// replaced or resolved, so the answer changes nothing.
	ErrCheckpointObsolete = errors.New("delegate_jobs: checkpoint is obsolete")
	// ErrCheckpointChildBatch means the pause belongs to the child-batch ledger.
	ErrCheckpointChildBatch = errors.New("delegate_jobs: checkpoint is a child batch")
	// ErrInvalidCheckpointAnswer means the answer does not match the typed question.
	ErrInvalidCheckpointAnswer = errors.New("delegate_jobs: invalid checkpoint answer")
)

// CheckpointAnswerStore is the durable surface one human answer needs.
type CheckpointAnswerStore interface {
	Get(ctx context.Context, id string) (*project.DelegateJob, error)
	AnswerInputCheckpoint(ctx context.Context, job *project.DelegateJob, answer string, detail project.CheckpointAnswerDetail) error
}

// AnswerInput is one human answer command, shared by every surface.
type AnswerInput struct {
	JobID      string
	Answer     string
	Selections []string
	Surface    project.AnswerSurface
}

// OSAccount names the operating-system account this process runs as: the
// attribution ADR 0042 allows, not an authenticated person.
func OSAccount() string {
	if current, err := user.Current(); err == nil && current.Username != "" {
		return current.Username
	}
	return fmt.Sprintf("uid:%d", os.Getuid())
}

// AnswerCheckpoint is the one use case every answer surface calls: it validates
// the answer against the typed question and applies it to the exact checkpoint
// it names, recording the OS account and surface.
func AnswerCheckpoint(ctx context.Context, store CheckpointAnswerStore, in AnswerInput, answeredBy string) error {
	job, err := store.Get(ctx, in.JobID)
	if err != nil {
		return err
	}
	if job.State != string(project.DelegateJobNeedsInput) {
		return fmt.Errorf("%w: job %s is %s; expected needs_input", ErrCheckpointObsolete, job.ID, job.State)
	}
	if strings.HasPrefix(job.Question, project.ChildDelegationPrefix) {
		return fmt.Errorf("%w: job %s requested an approved child batch; use pandorx job children", ErrCheckpointChildBatch, job.ID)
	}
	question := job.TypedQuestion()
	answer := strings.TrimSpace(in.Answer)
	switch {
	case len(question.Options) > 0:
		if len(in.Selections) == 0 {
			return fmt.Errorf("%w: this question requires --select", ErrInvalidCheckpointAnswer)
		}
		answer, err = question.Selection(in.Selections)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidCheckpointAnswer, err)
		}
	case len(in.Selections) > 0:
		return fmt.Errorf("%w: this question has no options", ErrInvalidCheckpointAnswer)
	case answer == "":
		return fmt.Errorf("%w: the answer is empty", ErrInvalidCheckpointAnswer)
	}
	identity, err := project.InputCheckpointIdentityOf(*job)
	if err != nil {
		return fmt.Errorf("delegate_jobs: checkpoint identity: %w", err)
	}
	detail := project.NewCheckpointAnswerDetail(identity, answer, answeredBy, in.Surface, time.Now())
	return store.AnswerInputCheckpoint(ctx, job, answer, detail)
}
