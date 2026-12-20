package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/knowledge"
	"github.com/yan2005dris-afk/pandorx/internal/memory"
)

// stubCommunityStore is an in-memory gotcha cache for the command test.
type stubCommunityStore struct {
	findings map[string]knowledge.CommunityFinding
}

func (s *stubCommunityStore) GetFinding(_ context.Context, query string) (*knowledge.CommunityFinding, error) {
	if f, ok := s.findings[memory.NormalizeKnowledgeQuery(query)]; ok {
		copy := f
		return &copy, nil
	}
	return nil, nil
}

func (s *stubCommunityStore) PutFinding(_ context.Context, f knowledge.CommunityFinding) error {
	if s.findings == nil {
		s.findings = map[string]knowledge.CommunityFinding{}
	}
	s.findings[memory.NormalizeKnowledgeQuery(f.Query)] = f
	return nil
}

// withStubTiered swaps the command's service builder for a local-only
// cascade and restores it after the test: no network, no real database.
func withStubTiered(t *testing.T, store knowledge.CommunityStore) {
	t.Helper()
	original := buildTieredServices
	buildTieredServices = func(string) (*knowledge.TieredService, knowledge.FreeSearcher, func() error, error) {
		return knowledge.NewTieredService(nil, store, nil), nil, func() error { return nil }, nil
	}
	t.Cleanup(func() { buildTieredServices = original })
}

func executeSearchKnowledge(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newSearchKnowledgeCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	cmd.SilenceUsage = true
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// TestSearchKnowledgePrintsTheSourceLabel pins the S4 output contract:
// the origin of the answer is visible as [LOCAL CACHE] / [CONTEXT7] /
// [COMMUNITY: ...].
func TestSearchKnowledgePrintsTheSourceLabel(t *testing.T) {
	query := "panic while writing to bbolt"
	withStubTiered(t, &stubCommunityStore{findings: map[string]knowledge.CommunityFinding{
		memory.NormalizeKnowledgeQuery(query): {
			Query:     query,
			Title:     "bbolt writer panic",
			Solution:  "serialize writers",
			SourceURL: "https://stackoverflow.com/questions/1",
			Community: "StackOverflow",
			Score:     42,
		},
	}})

	stdout, stderr, err := executeSearchKnowledge(t, query)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.HasPrefix(stdout, "[LOCAL CACHE]\n") {
		t.Fatalf("stdout = %q, want the [LOCAL CACHE] label first", stdout)
	}
	if !strings.Contains(stdout, "serialize writers") {
		t.Fatalf("stdout = %q, want the cached solution", stdout)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty on a clean hit", stderr)
	}
}

// TestSearchKnowledgeOfflinePrintsNone pins acceptance criterion 4 at the
// CLI: no answer and no network degrade to [NONE], never a panic.
func TestSearchKnowledgeOfflinePrintsNone(t *testing.T) {
	withStubTiered(t, &stubCommunityStore{})

	stdout, _, err := executeSearchKnowledge(t, "how to use cobra subcommands")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.HasPrefix(stdout, "[NONE]\n") {
		t.Fatalf("stdout = %q, want the [NONE] label", stdout)
	}
}

// TestSearchKnowledgeRequiresExactlyOneQuery pins the argument contract of
// `pandorx search-knowledge "<query>"`.
func TestSearchKnowledgeRequiresExactlyOneQuery(t *testing.T) {
	withStubTiered(t, &stubCommunityStore{})
	if _, _, err := executeSearchKnowledge(t); err == nil {
		t.Fatal("expected an error with no query")
	}
	if _, _, err := executeSearchKnowledge(t, "a", "b"); err == nil {
		t.Fatal("expected an error with two queries")
	}
}

// TestSearchKnowledgeForceWebFlagPinsTheFlag pins --force-web as a real,
// parseable flag of the command.
func TestSearchKnowledgeForceWebFlagPinsTheFlag(t *testing.T) {
	cmd := newSearchKnowledgeCmd()
	flag := cmd.Flags().Lookup("force-web")
	if flag == nil {
		t.Fatal("--force-web flag missing")
	}
	if flag.DefValue != "false" {
		t.Fatalf("--force-web default = %q, want false", flag.DefValue)
	}
}
