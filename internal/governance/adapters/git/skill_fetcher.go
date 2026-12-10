package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
)

type SkillFetcherGit struct{}

var _ manage_capabilities.SkillFetcher = SkillFetcherGit{}

func (SkillFetcherGit) FetchSkill(ctx context.Context, repository, subpath string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "pandorx-skill-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, "git", "-c", "core.hooksPath="+os.DevNull,
		"clone", "--quiet", "--no-checkout", "--depth=1", "--", "https://github.com/"+repository+".git", dir)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("download skill from GitHub: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return skillFromTree(ctx, dir, subpath)
}

func skillFromTree(ctx context.Context, dir, subpath string) ([]byte, error) {
	if subpath != "" && path.Base(subpath) != "SKILL.md" {
		subpath = path.Join(subpath, "SKILL.md")
	}
	tree, err := exec.CommandContext(ctx, "git", "-C", dir, "ls-tree", "-rz", "HEAD").Output()
	if err != nil {
		return nil, fmt.Errorf("list GitHub repository: %w", err)
	}
	var blob string
	for _, record := range bytes.Split(tree, []byte{0}) {
		info, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(info)
		if !ok || len(fields) != 3 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
			continue
		}
		if path.Base(name) != "SKILL.md" || (subpath != "" && name != subpath) {
			continue
		}
		if blob != "" {
			return nil, errors.New("repository contains multiple skills; specify a subpath")
		}
		blob = fields[2]
	}
	if blob == "" {
		return nil, errors.New("repository does not contain a SKILL.md at the requested source")
	}
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "cat-file", "blob", blob)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	const maxSkillSize = 1 << 20
	body, readErr := io.ReadAll(io.LimitReader(out, maxSkillSize+1))
	_ = out.Close()
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if len(body) > maxSkillSize {
		return nil, errors.New("SKILL.md exceeds 1 MiB")
	}
	return body, waitErr
}
