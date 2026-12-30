package capabilities

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSkillPackageFromGitTreePreservesResources(t *testing.T) {
	repo := initSkillTestRepo(t)
	skillDir := filepath.Join(repo, "skills", "sample")
	writeSkillTestFile(t, skillDir, "SKILL.md", "---\nname: sample\ndescription: fixture\n---\n", 0o644)
	writeSkillTestFile(t, skillDir, "scripts/nested/run.sh", "#!/bin/sh\necho ok\n", 0o755)
	writeSkillTestFile(t, skillDir, "references/guide.md", "guide\n", 0o644)
	writeSkillTestFile(t, skillDir, "assets/image.svg", "<svg/>\n", 0o644)
	writeSkillTestFile(t, filepath.Join(repo, "other"), "not-a-resource.txt", "ignore", 0o644)
	gitSkillTestCommand(t, repo, "add", ".")
	gitSkillTestCommand(t, repo, "commit", "-m", "skill fixture")

	packageContent, err := skillPackageFromTree(context.Background(), repo, "skills/sample")
	if err != nil {
		t.Fatalf("skillPackageFromTree: %v", err)
	}
	if string(packageContent.Body) != "---\nname: sample\ndescription: fixture\n---\n" {
		t.Fatalf("body = %q", packageContent.Body)
	}
	for name, want := range map[string]string{
		"scripts/nested/run.sh": "#!/bin/sh\necho ok\n",
		"references/guide.md":   "guide\n",
		"assets/image.svg":      "<svg/>\n",
	} {
		resource, ok := packageContent.Resources[name]
		if !ok || string(resource.Content) != want {
			t.Errorf("resource %s = %+v, present=%t; want %q", name, resource, ok, want)
		}
	}
	if got := packageContent.Resources["scripts/nested/run.sh"].Mode.Perm(); got != 0o755 {
		t.Errorf("executable resource mode = %04o, want 0755", got)
	}
}

func TestSkillPackageFromGitTreeRejectsResourceSymlinks(t *testing.T) {
	tests := []struct {
		name string
		link string
	}{
		{name: "nested file", link: "scripts/nested/link"},
		{name: "resource directory", link: "scripts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := initSkillTestRepo(t)
			skillDir := filepath.Join(repo, "skills", "sample")
			writeSkillTestFile(t, skillDir, "SKILL.md", "---\nname: sample\ndescription: fixture\n---\n", 0o644)
			if tt.link == "scripts" {
				if err := os.Symlink("outside", filepath.Join(skillDir, tt.link)); err != nil {
					t.Fatal(err)
				}
			} else {
				writeSkillTestFile(t, skillDir, "scripts/run.sh", "run", 0o644)
				if err := os.MkdirAll(filepath.Dir(filepath.Join(skillDir, tt.link)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("outside", filepath.Join(skillDir, tt.link)); err != nil {
					t.Fatal(err)
				}
			}
			gitSkillTestCommand(t, repo, "add", ".")
			gitSkillTestCommand(t, repo, "commit", "-m", "unsafe fixture")
			if _, err := skillPackageFromTree(context.Background(), repo, "skills/sample"); err == nil {
				t.Fatal("skillPackageFromTree accepted a resource symlink")
			}
		})
	}
}

func initSkillTestRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitSkillTestCommand(t, repo, "init", "--quiet")
	gitSkillTestCommand(t, repo, "config", "user.name", "Pandorx Test")
	gitSkillTestCommand(t, repo, "config", "user.email", "test@example.invalid")
	return repo
}

func writeSkillTestFile(t *testing.T, root, name, content string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func gitSkillTestCommand(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}
