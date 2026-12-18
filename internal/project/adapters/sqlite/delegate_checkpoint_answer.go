package sqlite

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var _ delegate_jobs.CheckpointAnswerStore = (*DelegateJobRepositorySQLite)(nil)

// errCheckpointAnswerNotApplied is the CAS miss of one answer command. The
// caller classifies it by re-reading the row; nothing was mutated.
var errCheckpointAnswerNotApplied = errors.New("delegate_jobs: checkpoint answer not applied")

// AnswerInputCheckpoint applies one human answer command to the exact pause it
// names. The UPDATE is the compare-and-set on the checkpoint identity and the
// answer command: step, question text, typed details and checkpoint must still
// match, and a command id may only fill an empty slot or replay its own. The
// event keeps the identity, the command, the answer digest and the attribution,
// never the answer text.
func (r *DelegateJobRepositorySQLite) AnswerInputCheckpoint(ctx context.Context, job *project.DelegateJob, answer string, detail project.CheckpointAnswerDetail) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobNeedsInput, project.DelegateJobQueued, project.DelegateJobActorHumanAnswer); err != nil {
		return fmt.Errorf("delegate_jobs: answer input checkpoint transition: %w", err)
	}
	if detail.CommandID == "" {
		return fmt.Errorf("delegate_jobs: answer command id is required")
	}
	details, err := job.QuestionDetailsJSON()
	if err != nil {
		return fmt.Errorf("delegate_jobs: checkpoint question details: %w", err)
	}
	err = r.mutateWithEventDetailAndAttempt(ctx, job.ID, string(project.DelegateJobNeedsInput),
		project.JobEventActorHuman, project.JobEventCauseHumanAnswer, errCheckpointAnswerNotApplied, nil, detail.JSON(), `
		UPDATE delegation_jobs
		SET state = 'queued', user_answer = ?, queued_at = ?,
		    checkpoint_id = ?, answer_command_id = ?, answered_by = ?, answered_at = ?,
		    claimed_by = NULL, lease_expires_at = NULL
		WHERE id = ? AND state = 'needs_input'
		  AND coalesce(step_id, '') = ? AND coalesce(question, '') = ? AND coalesce(question_details, '') = ?
		  AND (checkpoint_id IS NULL OR checkpoint_id = ?)
		  AND (answer_command_id IS NULL OR answer_command_id = ?)`,
		nullString(answer), time.Now().UTC(), detail.CheckpointID, detail.CommandID, detail.AnsweredBy, detail.AnsweredAt,
		job.ID, job.StepID, job.Question, details, detail.CheckpointID, detail.CommandID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, errCheckpointAnswerNotApplied) {
		return err
	}
	return r.classifyCheckpointAnswer(ctx, job.ID, answer, detail)
}

// classifyCheckpointAnswer distinguishes a replay of an applied command from a
// command for an answered or superseded pause. It only reads.
func (r *DelegateJobRepositorySQLite) classifyCheckpointAnswer(ctx context.Context, jobID, answer string, detail project.CheckpointAnswerDetail) error {
	stored, err := r.Get(ctx, jobID)
	if err != nil {
		if errors.Is(err, delegate_jobs.ErrNotFound) {
			return fmt.Errorf("%w: job %s no longer exists", delegate_jobs.ErrCheckpointObsolete, jobID)
		}
		return err
	}
	if stored.CheckpointID != detail.CheckpointID || stored.AnswerCommandID != detail.CommandID {
		return fmt.Errorf("%w: job %s no longer holds checkpoint %s", delegate_jobs.ErrCheckpointObsolete, jobID, detail.CheckpointID)
	}
	if stored.UserAnswer != answer {
		return fmt.Errorf("%w: command %s was applied with a different answer", delegate_jobs.ErrAnswerCommandConflict, detail.CommandID)
	}
	return fmt.Errorf("%w: command %s already answered checkpoint %s", delegate_jobs.ErrAlreadyAnswered, detail.CommandID, detail.CheckpointID)
}
