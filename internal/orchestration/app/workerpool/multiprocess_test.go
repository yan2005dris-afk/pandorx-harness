package workerpool

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

const multiprocessWorkerEnv = "PANDORX_MULTIPROCESS_WORKER"

func TestMultiprocessAdmissionAcrossProcesses(t *testing.T) {
	const jobCount = 8
	ids := []string{"process-a", "process-b"}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	c := newMultiprocessCoordinator(ids)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(c)
	server.Listener = listener
	server.Start()
	dbPath := filepath.Join(t.TempDir(), "shared.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		cancel()
		server.Close()
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	workers := make([]*multiprocessChild, 0, len(ids))
	t.Cleanup(func() {
		c.startWorkers()
		c.releaseRunners()
		cancel()
		for _, w := range workers {
			<-w.done
		}
		server.Close()
		_ = db.Close()
	})
	for i := range jobCount {
		job := &project.DelegateJob{ID: fmt.Sprintf("multiprocess-job-%02d", i), Role: "implementer", Task: "multiprocess test", State: string(project.DelegateJobQueued)}
		if err := repo.Enqueue(ctx, job); err != nil {
			t.Fatalf("enqueue %s: %v", job.ID, err)
		}
	}
	for _, id := range ids {
		w := &multiprocessChild{id: id, cmd: exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMultiprocessAdmissionWorkerProcess$"), done: make(chan struct{})}
		w.cmd.Env = append(os.Environ(), multiprocessWorkerEnv+"=1", "PANDORX_MULTIPROCESS_DB="+dbPath, "PANDORX_MULTIPROCESS_ENDPOINT="+server.URL, "PANDORX_MULTIPROCESS_ID="+id)
		workers = append(workers, w)
		go func(child *multiprocessChild) {
			child.output, child.waitErr = child.cmd.CombinedOutput()
			close(child.done)
			c.signal()
		}(w)
	}
	waitForMultiprocessState(t, ctx, c, workers, c.allReady)
	c.startWorkers()
	waitForMultiprocessState(t, ctx, c, workers, c.bothPoolsAtCapacity)
	c.releaseRunners()
	for _, w := range workers {
		select {
		case <-w.done:
			if w.waitErr != nil {
				t.Fatalf("child %s: %v\n%s", w.id, w.waitErr, w.output)
			}
		case <-ctx.Done():
			t.Fatalf("child %s timed out: %v\n%s", w.id, ctx.Err(), w.output)
		}
	}
	maxTotal, maxClaim, maxByProcess, claims, processByJob, results := c.snapshot()
	if maxTotal != 4 || len(claims) != jobCount {
		t.Fatalf("aggregate max=%d unique jobs=%d, want 4 and %d", maxTotal, len(claims), jobCount)
	}
	for _, id := range ids {
		if maxByProcess[id] != 2 || results[id].calls == 0 {
			t.Errorf("process %s max/calls=%d/%d, want 2/nonzero", id, maxByProcess[id], results[id].calls)
		}
		r := results[id]
		t.Logf("process=%s claim_calls=%d claim_total=%s claim_max=%s", id, r.calls, r.total, r.max)
	}
	jobs, err := repo.List(ctx)
	if err != nil || len(jobs) != jobCount {
		t.Fatalf("list shared jobs: got %d, err=%v", len(jobs), err)
	}
	for _, job := range jobs {
		if claims[job.ID] != 1 || job.State != string(project.DelegateJobRunning) || job.LeaseGeneration != 1 || !strings.HasPrefix(job.ClaimedBy, processByJob[job.ID]+"-worker-") {
			t.Errorf("job %s: runners=%d state=%s generation=%d claimed_by=%s process=%s", job.ID, claims[job.ID], job.State, job.LeaseGeneration, job.ClaimedBy, processByJob[job.ID])
		}
	}
	t.Logf("aggregate_runner_max=%d per_process_runner_max=%v unique_jobs=%d max_claim_observed=%s both_processes_exited=true", maxTotal, maxByProcess, len(claims), maxClaim)
}

func TestMultiprocessAdmissionWorkerProcess(t *testing.T) {
	if os.Getenv(multiprocessWorkerEnv) != "1" {
		return
	}
	id := os.Getenv("PANDORX_MULTIPROCESS_ID")
	ctx := context.Background()
	db, err := platsqlite.Open(os.Getenv("PANDORX_MULTIPROCESS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	measured := &measuredClaimer{inner: repo}
	client, endpoint := &http.Client{}, os.Getenv("PANDORX_MULTIPROCESS_ENDPOINT")
	if err := postMultiprocess(ctx, client, endpoint, "/ready", id, url.Values{}); err != nil {
		t.Fatal(err)
	}
	runner := RunnerFunc(func(ctx context.Context, job *project.DelegateJob, _ time.Duration) error {
		return postMultiprocess(ctx, client, endpoint, "/run", id, url.Values{"job": {job.ID}})
	})
	pool := New(Config{Concurrency: 2, LeaseTTL: time.Hour, WorkerID: func(n int) string { return fmt.Sprintf("%s-worker-%d", id, n) }}, measured, &testAdmission{}, runner, Observer{})
	err = pool.Drain(ctx)
	calls, total, max := measured.snapshot()
	if postErr := postMultiprocess(ctx, client, endpoint, "/done", id, url.Values{"stats": {fmt.Sprintf("%d,%d,%d", calls, total, max)}}); postErr != nil {
		t.Fatal(postErr)
	}
	if err != nil {
		t.Fatal(err)
	}
}

type multiprocessResult struct {
	calls      int
	total, max time.Duration
}
type multiprocessChild struct {
	id      string
	cmd     *exec.Cmd
	output  []byte
	done    chan struct{}
	waitErr error
}
type multiprocessCoordinator struct {
	mu                   sync.Mutex
	expected, ready      map[string]bool
	active, maxByProcess map[string]int
	maxTotal             int
	maxClaim             time.Duration
	claims               map[string]int
	processByJob         map[string]string
	results              map[string]multiprocessResult
	changed              chan struct{}
	startGate, runGate   chan struct{}
	startOnce, runOnce   sync.Once
}

func newMultiprocessCoordinator(ids []string) *multiprocessCoordinator {
	return &multiprocessCoordinator{expected: map[string]bool{ids[0]: true, ids[1]: true}, ready: map[string]bool{}, active: map[string]int{}, maxByProcess: map[string]int{}, claims: map[string]int{}, processByJob: map[string]string{}, results: map[string]multiprocessResult{}, changed: make(chan struct{}, 1), startGate: make(chan struct{}), runGate: make(chan struct{})}
}
func (c *multiprocessCoordinator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q, id := r.URL.Query(), r.URL.Query().Get("process")
	c.mu.Lock()
	if !c.expected[id] {
		c.reject(w, "unexpected process")
		return
	}
	var gate chan struct{}
	switch r.URL.Path {
	case "/ready":
		c.ready[id], gate = true, c.startGate
	case "/run":
		job := q.Get("job")
		if job == "" {
			c.reject(w, "missing job id")
			return
		}
		c.claims[job]++
		c.processByJob[job] = id
		c.active[id]++
		if c.active[id] > c.maxByProcess[id] {
			c.maxByProcess[id] = c.active[id]
		}
		var total int
		for _, n := range c.active {
			total += n
		}
		if total > c.maxTotal {
			c.maxTotal = total
		}
		gate = c.runGate
	case "/done":
		var result multiprocessResult
		if n, err := fmt.Sscanf(q.Get("stats"), "%d,%d,%d", &result.calls, &result.total, &result.max); err != nil || n != 3 {
			c.reject(w, "invalid child result")
			return
		}
		c.results[id] = result
		if result.max > c.maxClaim {
			c.maxClaim = result.max
		}
	default:
		c.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	c.mu.Unlock()
	c.signal()
	if r.URL.Path == "/run" {
		defer c.finish(id)
	}
	if gate == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	select {
	case <-gate:
		w.WriteHeader(http.StatusNoContent)
	case <-r.Context().Done():
	}
}
func (c *multiprocessCoordinator) reject(w http.ResponseWriter, message string) {
	c.mu.Unlock()
	http.Error(w, message, http.StatusBadRequest)
}

func (c *multiprocessCoordinator) finish(id string) {
	c.mu.Lock()
	c.active[id]--
	c.mu.Unlock()
	c.signal()
}

func (c *multiprocessCoordinator) signal() {
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

func (c *multiprocessCoordinator) startWorkers()   { c.startOnce.Do(func() { close(c.startGate) }) }
func (c *multiprocessCoordinator) releaseRunners() { c.runOnce.Do(func() { close(c.runGate) }) }
func (c *multiprocessCoordinator) allReady() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.ready) == len(c.expected)
}
func (c *multiprocessCoordinator) bothPoolsAtCapacity() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maxTotal >= 4 && c.active["process-a"] == 2 && c.active["process-b"] == 2
}
func (c *multiprocessCoordinator) snapshot() (int, time.Duration, map[string]int, map[string]int, map[string]string, map[string]multiprocessResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maxTotal, c.maxClaim, maps.Clone(c.maxByProcess), maps.Clone(c.claims), maps.Clone(c.processByJob), maps.Clone(c.results)
}

func waitForMultiprocessState(t *testing.T, ctx context.Context, c *multiprocessCoordinator, workers []*multiprocessChild, ready func() bool) {
	t.Helper()
	for !ready() {
		select {
		case <-c.changed:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for process synchronization: %v", ctx.Err())
		}
		for _, w := range workers {
			select {
			case <-w.done:
				if !ready() {
					t.Fatalf("child %s exited early: %v\n%s", w.id, w.waitErr, w.output)
				}
			default:
			}
		}
	}
}

func postMultiprocess(ctx context.Context, client *http.Client, endpoint, path, id string, values url.Values) error {
	values.Set("process", id)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+path+"?"+values.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("loopback endpoint returned %s", resp.Status)
	}
	return nil
}

type measuredClaimer struct {
	inner      Claimer
	mu         sync.Mutex
	calls      int
	total, max time.Duration
}

func (c *measuredClaimer) Claim(ctx context.Context, workerID string, ttl time.Duration) (*project.DelegateJob, error) {
	start := time.Now()
	job, err := c.inner.Claim(ctx, workerID, ttl)
	d := time.Since(start)
	c.mu.Lock()
	c.calls++
	c.total += d
	c.max = max(c.max, d)
	c.mu.Unlock()
	return job, err
}

func (c *measuredClaimer) snapshot() (int, time.Duration, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls, c.total, c.max
}
