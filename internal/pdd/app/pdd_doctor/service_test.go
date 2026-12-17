package pdd_doctor

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeReader is a hand-rolled fake implementation of the Reader port for tests.
type fakeReader struct {
	activeItems       []string
	planItems         []string
	progressItems     []string
	reviewItems       []string
	archiveItems      []string
	files             map[string][]byte
	mergedBranches    []string
	slugInCommits     map[string]bool
	renameCalls       [][2]string
	removeCalls       []string
	statusUpdates     [][2]string
	renameErr         error
	removeErr         error
	statusUpdateErr   error
	mergedBranchesErr error
}

func (f *fakeReader) ListActiveItems() ([]string, error) {
	return f.activeItems, nil
}

func (f *fakeReader) ListPlanItems() ([]string, error) {
	return f.planItems, nil
}

func (f *fakeReader) ListProgressItems() ([]string, error) {
	return f.progressItems, nil
}

func (f *fakeReader) ListReviewItems() ([]string, error) {
	return f.reviewItems, nil
}

func (f *fakeReader) ListArchiveItems() ([]string, error) {
	return f.archiveItems, nil
}

func (f *fakeReader) ReadFile(path string) ([]byte, error) {
	if content, ok := f.files[path]; ok {
		return content, nil
	}
	return nil, fmt.Errorf("file not found: %s", path)
}

func (f *fakeReader) MergedBranches() ([]string, error) {
	return f.mergedBranches, f.mergedBranchesErr
}

func (f *fakeReader) SlugInDevelopCommits(slug string) (bool, error) {
	return f.slugInCommits[slug], nil
}

func (f *fakeReader) FileMode(path string) (fs.FileMode, error) {
	return 0, nil
}

func (f *fakeReader) Rename(src, dst string) error {
	f.renameCalls = append(f.renameCalls, [2]string{src, dst})
	return f.renameErr
}

func (f *fakeReader) Remove(path string) error {
	f.removeCalls = append(f.removeCalls, path)
	return f.removeErr
}

func (f *fakeReader) UpdateStatus(path, status string) error {
	f.statusUpdates = append(f.statusUpdates, [2]string{path, status})
	return f.statusUpdateErr
}

