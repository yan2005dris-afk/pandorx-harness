package memory_test

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

func TestConcurrentHandoffCommitsOneEntryAndCursor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.db")
	const contenders = 4
	repos := make([]*memory.ProjectRepositorySQLite, contenders)
	for i := range repos {
		db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		repos[i] = memory.NewProjectRepositorySQLite(db)
	}
	source, err := repos[0].AppendWorkEntry(t.Context(), &memory.WorkLogEntry{ID: "task", Kind: memory.WorkKindTask, Title: "Task", Status: memory.WorkStatusOpen})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	won := make(chan bool, contenders)
	for _, repo := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			claimed, err := repo.ClaimHandoff(t.Context(), &memory.WorkLogEntry{ID: memory.NewWorkLogEntryID(), Kind: memory.WorkKindHandoff, Title: "Claim", Status: memory.WorkStatusInProgress, DependsOn: []string{source.ID}})
			if err != nil {
				t.Error(err)
			}
			won <- claimed
		}()
	}
	close(start)
	wg.Wait()
	close(won)
	count := 0
	for ok := range won {
		if ok {
			count++
		}
	}
	state, err := repos[0].GetState(t.Context())
	if err != nil || count != 1 || state == nil || state.LastWorkSeq != source.Seq+1 {
		t.Fatalf("claims=%d state=%+v err=%v", count, state, err)
	}
}

func TestHandoffRollsBackWhenCursorWriteFails(t *testing.T) {
	repo := newTestProjectRepo(t)
	ctx := t.Context()
	if _, err := repo.DB().ExecContext(ctx, `CREATE TRIGGER reject_cursor BEFORE INSERT ON project_state
		BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	entry := &memory.WorkLogEntry{ID: "claim", Kind: memory.WorkKindHandoff, Title: "Claim", Status: memory.WorkStatusInProgress, DependsOn: []string{"task"}}
	if claimed, err := repo.ClaimHandoff(ctx, entry); err == nil || claimed {
		t.Fatalf("claimed=%t err=%v", claimed, err)
	}
	entries, err := repo.LatestWorkEntries(ctx, memory.WorkKindHandoff, 0)
	if err != nil || len(entries) != 0 {
		t.Fatalf("entries=%v err=%v", entries, err)
	}
}
