package sqlite_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

const humanQuestion = `PANDORX_NEEDS_INPUT {"question":"Which storage?","options":[{"label":"SQLite"},{"label":"Postgres","recommended":true}]}`

func createHumanInputCheckpoint(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id string) *project.DelegateJob {
	t.Helper()
	ctx := t.Context()
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Provider: "mock", Model: "test", Task: "work"}); err != nil {
		t.Fatalf("enqueue job: %v", err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatalf("claim job: %v", err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), humanQuestion, "lineage-1", "step-1"); err != nil {
		t.Fatalf("pause job: %v", err)
	}
	job, err := repo.Get(ctx, id)
	if err != nil {
		t.Fatalf("get paused job: %v", err)
	}
	if job.State != string(project.DelegateJobNeedsInput) || !job.HasInputCheckpoint {
		t.Fatalf("paused job = %+v, want needs_input with typed details", job)
	}
	return job
}

func answerDetail(t *testing.T, job *project.DelegateJob, answer string, surface project.AnswerSurface) project.CheckpointAnswerDetail {
	t.Helper()
	identity, err := project.InputCheckpointIdentityOf(*job)
	if err != nil {
		t.Fatalf("derive checkpoint identity: %v", err)
	}
	return project.NewCheckpointAnswerDetail(identity, answer, "tester", surface, time.Now())
}

func snapshotCheckpoint(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id string) (*project.DelegateJob, []project.DelegateJobEvent) {
	t.Helper()
	job, err := repo.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	events, err := repo.ListJobEvents(t.Context(), id, 0, 100)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	return job, events
}

func assertAnswerRejected(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, job *project.DelegateJob, answer string, detail project.CheckpointAnswerDetail, want error) {
	t.Helper()
	before, beforeEvents := snapshotCheckpoint(t, repo, job.ID)
	if err := repo.AnswerInputCheckpoint(t.Context(), job, answer, detail); err == nil || want != nil && !errors.Is(err, want) {
		t.Fatalf("answer = %v, want %v", err, want)
	}
	after, afterEvents := snapshotCheckpoint(t, repo, job.ID)
	if !reflect.DeepEqual(after, before) || !reflect.DeepEqual(afterEvents, beforeEvents) {
		t.Fatalf("rejected answer changed the job or its events:\nbefore: %+v %+v\nafter:  %+v %+v", before, beforeEvents, after, afterEvents)
	}
}

func TestAnswerInputCheckpointRecordsHumanActorAndDigest(t *testing.T) {
	_, repo := openChildDecisionTestRepo(t)
	job := createHumanInputCheckpoint(t, repo, "answer-human")
	const answer = `["SQLite"]`
	detail := answerDetail(t, job, answer, project.AnswerSurfaceCLI)
	if err := repo.AnswerInputCheckpoint(t.Context(), job, answer, detail); err != nil {
		t.Fatalf("answer checkpoint: %v", err)
	}
	after, events := snapshotCheckpoint(t, repo, job.ID)
	if after.State != string(project.DelegateJobQueued) || after.UserAnswer != answer || after.QueuedAt.IsZero() || after.ClaimedBy != "" || !after.LeaseExpiresAt.IsZero() {
		t.Fatalf("answered job = %+v, want queued with the answer and no lease", after)
	}
	event := events[len(events)-1]
	if event.FromState != string(project.DelegateJobNeedsInput) || event.State != string(project.DelegateJobQueued) ||
		event.Actor != project.JobEventActorHuman || event.CauseCode != project.JobEventCauseHumanAnswer {
		t.Fatalf("answer event = %+v, want human/human_answer", event)
	}
	if event.Detail != detail.JSON() {
		t.Fatalf("event detail = %s, want %s", event.Detail, detail.JSON())
	}
	for _, want := range []string{`"answered_by":"tester"`, `"surface":"cli"`, `"checkpoint_id":"` + detail.CheckpointID + `"`} {
		if !strings.Contains(event.Detail, want) {
			t.Fatalf("event detail %s misses %s", event.Detail, want)
		}
	}
	if strings.Contains(event.Detail, "SQLite") {
		t.Fatalf("event detail copied the answer text: %s", event.Detail)
	}
}

func TestAnswerInputCheckpointRejectsReplacedPauseWithoutMutation(t *testing.T) {
	db, repo := openChildDecisionTestRepo(t)
	job := createHumanInputCheckpoint(t, repo, "answer-obsolete")
	detail := answerDetail(t, job, "SQLite", project.AnswerSurfaceStdio)
	for _, tc := range []struct{ stepID, question, details string }{
		{"step-1", "Which queue?", `{"question":"Which queue?","options":[{"label":"SQS"}]}`},
		{"step-2", "Which storage?", `{"question":"Which storage?","options":[{"label":"SQLite"},{"label":"Postgres","recommended":true}]}`},
	} {
		if _, err := db.DB.ExecContext(t.Context(), `UPDATE delegation_jobs SET step_id = ?, question = ?, question_details = ? WHERE id = ?`,
			tc.stepID, tc.question, tc.details, job.ID); err != nil {
			t.Fatalf("replace pause: %v", err)
		}
		assertAnswerRejected(t, repo, job, "SQLite", detail, delegate_jobs.ErrCheckpointObsolete)
	}
}

func TestAnswerInputCheckpointRollsBackWhenEventAppendFails(t *testing.T) {
	db, repo := openChildDecisionTestRepo(t)
	job := createHumanInputCheckpoint(t, repo, "answer-event-failure")
	detail := answerDetail(t, job, "SQLite", project.AnswerSurfaceBroker)
	if _, err := db.DB.ExecContext(t.Context(), `CREATE TRIGGER reject_human_answer_event
		BEFORE INSERT ON delegation_group_events WHEN NEW.cause_code = 'human_answer'
		BEGIN SELECT RAISE(ABORT, 'injected human answer append failure'); END`); err != nil {
		t.Fatalf("install event failure trigger: %v", err)
	}
	assertAnswerRejected(t, repo, job, "SQLite", detail, nil)
}

func TestAnswerInputCheckpointSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "answer-restart.db")
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	job := createHumanInputCheckpoint(t, repo, "answer-restart")
	const answer = `["Postgres"]`
	if err := repo.AnswerInputCheckpoint(t.Context(), job, answer, answerDetail(t, job, answer, project.AnswerSurfaceTool)); err != nil {
		t.Fatalf("answer checkpoint: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}
	reopened, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("reopen database: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	repo = projectsqlite.NewDelegateJobRepositorySQLite(reopened.DB)
	after, events := snapshotCheckpoint(t, repo, job.ID)
	last := events[len(events)-1]
	if after.State != string(project.DelegateJobQueued) || after.UserAnswer != answer ||
		last.Actor != project.JobEventActorHuman || last.CauseCode != project.JobEventCauseHumanAnswer {
		t.Fatalf("after reopen job = %+v, last event = %+v", after, last)
	}
}