func TestDoctorService_Run(t *testing.T) {
	tests := []struct {
		name        string
		reader      *fakeReader
		wantCount   int
		wantRules   []Rule
		wantAutoFix int
	}{
		{
			name:        "empty workspace returns no findings",
			reader:      &fakeReader{},
			wantCount:   0,
			wantRules:   nil,
			wantAutoFix: 0,
		},
		{
			name: "R1: branch merged into develop",
			reader: &fakeReader{
				activeItems:  []string{"pdd/active/feat-login.md"},
				archiveItems: nil,
				files: map[string][]byte{
					"pdd/active/feat-login.md": []byte("Branch: feat-login\n\n# Login feature\n"),
				},
				mergedBranches: []string{"feat-login"},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   1,
			wantRules:   []Rule{R1},
			wantAutoFix: 0,
		},
		{
			name: "R1: slug in develop commits",
			reader: &fakeReader{
				activeItems:  []string{"pdd/active/feat-api.md"},
				archiveItems: nil,
				files: map[string][]byte{
					"pdd/active/feat-api.md": []byte("# API feature\n"),
				},
				mergedBranches: []string{},
				slugInCommits:  map[string]bool{"feat-api": true},
			},
			wantCount:   1,
			wantRules:   []Rule{R1},
			wantAutoFix: 0,
		},
		{
			name: "R1: both branch merged and slug in commits",
			reader: &fakeReader{
				activeItems:  []string{"pdd/active/feat-auth.md"},
				archiveItems: nil,
				files: map[string][]byte{
					"pdd/active/feat-auth.md": []byte("Branch: feat-auth\n\n# Auth\n"),
				},
				mergedBranches: []string{"feat-auth"},
				slugInCommits:  map[string]bool{"feat-auth": true},
			},
			wantCount:   1,
			wantRules:   []Rule{R1},
			wantAutoFix: 0,
		},
		{
			name: "R2: duplicate slug in active and archive",
			reader: &fakeReader{
				activeItems:  []string{"pdd/active/feat-login.md"},
				archiveItems: []string{"pdd/archive/feat-login.md"},
				files: map[string][]byte{
					"pdd/active/feat-login.md":  []byte("# Login draft\n"),
					"pdd/archive/feat-login.md": []byte("status: done\n\n# Login final\n"),
				},
				mergedBranches: []string{},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   1,
			wantRules:   []Rule{R2},
			wantAutoFix: 1,
		},
		{
			name: "R3: status done in active",
			reader: &fakeReader{
				activeItems: []string{"pdd/active/feat-done.md"},
				files: map[string][]byte{
					"pdd/active/feat-done.md": []byte("status: done\n\n# Done feature\n"),
				},
				mergedBranches: []string{},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   1,
			wantRules:   []Rule{R3},
			wantAutoFix: 1,
		},
		{
			name: "R3: section 9 filled in active",
			reader: &fakeReader{
				activeItems: []string{"pdd/active/feat-complete.md"},
				files: map[string][]byte{
					"pdd/active/feat-complete.md": []byte("# Complete\n\n## 9. Veredicto y Cierre\n\nApproved and merged.\n"),
				},
				mergedBranches: []string{},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   1,
			wantRules:   []Rule{R3},
			wantAutoFix: 1,
		},
		{
			name: "R3: section 9 heading only (not filled) — no finding",
			reader: &fakeReader{
				activeItems: []string{"pdd/active/feat-pending.md"},
				files: map[string][]byte{
					"pdd/active/feat-pending.md": []byte("# Pending\n\n## 9. Veredicto y Cierre\n\n## 10. Notes\n"),
				},
				mergedBranches: []string{},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   0,
			wantRules:   nil,
			wantAutoFix: 0,
		},
		{
			name: "R4: noncanonical archive status is reported while missing Status is ignored",
			reader: &fakeReader{
				archiveItems: []string{
					"pdd/archive/legacy-closed.md",
					"pdd/archive/legacy-estado.md",
					"pdd/archive/legacy-none.md",
					"pdd/archive/modern-done.md",
				},
				files: map[string][]byte{
					"pdd/archive/legacy-closed.md": []byte("Status: Closed / Merged to `develop`\n\n# A\n"),
					"pdd/archive/legacy-estado.md": []byte("# B\n\n## 5. Estado\n\nhecho\n"),
					"pdd/archive/legacy-none.md":   []byte("# C\n"),
					"pdd/archive/modern-done.md":   []byte("status: done\n\n# D\n"),
				},
				mergedBranches: []string{},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   1,
			wantRules:   []Rule{R4},
			wantAutoFix: 1,
		},
		{
			name: "R3: template placeholder in section 9 is not a filled verdict",
			reader: &fakeReader{
				activeItems: []string{"pdd/active/feat-wip.md"},
				files: map[string][]byte{
					"pdd/active/feat-wip.md": []byte("status: in_progress\n\n## 9. Veredicto y Cierre\n*(A ser completada al concluir la revisión)*\n"),
				},
				mergedBranches: []string{},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   0,
			wantRules:   nil,
			wantAutoFix: 0,
		},
		{
			name: "combined: multiple rules fire on different items",
			reader: &fakeReader{
				activeItems:  []string{"pdd/active/feat-a.md", "pdd/active/feat-b.md", "pdd/active/feat-c.md"},
				archiveItems: []string{"pdd/archive/feat-b.md", "pdd/archive/feat-d.md"},
				files: map[string][]byte{
					"pdd/active/feat-a.md":  []byte("Branch: feat-a\n\n# A\n"),
					"pdd/active/feat-b.md":  []byte("# B draft\n"),
					"pdd/active/feat-c.md":  []byte("status: done\n\n# C\n"),
					"pdd/archive/feat-b.md": []byte("status: done\n\n# B final\n"),
					"pdd/archive/feat-d.md": []byte("status: in-progress\n\n# D\n"),
				},
				mergedBranches: []string{"feat-a"},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   4, // R1(feat-a), R2(feat-b), R3(feat-c), R4(noncanonical archive status)
			wantRules:   []Rule{R1, R2, R3, R4},
			wantAutoFix: 3, // R2, R3, and R4
		},
		{
			name: "missing pdd/active dir (empty active) — no error",
			reader: &fakeReader{
				activeItems:    nil,
				archiveItems:   nil,
				files:          map[string][]byte{},
				mergedBranches: []string{},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   0,
			wantRules:   nil,
			wantAutoFix: 0,
		},
		{
			name: "R1: Feature Branch header variant",
			reader: &fakeReader{
				activeItems: []string{"pdd/active/feat-x.md"},
				files: map[string][]byte{
					"pdd/active/feat-x.md": []byte("Feature Branch: feat-x\n\n# X\n"),
				},
				mergedBranches: []string{"feat-x"},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   1,
			wantRules:   []Rule{R1},
			wantAutoFix: 0,
		},
		{
			name: "R1: Rama header variant",
			reader: &fakeReader{
				activeItems: []string{"pdd/active/feat-y.md"},
				files: map[string][]byte{
					"pdd/active/feat-y.md": []byte("Rama: feat-y\n\n# Y\n"),
				},
				mergedBranches: []string{"feat-y"},
				slugInCommits:  map[string]bool{},
			},
			wantCount:   1,
			wantRules:   []Rule{R1},
			wantAutoFix: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewDoctorService(tt.reader)
			findings, err := svc.Run()
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if len(findings) != tt.wantCount {
				t.Errorf("Run() got %d findings, want %d", len(findings), tt.wantCount)
			}
			if tt.wantRules != nil {
				gotRules := make([]Rule, len(findings))
				for i, f := range findings {
					gotRules[i] = f.Rule
				}
				if len(gotRules) != len(tt.wantRules) {
					t.Errorf("Run() got rules %v, want %v", gotRules, tt.wantRules)
				}
			}
			autoFixCount := 0
			for _, f := range findings {
				if f.AutoFixable() {
					autoFixCount++
				}
			}
			if autoFixCount != tt.wantAutoFix {
				t.Errorf("Run() got %d auto-fixable findings, want %d", autoFixCount, tt.wantAutoFix)
			}
		})
	}
}

func TestDoctorService_Fix(t *testing.T) {
	tests := []struct {
		name        string
		reader      *fakeReader
		findings    []Finding
		wantActions int
		wantRenames int
		wantRemoves int
	}{
		{
			name:        "no findings — no actions",
			reader:      &fakeReader{},
			findings:    nil,
			wantActions: 0,
			wantRenames: 0,
			wantRemoves: 0,
		},
		{
			name:   "R2 fix: removes active copy",
			reader: &fakeReader{},
			findings: []Finding{
				{Rule: R2, Path: "pdd/active/feat-login.md", Suggestion: SuggestionRemoveFromActive},
			},
			wantActions: 1,
			wantRenames: 0,
			wantRemoves: 1,
		},
		{
			name:   "R3 fix: moves to archive",
			reader: &fakeReader{},
			findings: []Finding{
				{Rule: R3, Path: "pdd/active/feat-done.md", Suggestion: SuggestionMoveToArchive},
			},
			wantActions: 1,
			wantRenames: 1,
			wantRemoves: 0,
		},
		{
			name:   "R1 is not auto-fixed",
			reader: &fakeReader{},
			findings: []Finding{
				{Rule: R1, Path: "pdd/active/feat-merged.md", Suggestion: SuggestionReviewManually},
			},
			wantActions: 0,
			wantRenames: 0,
			wantRemoves: 0,
		},
		{
			name:   "mixed: only R2 and R3 are fixed",
			reader: &fakeReader{},
			findings: []Finding{
				{Rule: R1, Path: "pdd/active/feat-a.md", Suggestion: SuggestionReviewManually},
				{Rule: R2, Path: "pdd/active/feat-b.md", Suggestion: SuggestionRemoveFromActive},
				{Rule: R3, Path: "pdd/active/feat-c.md", Suggestion: SuggestionMoveToArchive},
			},
			wantActions: 2,
			wantRenames: 1,
			wantRemoves: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewDoctorService(tt.reader)
			actions, err := svc.Fix(tt.findings)
			if err != nil {
				t.Fatalf("Fix() error = %v", err)
			}
			if len(actions) != tt.wantActions {
				t.Errorf("Fix() got %d actions, want %d", len(actions), tt.wantActions)
			}
			if len(tt.reader.renameCalls) != tt.wantRenames {
				t.Errorf("Fix() got %d renames, want %d", len(tt.reader.renameCalls), tt.wantRenames)
			}
			if len(tt.reader.removeCalls) != tt.wantRemoves {
				t.Errorf("Fix() got %d removes, want %d", len(tt.reader.removeCalls), tt.wantRemoves)
			}
		})
	}
}

func TestDoctorService_FixR4UpdatesCanonicalStatus(t *testing.T) {
	tests := []struct {
		path   string
		status string
	}{
		{path: "pdd/progress/feature.md", status: "progress"},
		{path: "pdd/archive/feature.md", status: "done"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			reader := &fakeReader{}
			svc := NewDoctorService(reader)
			actions, err := svc.Fix([]Finding{{Rule: R4, Path: tt.path}})
			if err != nil {
				t.Fatalf("Fix(): %v", err)
			}
			if len(reader.statusUpdates) != 1 || reader.statusUpdates[0] != [2]string{tt.path, tt.status} {
				t.Fatalf("status updates = %v, want one %s update", reader.statusUpdates, tt.status)
			}
			if len(actions) != 1 || !strings.Contains(actions[0], "Status to "+tt.status) {
				t.Fatalf("actions = %v, want %s status action", actions, tt.status)
			}
		})
	}
}

func TestDoctorService_CheckColumnStatusesUsesDocumentHeader(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantCount   int
		wantDetails string
	}{
		{
			name:      "ignores status-like text in body code fence",
			content:   "# Plan\nStatus: progress\n## Scope\n```text\nStatus: 200 OK\n```\n",
			wantCount: 0,
		},
		{
			name:      "ignores bold status in body",
			content:   "# Plan\nStatus: progress\n## Scope\n- **Status:** ready\n",
			wantCount: 0,
		},
		{
			name:      "frontmatter status is authoritative",
			content:   "---\nstatus: progress\n---\n# Plan\nStatus: stale\n## Scope\n",
			wantCount: 0,
		},
		{
			name:        "reports duplicate header status fields",
			content:     "# Plan\nStatus: plan\n- **Status:** progress\n## Scope\n",
			wantCount:   1,
			wantDetails: "document has 2 Status fields",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := "pdd/progress/item.md"
			reader := &fakeReader{files: map[string][]byte{path: []byte(tt.content)}}
			findings := NewDoctorService(reader).checkColumnStatuses("progress", []string{path})
			if len(findings) != tt.wantCount {
				t.Fatalf("checkColumnStatuses() returned %d findings, want %d: %+v", len(findings), tt.wantCount, findings)
			}
			if tt.wantDetails != "" && !strings.Contains(findings[0].Detail, tt.wantDetails) {
				t.Errorf("finding detail = %q, want %q", findings[0].Detail, tt.wantDetails)
			}
		})
	}
}

func TestDoctorService_R5RevisionFieldsFromFixture(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "..", "docs", "architecture", "fixtures", "task-persistence", "v1", "workspace_invalid", "pdd", "review")
	wants := []struct{ name, detail string }{
		{"duplicate-revision-item.md", "2 Revision fields"},
		{"non-numeric-revision-item.md", "not a non-negative decimal integer"},
		{"overflow-revision-item.md", "overflows int64"},
	}
	reader := &fakeReader{files: map[string][]byte{}}
	for _, want := range wants {
		raw, err := os.ReadFile(filepath.Join(dir, want.name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", want.name, err)
		}
		path := "pdd/review/" + want.name
		reader.reviewItems = append(reader.reviewItems, path)
		reader.files[path] = raw
	}

	findings, err := NewDoctorService(reader).Run()
	if err != nil {
		t.Fatalf("Run(): %v", err)
	}
	if len(findings) != len(wants) {
		t.Fatalf("findings = %d, want %d: %+v", len(findings), len(wants), findings)
	}
	for i, f := range findings {
		if f.Rule != R5 || f.AutoFixable() || !strings.Contains(f.Detail, wants[i].detail) {
			t.Errorf("finding %s = rule %s fixable=%v detail %q, want R5 non-fixable containing %q", f.Path, f.Rule, f.AutoFixable(), f.Detail, wants[i].detail)
		}
	}
}

func TestDoctorService_IntegrationWithGit(t *testing.T) {
	// Integration test using a real git repo in a temp directory.
	tmpDir := t.TempDir()

	// Initialize git repo
	runGit(t, tmpDir, "init")
	runGit(t, tmpDir, "config", "user.name", "Test")
	runGit(t, tmpDir, "config", "user.email", "test@test.com")

	// Create develop branch with an empty commit
	runGit(t, tmpDir, "checkout", "-b", "develop")
	runGit(t, tmpDir, "commit", "--allow-empty", "-m", "initial commit")

	// Create pdd directories
	activeDir := filepath.Join(tmpDir, "pdd", "active")
	archiveDir := filepath.Join(tmpDir, "pdd", "archive")
	os.MkdirAll(activeDir, 0o755)
	os.MkdirAll(archiveDir, 0o755)

	// Create test files
	os.WriteFile(filepath.Join(activeDir, "feat-login.md"), []byte("Branch: feat-login\n\n# Login\n"), 0o644)
	os.WriteFile(filepath.Join(activeDir, "feat-done.md"), []byte("status: done\n\n# Done\n"), 0o644)
	os.WriteFile(filepath.Join(activeDir, "feat-dup.md"), []byte("# Dup draft\n"), 0o644)
	os.WriteFile(filepath.Join(archiveDir, "feat-dup.md"), []byte("status: done\n\n# Dup final\n"), 0o644)
	os.WriteFile(filepath.Join(archiveDir, "feat-old.md"), []byte("status: in-progress\n\n# Old\n"), 0o644)

	// Create and merge feat-login branch
	runGit(t, tmpDir, "checkout", "-b", "feat-login")
	runGit(t, tmpDir, "commit", "--allow-empty", "-m", "feat-login: add login")
	runGit(t, tmpDir, "checkout", "develop")
	runGit(t, tmpDir, "merge", "--no-ff", "feat-login", "-m", "merge feat-login")

	reader := &fakeReader{
		activeItems:    []string{"pdd/active/feat-login.md", "pdd/active/feat-done.md", "pdd/active/feat-dup.md"},
		archiveItems:   []string{"pdd/archive/feat-dup.md", "pdd/archive/feat-old.md"},
		mergedBranches: []string{"feat-login"},
		slugInCommits:  map[string]bool{},
		files: map[string][]byte{
			"pdd/active/feat-login.md": []byte("Branch: feat-login\n\n# Login\n"),
			"pdd/active/feat-done.md":  []byte("status: done\n\n# Done\n"),
			"pdd/active/feat-dup.md":   []byte("# Dup draft\n"),
			"pdd/archive/feat-dup.md":  []byte("status: done\n\n# Dup final\n"),
			"pdd/archive/feat-old.md":  []byte("status: in-progress\n\n# Old\n"),
		},
	}

	svc := NewDoctorService(reader)
	findings, err := svc.Run()
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	// Expect: R1(feat-login), R3(feat-done), R2(feat-dup), R4(noncanonical archived status).
	if len(findings) != 4 {
		t.Errorf("got %d findings, want 4", len(findings))
		for i, f := range findings {
			t.Logf("finding %d: rule=%s path=%s", i, f.Rule, f.Path)
		}
	}
}

func TestExtractBranch(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"branch yaml", "branch: feat-login\n", "feat-login"},
		{"Branch yaml", "Branch: feat-login\n", "feat-login"},
		{"Rama header", "Rama: feat-login\n", "feat-login"},
		{"Feature Branch header", "Feature Branch: feat-login\n", "feat-login"},
		{"no branch", "# Title\n\nSome content\n", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractBranch([]byte(tt.content))
			if got != tt.want {
				t.Errorf("extractBranch() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHasStatusDone(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    bool
	}{
		{"yaml frontmatter", "---\nstatus: done\n---\n", true},
		{"header line", "Status: done\n", true},
		{"not done", "status: in-progress\n", false},
		{"no status", "# Title\n", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := hasStatusDone([]byte(tt.content))
			if got != tt.want {
				t.Errorf("hasStatusDone() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHasSection9Filled(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    bool
	}{
		{"filled section", "## 9. Veredicto y Cierre\n\nApproved.\n", true},
		{"heading only", "## 9. Veredicto y Cierre\n\n## 10. Notes\n", false},
		{"heading with blank", "## 9. Veredicto y Cierre\n\n", false},
		{"no section", "# Title\n", false},
		{"short heading", "## 9. Veredicto\n\nDone.\n", true},
		{"template placeholder", "## 9. Veredicto y Cierre\n*(A ser completada al concluir la revisión)*\n", false},
		{"placeholder then real text", "## 9. Veredicto y Cierre\n*(pendiente)*\nAprobado.\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := hasSection9Filled([]byte(tt.content))
			if got != tt.want {
				t.Errorf("hasSection9Filled() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPathToSlug(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"pdd/active/feat-login.md", "feat-login"},
		{"pdd/archive/feat-login.md", "feat-login"},
		{"feat-login.md", "feat-login"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got := pathToSlug(tt.path)
			if got != tt.want {
				t.Errorf("pathToSlug(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	// Scrub GIT_* environment variables so that git invocations in temp
	// repos do not inherit the hook context (GIT_DIR, GIT_WORK_TREE, etc.)
	// and accidentally operate on the parent repo.
	cmd.Env = scrubGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

func scrubGitEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key := e[:strings.IndexByte(e, '=')]
		if !strings.HasPrefix(key, "GIT_") {
			out = append(out, e)
		}
	}
	return out
}
