package capabilities

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type SkillFetcherGit struct{}

var _ SkillFetcher = SkillFetcherGit{}

func (SkillFetcherGit) FetchSkill(ctx context.Context, repository, subpath string) ([]byte, error) {
	packageContent, err := (SkillFetcherGit{}).FetchSkillPackage(ctx, repository, subpath)
	if err != nil {
		return nil, err
	}
	return packageContent.Body, nil
}

func (SkillFetcherGit) FetchSkillPackage(ctx context.Context, repository, subpath string) (SkillPackage, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "pandorx-skill-*")
	if err != nil {
		return SkillPackage{}, err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, "git", "-c", "core.hooksPath="+os.DevNull,
		"clone", "--quiet", "--no-checkout", "--depth=1", "--", "https://github.com/"+repository+".git", dir)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return SkillPackage{}, fmt.Errorf("download skill from GitHub: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return skillPackageFromTree(ctx, dir, subpath)
}

func skillFromTree(ctx context.Context, dir, subpath string) ([]byte, error) {
	packageContent, err := skillPackageFromTree(ctx, dir, subpath)
	if err != nil {
		return nil, err
	}
	return packageContent.Body, nil
}

func skillPackageFromTree(ctx context.Context, dir, subpath string) (SkillPackage, error) {
	if subpath != "" && path.Base(subpath) != "SKILL.md" {
		subpath = path.Join(subpath, "SKILL.md")
	}
	tree, err := exec.CommandContext(ctx, "git", "-C", dir, "ls-tree", "-rz", "HEAD").Output()
	if err != nil {
		return SkillPackage{}, fmt.Errorf("list GitHub repository: %w", err)
	}
	type treeFile struct {
		mode string
		kind string
		blob string
		name string
	}
	var files []treeFile
	var skillNames []string
	for _, record := range bytes.Split(tree, []byte{0}) {
		info, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(info)
		if !ok || len(fields) != 3 {
			continue
		}
		if path.Clean(name) != name || !filepath.IsLocal(filepath.FromSlash(name)) || strings.Contains(name, "\\") {
			continue
		}
		file := treeFile{mode: fields[0], kind: fields[1], blob: fields[2], name: name}
		files = append(files, file)
		if path.Base(name) == "SKILL.md" {
			skillNames = append(skillNames, name)
		}
	}
	selected := subpath
	if selected == "" {
		if len(skillNames) > 1 {
			return SkillPackage{}, errors.New("repository contains multiple skills; specify a subpath")
		}
		if len(skillNames) == 1 {
			selected = skillNames[0]
		}
	}
	var skillFile *treeFile
	for i := range files {
		if files[i].name == selected {
			skillFile = &files[i]
			break
		}
	}
	if skillFile == nil {
		return SkillPackage{}, errors.New("repository does not contain a SKILL.md at the requested source")
	}
	if skillFile.kind != "blob" || (skillFile.mode != "100644" && skillFile.mode != "100755") {
		return SkillPackage{}, errors.New("SKILL.md must be a regular file")
	}
	body, err := readGitBlob(ctx, dir, skillFile.blob)
	if err != nil {
		return SkillPackage{}, err
	}
	root := path.Dir(skillFile.name)
	if root == "." {
		root = ""
	}
	packageContent := SkillPackage{Body: body, Resources: make(map[string]SkillResource)}
	for _, file := range files {
		resourceName := file.name
		if root != "" {
			prefix := root + "/"
			if !strings.HasPrefix(resourceName, prefix) {
				continue
			}
			resourceName = strings.TrimPrefix(resourceName, prefix)
		}
		if resourceName == "scripts" || resourceName == "references" || resourceName == "assets" {
			return SkillPackage{}, fmt.Errorf("skill resource directory %q must be a directory, not a file or symlink", resourceName)
		}
		if !strings.HasPrefix(resourceName, "scripts/") && !strings.HasPrefix(resourceName, "references/") && !strings.HasPrefix(resourceName, "assets/") {
			continue
		}
		if err := ValidateSkillResourcePath(resourceName); err != nil {
			return SkillPackage{}, err
		}
		if file.kind != "blob" || (file.mode != "100644" && file.mode != "100755") {
			return SkillPackage{}, fmt.Errorf("skill resource %q must be a regular file, not a symlink or submodule", file.name)
		}
		content, err := readGitBlob(ctx, dir, file.blob)
		if err != nil {
			return SkillPackage{}, fmt.Errorf("read skill resource %q: %w", file.name, err)
		}
		mode := os.FileMode(0644)
		if file.mode == "100755" {
			mode = 0755
		}
		packageContent.Resources[resourceName] = SkillResource{Content: content, Mode: mode}
	}
	if err := validateSkillPackage(packageContent); err != nil {
		return SkillPackage{}, err
	}
	return packageContent, nil
}

func readGitBlob(ctx context.Context, dir, blob string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "cat-file", "blob", blob)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	body, readErr := io.ReadAll(io.LimitReader(out, maxSkillFileSize+1))
	_ = out.Close()
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if len(body) > maxSkillFileSize {
		return nil, errors.New("skill file exceeds 1 MiB")
	}
	return body, waitErr
}
