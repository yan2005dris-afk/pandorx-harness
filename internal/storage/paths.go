// Package storage provides canonical, deterministic path resolution for
// pandorx's centralized storage layout:
//
//	~/.pandorx/projects/<project-id>/pandorx.db   per-project data (lineages, chat, worklog, decisions)
//	~/.pandorx/knowledge/knowledge.db              shared knowledge (Context7 docs, community gotchas)
//
// The project-id is derived deterministically from the workspace absolute path
// (<slug>-<hash8>): clones of a repository get distinct isolated databases,
// while linked git worktrees resolve to the repository they belong to and
// share its project database. $PANDORX_HOME overrides the storage root for
// tests and CI.
package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// defaultRoot is the fallback storage root when $PANDORX_HOME is unset.
const defaultRoot = ".pandorx"

// legacyDBName is the bbolt file name used in pre-centralization workspaces.
const legacyDBName = "pandorx.db"

// slugRe matches characters that are not allowed in a filesystem-friendly slug.
var slugRe = regexp.MustCompile(`[^a-zA-Z0-9]+`)
var ticketWorktreeSlugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// DefaultStorageRoot returns the storage root directory: $PANDORX_HOME when
// set, otherwise ~/.pandorx (derived from os.UserHomeDir).
func DefaultStorageRoot() string {
	if v := os.Getenv("PANDORX_HOME"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return defaultRoot
	}
	return filepath.Join(home, defaultRoot)
}

// slug returns a filesystem-friendly identifier derived from the workspace
// directory basename. Runs of non-alphanumeric characters collapse to a single
// hyphen; leading/trailing hyphens are trimmed.
func slug(name string) string {
	lower := strings.ToLower(name)
	clean := slugRe.ReplaceAllString(lower, "-")
	clean = strings.Trim(clean, "-")
	if clean == "" {
		clean = "pandorx"
	}
	return clean
}

// hash8 returns the first 8 hex characters of the sha256 of s.
func hash8(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:8]
}

// projectID derives a deterministic <slug>-<hash8> identifier from the
// absolute, symlink-resolved workspace path.
func projectID(absPath string) string {
	base := filepath.Base(absPath)
	return slug(base) + "-" + hash8(absPath)
}

// ProjectDBPath returns the canonical path to the project database.
//
// Resolution order:
//  1. Resolve workspaceDir to an absolute path with symlinks evaluated.
//  2. If <workspaceDir>/.pandorx/config.json declares a non-empty
//     project_name, the canonical path is
//     ~/.pandorx/projects/<slug(project_name)>/pandorx.db, so multiple
//     workspaces can declare the same name and share one database.
//  3. Else compute project-id = <slug>-<hash8> from the path.
//  4. If ~/.pandorx/projects/<project-id>/pandorx.db exists, return it.
//  5. Else if <workspaceDir>/.pandorx/pandorx.db exists (legacy), return it
//     as fallback for retrocompatibility.
//  6. Else return the centralized path (to be created on first open).
//
// An empty workspaceDir resolves to the current working directory.
func ProjectDBPath(workspaceDir string) (string, error) {
	abs, err := resolveAbs(workspaceDir)
	if err != nil {
		return "", err
	}
	// A linked worktree is the same project as the repository it belongs to:
	// all its worktrees share one database instead of creating one per path.
	if root := linkedWorktreeRoot(abs); root != "" {
		abs = root
	}

	// Declarative project name takes priority: all workspaces declaring the
	// same name share one database under ~/.pandorx/projects/<name>/pandorx.db.
	if name := readProjectName(abs); name != "" {
		root := DefaultStorageRoot()
		return filepath.Join(root, "projects", name, legacyDBName), nil
	}

	root := DefaultStorageRoot()
	centralized := filepath.Join(root, "projects", projectID(abs), legacyDBName)

	if _, err := os.Stat(centralized); err == nil {
		return centralized, nil
	}

	legacy := filepath.Join(abs, defaultRoot, legacyDBName)
	if _, err := os.Stat(legacy); err == nil {
		return legacy, nil
	}

	return centralized, nil
}

// ProjectPrefix returns the normalized slug prefix of the original project
// owning workspaceDir (resolving linked git worktrees to their repository root
// and honoring .pandorx/config.json project_name when declared).
func ProjectPrefix(workspaceDir string) string {
	abs, err := resolveAbs(workspaceDir)
	if err != nil {
		return "pandorx"
	}
	if root := linkedWorktreeRoot(abs); root != "" {
		abs = root
	}
	if name := readProjectName(abs); name != "" {
		return name
	}
	return slug(filepath.Base(abs))
}

