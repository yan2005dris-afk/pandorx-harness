package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tempRoot sets PANDORX_HOME to a fresh temp dir and returns a restore func.
func tempRoot(t *testing.T) func() {
	t.Helper()
	dir := t.TempDir()
	prev := os.Getenv("PANDORX_HOME")
	os.Setenv("PANDORX_HOME", dir)
	return func() {
		if prev == "" {
			os.Unsetenv("PANDORX_HOME")
		} else {
			os.Setenv("PANDORX_HOME", prev)
		}
		_ = dir
	}
}

func TestDefaultStorageRootUsesPANDORXHome(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	got := DefaultStorageRoot()
	if got != os.Getenv("PANDORX_HOME") {
		t.Fatalf("DefaultStorageRoot() = %q, want $PANDORX_HOME %q", got, os.Getenv("PANDORX_HOME"))
	}
}

func TestProjectDBPathDeterministic(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	ws := "/home/user/Projects/my-app"
	a, err := ProjectDBPath(ws)
	if err != nil {
		t.Fatalf("ProjectDBPath: %v", err)
	}
	b, err := ProjectDBPath(ws)
	if err != nil {
		t.Fatalf("ProjectDBPath: %v", err)
	}
	if a != b {
		t.Fatalf("ProjectDBPath not deterministic: %q vs %q", a, b)
	}
	expected := filepath.Join(os.Getenv("PANDORX_HOME"), "projects", "my-app-"+hash8(ws), "pandorx.db")
	if a != expected {
		t.Fatalf("ProjectDBPath = %q, want %q", a, expected)
	}
}

func TestProjectDBPathIsolationAcrossProjects(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	a, err := ProjectDBPath("/home/user/Projects/alpha")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ProjectDBPath("/home/user/Projects/beta")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("different workspaces produced the same project-db path")
	}
	if !strings.Contains(a, "alpha-") {
		t.Errorf("path %q should contain slug alpha-", a)
	}
	if !strings.Contains(b, "beta-") {
		t.Errorf("path %q should contain slug beta-", b)
	}
}

