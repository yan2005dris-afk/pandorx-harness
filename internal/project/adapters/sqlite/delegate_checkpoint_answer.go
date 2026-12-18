package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var _ delegate_jobs.CheckpointAnswerStore = (*DelegateJobRepositorySQLite)(nil)

// AnswerInputCheckpoint applies one human answer to the exact pause it names.
// The UPDATE is the compare-and-set on the derived checkpoint identity: step,
// question text and typed details must still match, so a replaced pause is a
// typed conflict that mutates nothing. The event keeps the identity, the answer
// digest and the attribution, never the answer text.
func (r *DelegateJobRepositorySQLite) AnswerInputCheckpoint(ctx context.Context, job *project.DelegateJob, answer string, detail project.CheckpointAnswerDetail) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobNeedsInput, project.DelegateJobQueued, project.DelegateJobActorHumanAnswer); err != nil {
		return fmt.Errorf("delegate_jobs: answer input checkpoint transition: %w", err)
	}
	details, err := job.QuestionDetailsJSON()
	if err != nil {
		return fmt.Errorf("delegate_jobs: checkpoint question details: %w", err)
	}
	return r.mutateWithEventDetailAndAttempt(ctx, job.ID, string(project.DelegateJobNeedsInput),
		project.JobEventActorHuman, project.JobEventCauseHumanAnswer, delegate_jobs.ErrCheckpointObsolete, nil, detail.JSON(), `
		UPDATE delegation_jobs
		SET state = 'queued', user_answer = ?, queued_at = ?, claimed_by = NULL, lease_expires_at = NULL
		WHERE id = ? AND coalesce(step_id, '') = ? AND coalesce(question, '') = ?
		  AND coalesce(question_details, '') = ? AND state = 'needs_input'`,
		nullString(answer), time.Now().UTC(), job.ID, job.StepID, job.Question, details)
}