// TicketWorktreePath returns the durable, project-scoped worktree path for a
// PDD ticket, prefixed with the original project name. PANDORX_WORKTREE_DIR
// overrides the default ~/.pandorx/worktrees root.
func TicketWorktreePath(workspaceDir, ticketSlug string) (string, error) {
	ticketSlug = strings.TrimSpace(ticketSlug)
	if !ticketWorktreeSlugRe.MatchString(ticketSlug) {
		return "", fmt.Errorf("storage: invalid ticket slug %q", ticketSlug)
	}
	abs, err := resolveAbs(workspaceDir)
	if err != nil {
		return "", err
	}
	if root := linkedWorktreeRoot(abs); root != "" {
		abs = root
	}
	project := readProjectName(abs)
	prefix := project
	if project == "" {
		project = projectID(abs)
		prefix = slug(filepath.Base(abs))
	}
	leaf := ticketSlug
	if prefix != "" && !strings.HasPrefix(strings.ToLower(leaf), strings.ToLower(prefix)+"-") {
		leaf = prefix + "-" + leaf
	}
	root := strings.TrimSpace(os.Getenv("PANDORX_WORKTREE_DIR"))
	if root == "" {
		root = filepath.Join(DefaultStorageRoot(), "worktrees")
	}
	return filepath.Join(root, project, leaf), nil
}

// projectConfigSnippet is a minimal decode of .pandorx/config.json: only the
// declarative project name. It lives in the storage package to avoid a
// dependency cycle with governance.
type projectConfigSnippet struct {
	ProjectName string `json:"project_name"`
}

// readProjectName reads the declarative project name from
// <workspaceDir>/.pandorx/config.json and returns its slug, or "" when the
// file is absent, unreadable, or declares no name.
func readProjectName(workspaceDir string) string {
	path := filepath.Join(workspaceDir, defaultRoot, "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var snippet projectConfigSnippet
	if err := json.Unmarshal(data, &snippet); err != nil {
		return ""
	}
	name := strings.TrimSpace(snippet.ProjectName)
	if name == "" {
		return ""
	}
	return slug(name)
}

// KnowledgeDBPath returns the canonical path to the shared knowledge database:
// ~/.pandorx/knowledge/knowledge.db.
func KnowledgeDBPath() string {
	return filepath.Join(DefaultStorageRoot(), "knowledge", legacyDBName)
}

// EnsureDirs creates the parent directories for both the project and knowledge
// databases with strict permissions (0700). It is idempotent.
func EnsureDirs() error {
	root := DefaultStorageRoot()
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0o700); err != nil {
		return fmt.Errorf("storage: mkdir projects: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "knowledge"), 0o700); err != nil {
		return fmt.Errorf("storage: mkdir knowledge: %w", err)
	}
	return nil
}

// linkedWorktreeRoot returns the root of the repository a linked git worktree
// belongs to, or "" when dir is not inside a linked worktree.
//
// It walks up parent directories until it encounters a .git entry:
//   - a .git directory means dir is inside a regular repository (not a linked worktree)
//   - a .git file with "gitdir: <root>/.git/worktrees/<name>" resolves to <root>
//   - a .git file pointing to <super>/.git/modules/<name> is a submodule and is not resolved
func linkedWorktreeRoot(dir string) string {
	cur := dir
	for {
		gitPath := filepath.Join(cur, ".git")
		info, err := os.Lstat(gitPath)
		if err == nil {
			if info.IsDir() {
				return ""
			}
			if !info.Mode().IsRegular() {
				return ""
			}
			data, err := os.ReadFile(gitPath)
			if err != nil {
				return ""
			}
			line := strings.TrimSpace(string(data))
			const prefix = "gitdir:"
			if !strings.HasPrefix(line, prefix) {
				return ""
			}
			gitdir := strings.TrimSpace(strings.TrimPrefix(line, prefix))
			if !filepath.IsAbs(gitdir) {
				gitdir = filepath.Join(cur, gitdir)
			}
			gitdir = filepath.Clean(gitdir)
			if filepath.Base(filepath.Dir(gitdir)) != "worktrees" {
				return ""
			}
			common := filepath.Dir(filepath.Dir(gitdir)) // <root>/.git
			if filepath.Base(common) != ".git" {
				return ""
			}
			return filepath.Dir(common)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// resolveAbs returns workspaceDir as an absolute path with symlinks resolved.
// An empty string means the current working directory. When the path does not
// exist yet (a brand-new project), EvalSymlinks fails; we fall back to Abs so
// callers can still compute a stable project-id before the directory is created.
func resolveAbs(workspaceDir string) (string, error) {
	if workspaceDir == "" {
		workspaceDir = "."
	}
	abs, err := filepath.Abs(workspaceDir)
	if err != nil {
		return "", fmt.Errorf("storage: abs %q: %w", workspaceDir, err)
	}
	evaled, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return abs, nil
		}
		return "", fmt.Errorf("storage: eval symlinks %q: %w", abs, err)
	}
	return evaled, nil
}