func TestProjectDBPathResolvesSymlinks(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link-to-real")
	if err := os.Symlink(real, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	fromReal, err := ProjectDBPath(real)
	if err != nil {
		t.Fatal(err)
	}
	fromLink, err := ProjectDBPath(link)
	if err != nil {
		t.Fatal(err)
	}
	if fromReal != fromLink {
		t.Fatalf("symlinked paths should resolve to the same project-db:\n  real:   %q\n  link:   %q", fromReal, fromLink)
	}
}

func TestProjectDBPathFallsBackToLegacy(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	ws := t.TempDir()
	legacyDir := filepath.Join(ws, ".pandorx")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyFile := filepath.Join(legacyDir, "pandorx.db")
	if err := os.WriteFile(legacyFile, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ProjectDBPath(ws)
	if err != nil {
		t.Fatal(err)
	}
	if got != legacyFile {
		t.Fatalf("ProjectDBPath = %q, want legacy %q", got, legacyFile)
	}
}

func TestProjectDBPathPrefersCentralizedOverLegacy(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	ws := t.TempDir()

	// Create legacy.
	legacyDir := filepath.Join(ws, ".pandorx")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "pandorx.db"), []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Create centralized.
	abs, _ := filepath.EvalSymlinks(ws)
	pid := slug(filepath.Base(abs)) + "-" + hash8(abs)
	centralDir := filepath.Join(os.Getenv("PANDORX_HOME"), "projects", pid)
	if err := os.MkdirAll(centralDir, 0o700); err != nil {
		t.Fatal(err)
	}
	centralFile := filepath.Join(centralDir, "pandorx.db")
	if err := os.WriteFile(centralFile, []byte("central"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ProjectDBPath(ws)
	if err != nil {
		t.Fatal(err)
	}
	if got != centralFile {
		t.Fatalf("ProjectDBPath = %q, want centralized %q", got, centralFile)
	}
}

func TestKnowledgeDBPath(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	got := KnowledgeDBPath()
	want := filepath.Join(os.Getenv("PANDORX_HOME"), "knowledge", "pandorx.db")
	if got != want {
		t.Fatalf("KnowledgeDBPath() = %q, want %q", got, want)
	}
}

func TestEnsureDirsCreatesProjectsAndKnowledge(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	if err := EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	root := os.Getenv("PANDORX_HOME")
	for _, sub := range []string{"projects", "knowledge"} {
		st, err := os.Stat(filepath.Join(root, sub))
		if err != nil {
			t.Fatalf("dir %s missing: %v", sub, err)
		}
		if st.Mode().Perm() != 0o700 {
			t.Fatalf("dir %s mode = %o, want 0700", sub, st.Mode().Perm())
		}
	}
}

func TestSlugCollapsesRunsAndTrims(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"My-App", "my-app"},
		{"my app!", "my-app"},
		{"---leading---", "leading"},
		{"trailing---", "trailing"},
		{"!!!___", "pandorx"},
		{"CamelCase_123", "camelcase-123"},
	}
	for _, c := range cases {
		if got := slug(c.in); got != c.want {
			t.Errorf("slug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestProjectDBPathEmptyUsesCWD(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	got, err := ProjectDBPath("")
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.EvalSymlinks(cwd)
	expected := filepath.Join(os.Getenv("PANDORX_HOME"), "projects", slug(filepath.Base(abs))+"-"+hash8(abs), "pandorx.db")
	if got != expected {
		t.Fatalf("ProjectDBPath(\"\") = %q, want %q", got, expected)
	}
}

// TestKnowledgeDbSharedAcrossProjects covers S5: the knowledge database is
// shared across every project, while the project database is isolated.
func TestKnowledgeDbSharedAcrossProjects(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	wantKnowledge := KnowledgeDBPath()
	for _, ws := range []string{"/home/user/Projects/alpha", "/home/user/Projects/beta"} {
		gotKnowledge := KnowledgeDBPath()
		if gotKnowledge != wantKnowledge {
			t.Fatalf("KnowledgeDBPath() = %q, want %q", gotKnowledge, wantKnowledge)
		}
		proj, err := ProjectDBPath(ws)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(proj, "knowledge") {
			t.Fatalf("project path %q must not be under knowledge/", proj)
		}
	}
}

// TestProjectDBPathWithDeclarativeProjectName covers S2: a workspace that
// declares project_name in .pandorx/config.json resolves to a clean path
// under ~/.pandorx/projects/<slug(name)>/pandorx.db.
func TestProjectDBPathWithDeclarativeProjectName(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".pandorx"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".pandorx", "config.json"), []byte(`{"project_name":"my-system"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ProjectDBPath(ws)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(os.Getenv("PANDORX_HOME"), "projects", "my-system", "pandorx.db")
	if got != want {
		t.Fatalf("ProjectDBPath = %q, want %q", got, want)
	}
}

// TestProjectDBPathMultiWorkspaceSharing covers S3: two distinct workspaces
// declaring the same project_name resolve to exactly the same database.
func TestProjectDBPathMultiWorkspaceSharing(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	writeConfig := func(ws, name string) {
		if err := os.MkdirAll(filepath.Join(ws, ".pandorx"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws, ".pandorx", "config.json"), []byte(`{"project_name":"`+name+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	backend := t.TempDir()
	frontend := t.TempDir()
	writeConfig(backend, "jasrapo")
	writeConfig(frontend, "jasrapo")

	fromBackend, err := ProjectDBPath(backend)
	if err != nil {
		t.Fatal(err)
	}
	fromFrontend, err := ProjectDBPath(frontend)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(os.Getenv("PANDORX_HOME"), "projects", "jasrapo", "pandorx.db")
	if fromBackend != want {
		t.Fatalf("backend ProjectDBPath = %q, want %q", fromBackend, want)
	}
	if fromFrontend != want {
		t.Fatalf("frontend ProjectDBPath = %q, want %q", fromFrontend, want)
	}
	if fromBackend != fromFrontend {
		t.Fatal("two workspaces with the same project_name did not converge")
	}
}

// TestProjectDBPathFallsBackToHashWhenNoName covers S4: a workspace without
// project_name keeps the deterministic <slug>-<hash8> path.
func TestProjectDBPathFallsBackToHashWhenNoName(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".pandorx"), 0o700); err != nil {
		t.Fatal(err)
	}
	// config.json exists but declares no project_name.
	if err := os.WriteFile(filepath.Join(ws, ".pandorx", "config.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ProjectDBPath(ws)
	if err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.EvalSymlinks(ws)
	want := filepath.Join(os.Getenv("PANDORX_HOME"), "projects", slug(filepath.Base(abs))+"-"+hash8(abs), "pandorx.db")
	if got != want {
		t.Fatalf("ProjectDBPath = %q, want %q", got, want)
	}
}

func TestTicketWorktreePathUsesProjectAndOverride(t *testing.T) {
	storageRoot := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("PANDORX_HOME", storageRoot)
	t.Setenv("PANDORX_WORKTREE_DIR", "")

	for _, test := range []struct {
		name string
		root string
	}{
		{name: "default root", root: filepath.Join(storageRoot, "worktrees")},
		{name: "environment override", root: filepath.Join(t.TempDir(), "custom-worktrees")},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "environment override" {
				t.Setenv("PANDORX_WORKTREE_DIR", test.root)
			}
			got, err := TicketWorktreePath(workspace, "ticket-slug")
			if err != nil {
				t.Fatalf("TicketWorktreePath: %v", err)
			}
			dbPath, err := ProjectDBPath(workspace)
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(test.root, filepath.Base(filepath.Dir(dbPath)), ProjectPrefix(workspace)+"-ticket-slug")
			if got != want {
				t.Fatalf("TicketWorktreePath() = %q, want %q", got, want)
			}
		})
	}
}

func TestProjectDBPathWorktreeSharesRepository(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	root := t.TempDir()
	gitdir := filepath.Join(root, ".git", "worktrees", "wt")
	if err := os.MkdirAll(gitdir, 0o755); err != nil {
		t.Fatal(err)
	}
	worktree := t.TempDir()
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: "+gitdir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	mainDB, err := ProjectDBPath(root)
	if err != nil {
		t.Fatalf("ProjectDBPath(main): %v", err)
	}
	worktreeDB, err := ProjectDBPath(worktree)
	if err != nil {
		t.Fatalf("ProjectDBPath(worktree): %v", err)
	}
	if worktreeDB != mainDB {
		t.Errorf("worktree DB = %q, want the repository DB %q", worktreeDB, mainDB)
	}

	nested := filepath.Join(worktree, "services", "api")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	nestedDB, err := ProjectDBPath(nested)
	if err != nil {
		t.Fatalf("ProjectDBPath(nested): %v", err)
	}
	if nestedDB != mainDB {
		t.Errorf("nested worktree DB = %q, want the repository DB %q", nestedDB, mainDB)
	}

	ticketPath, err := TicketWorktreePath(nested, "pb03-verify")
	if err != nil {
		t.Fatalf("TicketWorktreePath(nested): %v", err)
	}
	wantPrefix := ProjectPrefix(root) + "-pb03-verify"
	if filepath.Base(ticketPath) != wantPrefix {
		t.Errorf("ticket worktree basename = %q, want %q", filepath.Base(ticketPath), wantPrefix)
	}
}

func TestProjectDBPathSubmoduleKeepsOwnProject(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	super := t.TempDir()
	sub := t.TempDir()
	gitdir := filepath.Join(super, ".git", "modules", "sub")
	if err := os.MkdirAll(gitdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, ".git"), []byte("gitdir: "+gitdir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	superDB, err := ProjectDBPath(super)
	if err != nil {
		t.Fatalf("ProjectDBPath(super): %v", err)
	}
	subDB, err := ProjectDBPath(sub)
	if err != nil {
		t.Fatalf("ProjectDBPath(sub): %v", err)
	}
	if subDB == superDB {
		t.Errorf("submodule DB = %q, want its own project", subDB)
	}
}

func TestProjectDBPathClonesStayIsolated(t *testing.T) {
	restore := tempRoot(t)
	defer restore()

	one := filepath.Join(t.TempDir(), "app")
	two := filepath.Join(t.TempDir(), "app")
	for _, dir := range []string{one, two} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	oneDB, err := ProjectDBPath(one)
	if err != nil {
		t.Fatalf("ProjectDBPath(one): %v", err)
	}
	twoDB, err := ProjectDBPath(two)
	if err != nil {
		t.Fatalf("ProjectDBPath(two): %v", err)
	}
	if oneDB == twoDB {
		t.Errorf("clones share the database %q, want isolated projects", oneDB)
	}
}
