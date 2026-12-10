package apply_skills

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestSyncRejectsSymlinkedCanonicalParent(t *testing.T) {
	home, id := t.TempDir(), "pandorx:delegate"
	old := []byte("---\nname: pandorx:delegate\ndescription: legacy\n---\n\n# Legacy\n")
	outside := filepath.Join(home, "outside")
	canonical := writeLegacyCanonical(t, outside, id, old)
	if err := os.Symlink(filepath.Join(outside, ".agents"), filepath.Join(home, ".agents")); err != nil {
		t.Fatal(err)
	}
	fm := &fakeManifest{manifest: pandorxManifest([]agents.AgentID{agents.AgentClaude}, []string{id})}
	report, err := pandorxSyncService(home, fm, []governance.Skill{builtinPandorxSkill(id)}).Sync(context.Background(), Request{})
	if err != nil || len(report.Skipped) == 0 {
		t.Fatalf("sync = %+v, err %v; want unsafe-path conflict", report, err)
	}
	if got, err := os.ReadFile(canonical); err != nil || string(got) != string(old) {
		t.Errorf("outside canonical = %q, err %v; want unchanged", got, err)
	}
}
