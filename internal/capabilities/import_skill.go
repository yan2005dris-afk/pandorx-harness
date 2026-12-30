package capabilities

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	maxSkillFileSize    = 4 << 20
	maxSkillPackageSize = 8 << 20
)

// SkillResource is one regular file in a standard Agent Skills directory.
type SkillResource struct {
	Content []byte
	Mode    os.FileMode
}

// SkillPackage is a SKILL.md and its supported sibling resources.
type SkillPackage struct {
	Body      []byte
	Resources map[string]SkillResource
}

// SkillFetcher retrieves a SKILL.md from a validated GitHub repository.
type SkillFetcher interface {
	FetchSkill(ctx context.Context, repository, subpath string) ([]byte, error)
}

// SkillPackageFetcher can retrieve the complete supported skill package.
type SkillPackageFetcher interface {
	FetchSkillPackage(ctx context.Context, repository, subpath string) (SkillPackage, error)
}

var githubSegment = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]*$`)

func (s *CapabilityService) ImportSkill(ctx context.Context, source, home string, fetcher SkillFetcher) (Skill, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return Skill{}, errors.New("skill source is required")
	}
	packageContent, origin, err := readSkillSource(ctx, source, home, fetcher)
	if err != nil {
		return Skill{}, err
	}
	meta, err := ParseSkillMetadata(packageContent.Body)
	if err != nil {
		return Skill{}, err
	}
	root := filepath.Join(home, ".agents", "skills")
	skill := Skill{ID: meta.Name, Description: meta.Description, Version: "1.0.0", Source: origin}
	// Validate the ID before using it as a path component.
	if err := skill.Validate(); err != nil {
		return Skill{}, err
	}
	destination := filepath.Join(root, skill.ID)
	skill.Path = filepath.Join(destination, "SKILL.md")
	// RegisterSkill rejects duplicate IDs. The exclusive mkdir also keeps an
	// existing local skill intact, including when two imports race.
	if err := os.MkdirAll(root, 0755); err != nil {
		return Skill{}, err
	}
	if err := os.Mkdir(destination, 0755); err != nil {
		return Skill{}, fmt.Errorf("create skill %q: %w", skill.ID, err)
	}
	cleanup := func(cause error) (Skill, error) {
		return Skill{}, errors.Join(cause, os.RemoveAll(destination))
	}
	if err := os.WriteFile(skill.Path, packageContent.Body, 0644); err != nil {
		return cleanup(err)
	}
	for name, resource := range packageContent.Resources {
		resourcePath := filepath.Join(destination, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(resourcePath), 0755); err != nil {
			return cleanup(err)
		}
		mode := resource.Mode.Perm()
		if mode == 0 {
			mode = 0644
		}
		if err := os.WriteFile(resourcePath, resource.Content, mode); err != nil {
			return cleanup(err)
		}
	}
	if err := s.RegisterSkill(ctx, skill); err != nil {
		return cleanup(err)
	}
	return skill, nil
}

func readSkillSource(ctx context.Context, source, home string, fetcher SkillFetcher) (SkillPackage, string, error) {
	if remote, ok := strings.CutPrefix(source, "github:"); ok {
		parts := strings.Split(remote, "/")
		if len(parts) < 2 || !githubSegment.MatchString(parts[0]) || !githubSegment.MatchString(parts[1]) {
			return SkillPackage{}, "", fmt.Errorf("expected github:owner/repo[/subpath]")
		}
		subpath := strings.Join(parts[2:], "/")
		if subpath != "" && (path.Clean(subpath) != subpath || !filepath.IsLocal(filepath.FromSlash(subpath)) ||
			strings.Contains(subpath, "\\") || strings.HasPrefix(subpath, "/")) {
			return SkillPackage{}, "", fmt.Errorf("invalid GitHub skill subpath")
		}
		if fetcher == nil {
			return SkillPackage{}, "", errors.New("GitHub skill fetching is unavailable")
		}
		var packageContent SkillPackage
		var err error
		repository := strings.Join(parts[:2], "/")
		if packageFetcher, ok := fetcher.(SkillPackageFetcher); ok {
			packageContent, err = packageFetcher.FetchSkillPackage(ctx, repository, subpath)
		} else {
			packageContent.Body, err = fetcher.FetchSkill(ctx, repository, subpath)
		}
		if err != nil {
			return SkillPackage{}, "", err
		}
		if err := validateSkillPackage(packageContent); err != nil {
			return SkillPackage{}, "", err
		}
		return packageContent, source, nil
	}

	local := strings.TrimPrefix(source, "local:")
	if local == "" {
		return SkillPackage{}, "", errors.New("local skill path is required")
	}
	if relative, ok := strings.CutPrefix(local, "~/"); ok {
		local = filepath.Join(home, relative)
	}
	local, err := filepath.Abs(local)
	if err != nil {
		return SkillPackage{}, "", err
	}
	info, err := os.Lstat(local)
	if err != nil {
		return SkillPackage{}, "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return SkillPackage{}, "", errors.New("local skill source must not be a symlink")
	}
	if info.IsDir() {
		local = filepath.Join(local, "SKILL.md")
	} else if !info.Mode().IsRegular() {
		return SkillPackage{}, "", errors.New("local skill source must be a regular SKILL.md or directory")
	}
	if filepath.Base(local) != "SKILL.md" {
		return SkillPackage{}, "", errors.New("local skill source must be a directory or SKILL.md")
	}
	packageContent, err := readSkillDirectory(filepath.Dir(local))
	return packageContent, "local:" + local, err
}

// ReadSkillResources reads and validates the supported resources beside a
// catalogued SKILL.md. It applies the same size and symlink rules as import.
func ReadSkillResources(skillPath string) (map[string]SkillResource, error) {
	packageContent, err := readSkillDirectory(filepath.Dir(skillPath))
	if err != nil {
		return nil, err
	}
	return packageContent.Resources, nil
}

func readSkillDirectory(dir string) (SkillPackage, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return SkillPackage{}, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return SkillPackage{}, errors.New("skill directory must be a regular directory, not a symlink")
	}
	body, err := readSkillFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return SkillPackage{}, err
	}
	packageContent := SkillPackage{Body: body, Resources: make(map[string]SkillResource)}
	totalSize := len(body)
	for _, top := range []string{"scripts", "references", "assets"} {
		resourceRoot := filepath.Join(dir, top)
		info, err := os.Lstat(resourceRoot)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return SkillPackage{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return SkillPackage{}, fmt.Errorf("skill resource directory %q must be a regular directory", top)
		}
		err = filepath.WalkDir(resourceRoot, func(file string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			info, err := os.Lstat(file)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("skill resources must not contain symlinks: %s", file)
			}
			if info.IsDir() {
				return nil
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("skill resource is not a regular file: %s", file)
			}
			if info.Size() > maxSkillFileSize {
				return fmt.Errorf("skill resource %q exceeds 4 MiB", file)
			}
			if info.Size() > int64(maxSkillPackageSize-totalSize) {
				return fmt.Errorf("skill package exceeds the 8 MiB limit at %s", file)
			}
			relative, err := filepath.Rel(dir, file)
			if err != nil {
				return err
			}
			resourcePath := filepath.ToSlash(relative)
			content, err := readSkillFile(file)
			if err != nil {
				return fmt.Errorf("read skill resource %q: %w", resourcePath, err)
			}
			totalSize += len(content)
			if totalSize > maxSkillPackageSize {
				return fmt.Errorf("skill package exceeds the 8 MiB limit at %s", file)
			}
			packageContent.Resources[resourcePath] = SkillResource{Content: content, Mode: info.Mode().Perm()}
			return nil
		})
		if err != nil {
			return SkillPackage{}, err
		}
	}
	if err := validateSkillPackage(packageContent); err != nil {
		return SkillPackage{}, err
	}
	return packageContent, nil
}

func readSkillFile(file string) ([]byte, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("skill files must be regular files: %s", file)
	}
	if info.Size() > maxSkillFileSize {
		return nil, fmt.Errorf("skill file %q exceeds 4 MiB", file)
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, maxSkillFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxSkillFileSize {
		return nil, fmt.Errorf("skill file %q exceeds 4 MiB", file)
	}
	return content, nil
}

func validateSkillPackage(packageContent SkillPackage) error {
	if len(packageContent.Body) > maxSkillFileSize {
		return errors.New("SKILL.md exceeds 4 MiB")
	}
	total := len(packageContent.Body)
	for name, resource := range packageContent.Resources {
		if err := ValidateSkillResourcePath(name); err != nil {
			return err
		}
		if len(resource.Content) > maxSkillFileSize {
			return fmt.Errorf("skill resource %q exceeds 4 MiB", name)
		}
		total += len(resource.Content)
	}
	if total > maxSkillPackageSize {
		return errors.New("skill package exceeds 8 MiB")
	}
	return nil
}

// ValidateSkillResourcePath rejects resource names outside the supported
// relative scripts/, references/, and assets/ directories.
func ValidateSkillResourcePath(name string) error {
	if strings.Contains(name, "\\") || path.Clean(name) != name || !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("invalid skill resource path %q", name)
	}
	parts := strings.Split(name, "/")
	if len(parts) < 2 || (parts[0] != "scripts" && parts[0] != "references" && parts[0] != "assets") {
		return fmt.Errorf("skill resource %q is outside scripts/, references/, and assets/", name)
	}
	return nil
}
