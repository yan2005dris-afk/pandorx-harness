package ipc

import (
	"context"
	"errors"
	"strings"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var (
	errJobAnswerNotRespondable = errors.New("job checkpoint is not respondable")
	errJobAnswerInvalid        = errors.New("invalid checkpoint answer")
)

type jobAnswerFailure struct {
	message string
	kind    error
}

func (e jobAnswerFailure) Error() string { return e.message }
func (e jobAnswerFailure) Unwrap() error { return e.kind }

func resumeJobInputCheckpoint(ctx context.Context, repo *projectsqlite.DelegateJobRepositorySQLite, jobID, answer string, selections []string, commandID string, surface project.AnswerSurface) error {
	if strings.TrimSpace(answer) != "" && len(selections) > 0 {
		return jobAnswerFailure{message: "answer and selections are mutually exclusive", kind: errJobAnswerInvalid}
	}
	err := delegate_jobs.AnswerCheckpoint(ctx, repo, delegate_jobs.AnswerInput{
		JobID: jobID, Answer: answer, Selections: selections, Surface: surface, CommandID: commandID,
	}, delegate_jobs.OSAccount())
	switch {
	case err == nil, errors.Is(err, delegate_jobs.ErrAlreadyAnswered):
		return err
	case errors.Is(err, delegate_jobs.ErrInvalidCheckpointAnswer), errors.Is(err, delegate_jobs.ErrAnswerCommandConflict):
		return jobAnswerFailure{message: err.Error(), kind: errJobAnswerInvalid}
	case errors.Is(err, delegate_jobs.ErrCheckpointObsolete), errors.Is(err, delegate_jobs.ErrCheckpointChildBatch):
		return jobAnswerFailure{message: err.Error(), kind: errJobAnswerNotRespondable}
	default:
		return err
	}
}

// ResumeJobInputCheckpoint records a human answer for a paused job checkpoint.
func ResumeJobInputCheckpoint(ctx context.Context, repo *projectsqlite.DelegateJobRepositorySQLite, jobID, answer string, selections []string, commandID string, surface project.AnswerSurface) error {
	return resumeJobInputCheckpoint(ctx, repo, jobID, answer, selections, commandID, surface)
}
