package manage_capabilities

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// SkillFetcher retrieves a SKILL.md from a validated GitHub repository.
type SkillFetcher interface {
	FetchSkill(ctx context.Context, repository, subpath string) ([]byte, error)
}

var githubSegment = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]*$`)

func (s *Service) ImportSkill(ctx context.Context, source, home string, fetcher SkillFetcher) (governance.Skill, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return governance.Skill{}, errors.New("skill source is required")
	}
	content, origin, err := readSkillSource(ctx, source, home, fetcher)
	if err != nil {
		return governance.Skill{}, err
	}
	meta, err := governance.ParseSkillMetadata(content)
	if err != nil {
		return governance.Skill{}, err
	}
	root := filepath.Join(home, ".agents", "skills")
	skill := governance.Skill{ID: meta.Name, Description: meta.Description, Version: "1.0.0", Source: origin}
	// Validate the ID before using it as a path component.
	if err := skill.Validate(); err != nil {
		return governance.Skill{}, err
	}
	destination := filepath.Join(root, skill.ID)
	skill.Path = filepath.Join(destination, "SKILL.md")
	// RegisterSkill rejects duplicate IDs. The exclusive mkdir also keeps an
	// existing local skill intact, including when two imports race.
	if err := os.MkdirAll(root, 0755); err != nil {
		return governance.Skill{}, err
	}
	if err := os.Mkdir(destination, 0755); err != nil {
		return governance.Skill{}, fmt.Errorf("create skill %q: %w", skill.ID, err)
	}
	cleanup := func(cause error) (governance.Skill, error) {
		if err := os.Remove(skill.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
			cause = errors.Join(cause, err)
		}
		return governance.Skill{}, errors.Join(cause, os.Remove(destination))
	}
	if err := os.WriteFile(skill.Path, content, 0644); err != nil {
		return cleanup(err)
	}
	if err := s.RegisterSkill(ctx, skill); err != nil {
		return cleanup(err)
	}
	return skill, nil
}

func readSkillSource(ctx context.Context, source, home string, fetcher SkillFetcher) ([]byte, string, error) {
	if remote, ok := strings.CutPrefix(source, "github:"); ok {
		parts := strings.Split(remote, "/")
		if len(parts) < 2 || !githubSegment.MatchString(parts[0]) || !githubSegment.MatchString(parts[1]) {
			return nil, "", fmt.Errorf("expected github:owner/repo[/subpath]")
		}
		subpath := strings.Join(parts[2:], "/")
		if subpath != "" && (path.Clean(subpath) != subpath || !filepath.IsLocal(filepath.FromSlash(subpath)) ||
			strings.Contains(subpath, "\\") || strings.HasPrefix(subpath, "/")) {
			return nil, "", fmt.Errorf("invalid GitHub skill subpath")
		}
		if fetcher == nil {
			return nil, "", errors.New("GitHub skill fetching is unavailable")
		}
		body, err := fetcher.FetchSkill(ctx, strings.Join(parts[:2], "/"), subpath)
		return body, source, err
	}

	local := strings.TrimPrefix(source, "local:")
	if local == "" {
		return nil, "", errors.New("local skill path is required")
	}
	if relative, ok := strings.CutPrefix(local, "~/"); ok {
		local = filepath.Join(home, relative)
	}
	local, err := filepath.Abs(local)
	if err != nil {
		return nil, "", err
	}
	info, err := os.Stat(local)
	if err != nil {
		return nil, "", err
	}
	if info.IsDir() {
		local = filepath.Join(local, "SKILL.md")
	}
	if filepath.Base(local) != "SKILL.md" {
		return nil, "", errors.New("local skill source must be a directory or SKILL.md")
	}
	body, err := os.ReadFile(local)
	return body, "local:" + local, err
}
