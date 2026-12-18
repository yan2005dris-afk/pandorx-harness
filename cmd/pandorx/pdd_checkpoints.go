package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// openCheckpointReadDB opens the workspace database read-only when it exists
// and carries delegation jobs. It never migrates: a v20 workspace has no answer
// columns and still reads, because the checks only query existing columns.
func openCheckpointReadDB(ctx context.Context, rootDir string) (*sqlite.DB, error) {
	path, err := storage.ProjectDBPath(rootDir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read workspace database %s: %w", path, err)
	}
	db, err := sqlite.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	var jobs int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'delegation_jobs'`).Scan(&jobs); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("inspect delegation jobs of %s: %w", path, err)
	}
	if jobs == 0 {
		_ = db.Close()
		return nil, nil
	}
	return db, nil
}

// checkpointFindings is R9: a human checkpoint and its answer command must be
// consistent. It is read-only, tolerates a v20 workspace without the answer
// columns, and no finding is auto-fixable.
func checkpointFindings(ctx context.Context, rootDir string) ([]pdd_doctor.Finding, error) {
	db, err := openCheckpointReadDB(ctx, rootDir)
	if err != nil || db == nil {
		return nil, err
	}
	defer db.Close()

	var findings []pdd_doctor.Finding
	add := func(path, detail string) {
		findings = append(findings, pdd_doctor.Finding{
			Rule: pdd_doctor.R9, Path: path, Suggestion: pdd_doctor.SuggestionReviewManually, Detail: detail,
		})
	}

	columns := map[string]bool{}
	columnRows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('delegation_jobs')`)
	if err != nil {
		return nil, err
	}
	for columnRows.Next() {
		var name string
		if err := columnRows.Scan(&name); err != nil {
			_ = columnRows.Close()
			return nil, err
		}
		columns[name] = true
	}
	if err := columnRows.Close(); err != nil {
		return nil, err
	}
	if err := columnRows.Err(); err != nil {
		return nil, err
	}
	nullable := func(name string) string {
		if columns[name] {
			return "NULLIF(" + name + ", '')"
		}
		return "NULL"
	}
	answerColumns := columns["answer_command_id"] && columns["answered_by"] && columns["answered_at"]

	rows, err := db.QueryContext(ctx, `
SELECT id, state, COALESCE(question, ''), COALESCE(step_id, ''), COALESCE(user_answer, ''), COALESCE(question_details, ''),
       `+nullable("checkpoint_id")+`, `+nullable("answer_command_id")+`, `+nullable("answered_by")+`, `+nullable("answered_at")+`
FROM delegation_jobs ORDER BY seq;`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, state, question, step, userAnswer, details string
		var checkpoint, command, answeredBy, answeredAt sql.NullString
		if err := rows.Scan(&id, &state, &question, &step, &userAnswer, &details, &checkpoint, &command, &answeredBy, &answeredAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		path := "sqlite:delegation_jobs/" + id

		if state == string(project.DelegateJobNeedsInput) && !strings.HasPrefix(question, project.ChildDelegationPrefix) {
			switch {
			case question == "":
				add(path, "paused checkpoint has no question; its identity cannot be derived")
			case columns["checkpoint_id"] && checkpoint.String == "":
				add(path, "paused checkpoint has no checkpoint_id; the next answer derives it from the current question, so a replaced question cannot be detected")
			case columns["checkpoint_id"]:
				identity, err := checkpointIdentity(id, step, question, details)
				switch {
				case err != nil:
					add(path, fmt.Sprintf("paused checkpoint question is unreadable: %v", err))
				case identity != checkpoint.String:
					add(path, fmt.Sprintf("paused checkpoint records %s but its question and step derive %s; the row was edited outside the answer path", checkpoint.String, identity))
				}
			}
			if userAnswer != "" {
				add(path, "paused checkpoint still carries an answer; a pause clears it")
			}
		}
		if answerColumns {
			switch {
			case command.String != "" && (answeredBy.String == "" || answeredAt.String == ""):
				add(path, fmt.Sprintf("answer command %s lacks its attribution (answered_by and answered_at)", command.String))
			case command.String == "" && (answeredBy.String != "" || answeredAt.String != ""):
				add(path, "answer attribution exists without an answer command id")
			}
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// The journal is the audit of an answer: its actor and command must agree
	// with the row they mutated. Only the latest answer per job counts, because
	// the row keeps only the latest checkpoint.
	// A malformed detail reads as empty instead of failing the whole report.
	field := func(key string) string {
		return `COALESCE(json_extract(CASE WHEN json_valid(e.detail) THEN e.detail END, '$.` + key + `'), '')`
	}
	eventRows, err := db.QueryContext(ctx, `
SELECT e.job_id, COALESCE(e.actor, ''), `+field("command_id")+`, `+field("checkpoint_id")+`,
       COALESCE(`+nullable("answer_command_id")+`, ''), COALESCE(`+nullable("checkpoint_id")+`, '')
FROM delegation_group_events e
JOIN (SELECT job_id, MAX(cursor) AS cursor FROM delegation_group_events
      WHERE cause_code = 'human_answer' AND job_id IS NOT NULL GROUP BY job_id) latest
  ON latest.cursor = e.cursor
JOIN delegation_jobs j ON j.id = e.job_id;`)
	if err != nil {
		return nil, err
	}
	for eventRows.Next() {
		var jobID, actor, command, checkpoint, rowCommand, rowCheckpoint string
		if err := eventRows.Scan(&jobID, &actor, &command, &checkpoint, &rowCommand, &rowCheckpoint); err != nil {
			_ = eventRows.Close()
			return nil, err
		}
		path := "sqlite:delegation_jobs/" + jobID
		if actor != project.JobEventActorHuman {
			add(path, fmt.Sprintf("human_answer event was written by actor %q, want %q", actor, project.JobEventActorHuman))
		}
		switch {
		case rowCommand == "" || command == "":
		case command != rowCommand:
			add(path, fmt.Sprintf("latest answer event records command %s but the job records %s", command, rowCommand))
		case checkpoint != "" && rowCheckpoint != "" && checkpoint != rowCheckpoint:
			add(path, fmt.Sprintf("latest answer event names checkpoint %s but the job records %s", checkpoint, rowCheckpoint))
		}
	}
	if err := eventRows.Close(); err != nil {
		return nil, err
	}
	if err := eventRows.Err(); err != nil {
		return nil, err
	}
	return findings, nil
}

// checkpointIdentity derives the pause key as the answer path does: the
// canonical hash of the typed question, or of the plain question without details.
func checkpointIdentity(jobID, stepID, question, details string) (string, error) {
	typed := sdomain.InputQuestion{Question: question}
	if strings.TrimSpace(details) != "" {
		if err := json.Unmarshal([]byte(details), &typed); err != nil {
			return "", err
		}
	}
	identity, err := project.NewInputCheckpointIdentity(jobID, stepID, typed)
	if err != nil {
		return "", err
	}
	return identity.CheckpointID(), nil
}
