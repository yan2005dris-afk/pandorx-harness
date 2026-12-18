package delegate

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

type decisionAuth struct{ decision governance.DelegationDecision }

func (a decisionAuth) DelegationAllowed(context.Context) (bool, error) {
	return a.decision.Allowed, nil
}
func (a decisionAuth) Decision() (governance.DelegationDecision, error) { return a.decision, nil }

type listingLedger struct {
	refinement.Ledger
	approvals []pdddomain.Approval
}

func (l listingLedger) List(context.Context, string, pdddomain.ApprovalState) ([]pdddomain.Approval, error) {
	return l.approvals, nil
}

type memoryJobs struct {
	JobStore
	mu   sync.Mutex
	jobs map[string]*project.DelegateJob
}

func newMemoryJobs() *memoryJobs { return &memoryJobs{jobs: map[string]*project.DelegateJob{}} }

func (m *memoryJobs) Enqueue(_ context.Context, job *project.DelegateJob) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if stored, ok := m.jobs[job.IdempotencyKey]; ok {
		*job = *stored
		return nil
	}
	copied := *job
	m.jobs[job.IdempotencyKey] = &copied
	return nil
}

func (m *memoryJobs) Get(_ context.Context, id string) (*project.DelegateJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, job := range m.jobs {
		if job.ID == id {
			copied := *job
			return &copied, nil
		}
	}
	return nil, delegate_jobs.ErrNotFound
}

func appliedApproval(id string, revision int64) pdddomain.Approval {
	return pdddomain.Approval{ID: id, Decision: pdddomain.DecisionApprove, State: pdddomain.ApprovalApplied, TaskRevision: revision}
}

func frozenTask(revision int64, status string) pdddomain.FrozenTask {
	return pdddomain.FrozenTask{Slug: "task-a", Representation: pdddomain.RepresentationMarkdown, Revision: revision, Status: status, PlanHash: "sha256:plan-a"}
}

func frozenRunConfig() orchdomain.FrozenConfig {
	return orchdomain.FrozenConfig{Role: "implementer", Provider: "mock", Model: "a-model", BaseBranch: "develop", RequireReviewApproval: true}
}

func queuedJob(id string) *project.DelegateJob {
	return &project.DelegateJob{ID: id, Role: "implementer", Provider: "mock", Model: "a-model", Task: "do it", TicketID: "task-a", State: string(project.DelegateJobQueued)}
}

func allowingAuth() decisionAuth {
	return decisionAuth{decision: governance.DelegationDecision{Allowed: true, Scope: governance.ScopeProject, Source: "project policy", Reason: "allowed"}}
}

func openRunRepo(t *testing.T, path string) *projectsqlite.ExecutionRunRepositorySQLite {
	t.Helper()
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return projectsqlite.NewExecutionRunRepositorySQLite(db.DB)
}

