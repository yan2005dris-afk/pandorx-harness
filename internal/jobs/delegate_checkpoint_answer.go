package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var _ CheckpointAnswerStore = (*DelegateJobRepositorySQLite)(nil)

// errCheckpointAnswerNotApplied is the CAS miss of one answer command. The
// caller classifies it by re-reading the row; nothing was mutated.
var errCheckpointAnswerNotApplied = errors.New("delegate_jobs: checkpoint answer not applied")

// AnswerInputCheckpoint applies one human answer command to the exact pause it
// names. The UPDATE is the compare-and-set on the checkpoint identity and the
// answer command: step, question text, typed details and checkpoint must still
// match, and a command id may only fill an empty slot or replay its own. The
// event keeps the identity, the command, the answer digest and the attribution,
// never the answer text.
func (r *DelegateJobRepositorySQLite) AnswerInputCheckpoint(ctx context.Context, job *DelegateJob, answer string, detail CheckpointAnswerDetail) error {
	if err := ValidateDelegateJobTransition(DelegateJobNeedsInput, DelegateJobQueued, DelegateJobActorHumanAnswer); err != nil {
		return fmt.Errorf("delegate_jobs: answer input checkpoint transition: %w", err)
	}
	if detail.CommandID == "" {
		return fmt.Errorf("delegate_jobs: answer command id is required")
	}
	details, err := job.QuestionDetailsJSON()
	if err != nil {
		return fmt.Errorf("delegate_jobs: checkpoint question details: %w", err)
	}
	err = r.mutateWithEventDetailAndAttempt(ctx, job.ID, string(DelegateJobNeedsInput),
		JobEventActorHuman, JobEventCauseHumanAnswer, errCheckpointAnswerNotApplied, nil, detail.JSON(), `
		UPDATE delegation_jobs
		SET state = 'queued', user_answer = ?, queued_at = ?,
		    checkpoint_id = ?, answer_command_id = ?, answered_by = ?, answered_at = ?,
		    human_answer_pending = 1,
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
func (r *DelegateJobRepositorySQLite) classifyCheckpointAnswer(ctx context.Context, jobID, answer string, detail CheckpointAnswerDetail) error {
	stored, err := r.Get(ctx, jobID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: job %s no longer exists", ErrCheckpointObsolete, jobID)
		}
		return err
	}
	if stored.CheckpointID != detail.CheckpointID || stored.AnswerCommandID != detail.CommandID {
		return fmt.Errorf("%w: job %s no longer holds checkpoint %s", ErrCheckpointObsolete, jobID, detail.CheckpointID)
	}
	if stored.UserAnswer != answer {
		return fmt.Errorf("%w: command %s was applied with a different answer", ErrAnswerCommandConflict, detail.CommandID)
	}
	return fmt.Errorf("%w: command %s already answered checkpoint %s", ErrAlreadyAnswered, detail.CommandID, detail.CheckpointID)
}
