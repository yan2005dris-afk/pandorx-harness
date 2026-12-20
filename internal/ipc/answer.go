package ipc

import (
	"context"
	"errors"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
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

func resumeJobInputCheckpoint(ctx context.Context, repo *jobs.DelegateJobRepositorySQLite, jobID, answer string, selections []string, commandID string, surface jobs.AnswerSurface) error {
	if strings.TrimSpace(answer) != "" && len(selections) > 0 {
		return jobAnswerFailure{message: "answer and selections are mutually exclusive", kind: errJobAnswerInvalid}
	}
	err := jobs.AnswerCheckpoint(ctx, repo, jobs.AnswerInput{
		JobID: jobID, Answer: answer, Selections: selections, Surface: surface, CommandID: commandID,
	}, jobs.OSAccount())
	switch {
	case err == nil, errors.Is(err, jobs.ErrAlreadyAnswered):
		return err
	case errors.Is(err, jobs.ErrInvalidCheckpointAnswer), errors.Is(err, jobs.ErrAnswerCommandConflict):
		return jobAnswerFailure{message: err.Error(), kind: errJobAnswerInvalid}
	case errors.Is(err, jobs.ErrCheckpointObsolete), errors.Is(err, jobs.ErrCheckpointChildBatch):
		return jobAnswerFailure{message: err.Error(), kind: errJobAnswerNotRespondable}
	default:
		return err
	}
}

// ResumeJobInputCheckpoint records a human answer for a paused job checkpoint.
func ResumeJobInputCheckpoint(ctx context.Context, repo *jobs.DelegateJobRepositorySQLite, jobID, answer string, selections []string, commandID string, surface jobs.AnswerSurface) error {
	return resumeJobInputCheckpoint(ctx, repo, jobID, answer, selections, commandID, surface)
}