func TestAuthorizeRunRequiresAnApprovedRevision(t *testing.T) {
	tests := []struct {
		name          string
		approvals     []pdddomain.Approval
		frozen        pdddomain.FrozenTask
		authorization decisionAuth
		delegatedRole bool
		wantBasis     project.AuthorizationBasis
		wantErr       error
	}{
		{name: "approved revision", approvals: []pdddomain.Approval{appliedApproval("ap_1", 3)}, frozen: frozenTask(3, "progress"), authorization: allowingAuth(), wantBasis: project.AuthorizationBasisApproval},
		{name: "approval of another revision", approvals: []pdddomain.Approval{appliedApproval("ap_1", 2)}, frozen: frozenTask(3, "progress"), authorization: allowingAuth(), wantErr: ErrRunApprovalRevision},
		{name: "not approved", frozen: frozenTask(3, "plan"), authorization: allowingAuth(), wantErr: ErrRunNotApproved},
		{name: "legacy progress", frozen: frozenTask(3, "progress"), authorization: allowingAuth(), wantBasis: project.AuthorizationBasisLegacyTaskStatus},
		{name: "policy denied", approvals: []pdddomain.Approval{appliedApproval("ap_1", 3)}, frozen: frozenTask(3, "progress"), authorization: decisionAuth{decision: governance.DelegationDecision{Allowed: false, Reason: "denied"}}, wantErr: ErrRunNotAuthorized},
		{name: "delegated role", delegatedRole: true, wantErr: ErrRunDelegatedRole},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.delegatedRole {
				t.Setenv("PANDORX_DELEGATED_ROLE", "implementer")
			}
			jobs := newMemoryJobs()
			cfg := Config{
				Runs: openRunRepo(t, filepath.Join(t.TempDir(), "runs.db")), Jobs: jobs,
				Approvals: listingLedger{approvals: test.approvals}, Authorization: test.authorization,
			}
			run, job, err := AuthorizeRun(t.Context(), cfg, RunAuthorization{Frozen: test.frozen, Config: frozenRunConfig(), Job: queuedJob("job-1")})
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("AuthorizeRun() error = %v, want %v", err, test.wantErr)
			}
			if test.wantErr != nil {
				if len(jobs.jobs) != 0 {
					t.Fatalf("a refused authorization enqueued %d jobs", len(jobs.jobs))
				}
				return
			}
			if run.Authorization.Basis != test.wantBasis {
				t.Fatalf("basis = %q, want %q", run.Authorization.Basis, test.wantBasis)
			}
			if run.State != project.RunStateDispatched || run.References.JobID != job.ID || job.IdempotencyKey != "run:"+run.ID {
				t.Fatalf("run = %+v job = %+v, want one dispatched run bound to its job", run, job)
			}
		})
	}
}

func TestAuthorizeRunIsIdempotent(t *testing.T) {
	jobs := newMemoryJobs()
	cfg := Config{
		Runs: openRunRepo(t, filepath.Join(t.TempDir(), "runs.db")), Jobs: jobs,
		Approvals: listingLedger{approvals: []pdddomain.Approval{appliedApproval("ap_1", 3)}}, Authorization: allowingAuth(),
	}
	auth := RunAuthorization{Frozen: frozenTask(3, "progress"), Config: frozenRunConfig(), Job: queuedJob("job-1")}
	first, firstJob, err := AuthorizeRun(t.Context(), cfg, auth)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, secondJob, err := AuthorizeRun(t.Context(), cfg, RunAuthorization{Frozen: auth.Frozen, Config: auth.Config, Job: queuedJob("job-2")})
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if first.ID != second.ID || firstJob.ID != secondJob.ID || len(jobs.jobs) != 1 {
		t.Fatalf("retry duplicated the dispatch: runs %s/%s jobs %s/%s stored %d",
			first.ID, second.ID, firstJob.ID, secondJob.ID, len(jobs.jobs))
	}
}

func TestAuthorizeRunTwoConnectionsDispatchOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.db")
	jobs := newMemoryJobs()
	ledger := listingLedger{approvals: []pdddomain.Approval{appliedApproval("ap_1", 3)}}
	type result struct {
		run project.ExecutionRun
		job *project.DelegateJob
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		cfg := Config{Runs: openRunRepo(t, path), Jobs: jobs, Approvals: ledger, Authorization: allowingAuth()}
		jobID := "job-" + string(rune('1'+i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			run, job, err := AuthorizeRun(t.Context(), cfg, RunAuthorization{Frozen: frozenTask(3, "progress"), Config: frozenRunConfig(), Job: queuedJob(jobID)})
			results <- result{run: run, job: job, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	var first result
	for got := range results {
		if got.err != nil {
			t.Fatalf("concurrent AuthorizeRun: %v", got.err)
		}
		if first.run.ID == "" {
			first = got
			continue
		}
		if got.run.ID != first.run.ID || got.job.ID != first.job.ID {
			t.Fatalf("two dispatches: %s/%s and %s/%s", first.run.ID, first.job.ID, got.run.ID, got.job.ID)
		}
	}
	if len(jobs.jobs) != 1 || first.run.State != project.RunStateDispatched {
		t.Fatalf("stored %d jobs for run %+v, want one dispatched", len(jobs.jobs), first.run)
	}
	if bound, ok := jobs.jobs["run:"+first.run.ID]; !ok || bound.ID != first.job.ID {
		t.Fatalf("the run key holds %+v, want job %s", bound, first.job.ID)
	}
}
