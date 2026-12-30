package skills

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/agents"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
)

// agentPlan is what the apply knows about one agent: how it finds a skill
// and where it is allowed to write.
type agentPlan struct {
	id agents.AgentID

	// mechanism is how this agent finds a skill.
	mechanism mechanism

	// root is the configuration root of the agent, with the relocation
	// variable applied.
	root string

	// home is the home directory of the person.
	home string

	// canonicalRoot is the directory of the shared canonical layer.
	canonicalRoot string

	// locations are the locations of the agent with their paths resolved.
	locations []agents.ResolvedLocation
}

// publishedBody is a skill whose body is in the canonical layer.
type publishedBody struct {
	id string

	// body is what the file holds.
	body skillBody

	// source is where the body came from.
	source string

	// record is what the manifest says about the canonical.
	record agents.CanonicalSkill

	// action is what happened with the body.
	action        string
	backupWritten bool
}

// planFor builds the plan of an agent.
//
// An agent the registry does not know, or one the apply does not know how
// to publish to, is not an error of the machine: it is reported and the
// other agents go on.
func (s *Service) planFor(id agents.AgentID, home string) (agentPlan, error) {
	descriptor, ok := s.descriptorFor(id)
	if !ok {
		return agentPlan{}, fmt.Errorf("the registry does not know the agent %q", id)
	}
	mech, ok := mechanisms[id]
	if !ok {
		return agentPlan{}, fmt.Errorf("the apply does not know how to publish skills to %q", id)
	}

	envValue := ""
	if descriptor.Root.EnvVar != "" {
		envValue = s.env.Env(descriptor.Root.EnvVar)
	}

	return agentPlan{
		id:            id,
		mechanism:     mech,
		root:          agents.ResolveRoot(descriptor.Root, home, envValue),
		home:          home,
		canonicalRoot: filepath.Join(home, filepath.FromSlash(canonicalDirName)),
		locations:     agents.ResolveLocations(descriptor, home, "", envValue),
	}, nil
}

// descriptorFor returns the descriptor of an agent.
func (s *Service) descriptorFor(id agents.AgentID) (agents.Descriptor, bool) {
	for _, descriptor := range s.agents {
		if descriptor.ID == id {
			return descriptor, true
		}
	}
	return agents.Descriptor{}, false
}

// assertWritable says whether the agent may be written in this path.
//
// The registry is the source of truth. A destination that is not inside a
// writable location of the agent is not a destination at all, and one that
// is inside a location of kind state is the one mistake this slice cannot
// make: those locations hold the credentials of the person.
func (p agentPlan) assertWritable(path string) error {
	for _, location := range p.locations {
		if location.Kind == agents.LocationState && within(location.Path, path) {
			return fmt.Errorf("%s is inside a location of kind state of %s", path, p.id)
		}
	}
	for _, location := range p.locations {
		if location.Writable && within(location.Path, path) {
			return nil
		}
	}
	return fmt.Errorf("%s is not inside a writable location of %s", path, p.id)
}

// assertNotState says whether the path is outside every location of kind
// state of every agent.
//
// The canonical layer is shared by all of them, so it is checked against
// all of them: a body that landed inside the credentials of an agent would
// be read by nobody and copied by whoever finds it.
func (s *Service) assertNotState(home, path string) error {
	for _, descriptor := range s.agents {
		for _, location := range agents.ResolveLocations(descriptor, home, "", "") {
			if location.Kind == agents.LocationState && within(location.Path, path) {
				return fmt.Errorf("%s is inside a location of kind state of %s", path, descriptor.ID)
			}
		}
	}
	return nil
}

// assertNotStateInProject says whether the path is outside every location of
// kind state of every agent, with the project known.
//
// The file of the project is a file the team shares: it is checked against
// the locations of the project, because that is where it lives.
func (s *Service) assertNotStateInProject(home, project, path string) error {
	for _, descriptor := range s.agents {
		for _, location := range agents.ResolveLocations(descriptor, home, project, "") {
			if location.Kind == agents.LocationState && within(location.Path, path) {
				return fmt.Errorf("%s is inside a location of kind state of %s", path, descriptor.ID)
			}
		}
	}
	return nil
}

// within says whether a path is a directory or something under it.
//
// The match is on a path boundary and not on a string prefix: ~/.claude
// is not the parent of ~/.claude.json.
func within(directory, path string) bool {
	if directory == path {
		return true
	}
	return strings.HasPrefix(path, directory+string(filepath.Separator))
}

// canonicalSkillDirName maps a skill identifier (including modular pandorx:<subcommand>
// identifiers) to its canonical directory name under ~/.agents/skills.
//
// Modular pandorx skills (`pandorx:delegate`, `pandorx:status`, etc.) use a
// hyphenated directory (`pandorx-delegate`, `pandorx-status`, etc.) so they
// remain portable across filesystems and agent symlink/index conventions.
func canonicalSkillDirName(id string) string {
	return strings.ReplaceAll(id, ":", "-")
}

// matchesSkillName reports whether the frontmatter name of a skill matches the
// skill identifier or its canonical directory name.
func matchesSkillName(frontmatterName, target string) bool {
	if frontmatterName == target {
		return true
	}
	return canonicalSkillDirName(frontmatterName) == canonicalSkillDirName(target)
}

// publishCanonical writes the body of a skill in the shared canonical
// layer, when the apply may write it.
//
// The canonical layer is shared with the person: ~/.agents/skills holds
// the skills the user installed too. A body that is already there and is
// not pandorx's is compared with the body that would be written — the same
// bytes mean there is nothing to do, and different bytes mean a conflict
// that is reported instead of resolved.
func (s *Service) publishCanonical(req Request, root, id string, body skillBody, source string, previous *agents.CanonicalSkill, undo *undoList) (*publishedBody, error) {
	if !safeCanonicalSkillID(id) {
		return nil, conflict{reason: fmt.Sprintf("the skill ID %q is not a safe canonical path", id)}
	}
	home := filepath.Dir(filepath.Dir(root))
	dirName := canonicalSkillDirName(id)
	path := filepath.Join(root, dirName, "SKILL.md")
	if err := assertNoSymlinkPath(home, filepath.Dir(path)); err != nil {
		return nil, conflict{reason: fmt.Sprintf("the canonical directory for %q is unsafe: %v", id, err)}
	}
	record := agents.CanonicalSkill{
		ID:     id,
		Path:   path,
		Source: source,
		Digest: body.Digest,
	}
	if previous != nil {
		record.BackupPath = previous.BackupPath
		record.BackupDigest = previous.BackupDigest
	}
	published := &publishedBody{id: id, body: body, source: source, record: record}
	finish := func(result *publishedBody) (*publishedBody, error) {
		if err := s.publishCanonicalResources(req, home, filepath.Dir(path), body.Resources, undo); err != nil {
			return nil, err
		}
		return result, nil
	}

	info, statErr := os.Lstat(path)
	if statErr == nil && !info.Mode().IsRegular() {
		return nil, conflict{reason: fmt.Sprintf("the canonical body at %s is not a regular file", path)}
	}
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect the body at %s: %w", path, statErr)
	}
	existing, err := os.ReadFile(path)
	switch {
	case err == nil:
		current := digest(existing)
		if previous == nil {
			// The layer is shared: a body that is already there and
			// holds the same bytes needs no writing.
			if current == body.Digest {
				published.record.Created = false
				published.action = ActionAdopted
				return finish(published)
			}
			if req.AdoptPandorxSkills && isPandorxBuiltinSkill(id, source) {
				adopted, err := s.adoptCanonical(req, home, root, path, existing, published, undo)
				if err != nil {
					return nil, err
				}
				return finish(adopted)
			}
			return nil, conflict{reason: fmt.Sprintf("the body at %s is already there and it is not the one this skill names", path)}
		}
		if previous.Digest != current {
			if id == "rtk" && filepath.Clean(source) == path && current == body.Digest {
				// The canonical rtk body is also its local override. An
				// edited body is now user-owned and must survive removal.
				published.action = ActionAdopted
				return finish(published)
			}
			if req.AdoptPandorxSkills && previous.BackupPath == "" && isPandorxBuiltinSkill(id, source) {
				adopted, err := s.adoptCanonical(req, home, root, path, existing, published, undo)
				if err != nil {
					return nil, err
				}
				return finish(adopted)
			}
			return nil, conflict{reason: fmt.Sprintf("the body at %s was changed outside pandorx and it is not overwritten", path)}
		}
		published.record.Created = previous.Created
		if current == body.Digest {
			published.action = ActionUnchanged
			return finish(published)
		}
		if req.DryRun {
			published.action = ActionWritten
			return finish(published)
		}
		if err := writeFileAtomic(path, body.Content); err != nil {
			return nil, fmt.Errorf("write the body of %q: %w", id, err)
		}
		undo.add(func() error { return writeFileAtomic(path, existing) })
		published.action = ActionWritten
		return finish(published)
	case errors.Is(err, os.ErrNotExist):
		published.record.Created = true
		if req.DryRun {
			published.action = ActionWritten
			return finish(published)
		}
		if err := writeFileAtomic(path, body.Content); err != nil {
			return nil, fmt.Errorf("write the body of %q: %w", id, err)
		}
		undo.add(func() error { return removeFile(path) })
		published.action = ActionWritten
		return finish(published)
	default:
		return nil, fmt.Errorf("read the body at %s: %w", path, err)
	}
}

func (s *Service) publishCanonicalResources(req Request, home, root string, resources map[string]capabilities.SkillResource, undo *undoList) error {
	for name, resource := range resources {
		if err := capabilities.ValidateSkillResourcePath(name); err != nil {
			return conflict{reason: err.Error()}
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		if !within(root, path) {
			return conflict{reason: fmt.Sprintf("skill resource %q escapes its canonical directory", name)}
		}
		if err := assertNoSymlinkPath(home, path); err != nil {
			return conflict{reason: fmt.Sprintf("skill resource %q has an unsafe path: %v", name, err)}
		}
		info, err := os.Lstat(path)
		if err == nil {
			if !info.Mode().IsRegular() {
				return conflict{reason: fmt.Sprintf("skill resource at %s is not a regular file", path)}
			}
			existing, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("read skill resource at %s: %w", path, err)
			}
			if !bytes.Equal(existing, resource.Content) {
				return conflict{reason: fmt.Sprintf("skill resource at %s differs and is not overwritten", path)}
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect skill resource at %s: %w", path, err)
		}
		if req.DryRun {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("create skill resource directory: %w", err)
		}
		if err := assertNoSymlinkPath(home, path); err != nil {
			return conflict{reason: fmt.Sprintf("skill resource %q has an unsafe path: %v", name, err)}
		}
		mode := resource.Mode.Perm()
		if mode == 0 {
			mode = 0o644
		}
		if err := writeResourceAtomic(path, resource.Content, mode); err != nil {
			return fmt.Errorf("write skill resource %q: %w", name, err)
		}
		undo.add(func() error { return removeResourceFile(path, root) })
	}
	return nil
}

func writeResourceAtomic(path string, content []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".pandorx-resource-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode.Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Link(tmpPath, path)
}

func removeResourceFile(path, root string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for dir := filepath.Dir(path); dir != root && within(root, dir); dir = filepath.Dir(dir) {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			break
		}
		if err := os.Remove(dir); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			return err
		}
	}
	return nil
}

func (s *Service) adoptCanonical(req Request, home, root, path string, existing []byte, published *publishedBody, undo *undoList) (*publishedBody, error) {
	previousBody, err := parseSkill(existing)
	if err != nil {
		return nil, conflict{reason: fmt.Sprintf("the existing body at %s cannot be adopted: %v", path, err)}
	}
	if !matchesSkillName(previousBody.Name, published.id) {
		return nil, conflict{reason: fmt.Sprintf("the existing body at %s names %q, not %q", path, previousBody.Name, published.id)}
	}

	backupDigest := digest(existing)
	backupPath := backupPathForDigest(root, published.id, backupDigest)
	if backupPath == "" {
		return nil, fmt.Errorf("the backup digest of %q is invalid", published.id)
	}
	if err := s.assertNotState(home, backupPath); err != nil {
		return nil, err
	}
	backupDir := filepath.Dir(backupPath)
	if err := assertNoSymlinkPath(home, backupDir); err != nil {
		return nil, fmt.Errorf("the backup directory of %q is unsafe: %w", published.id, err)
	}
	if !req.DryRun {
		if err := os.MkdirAll(backupDir, 0o700); err != nil {
			return nil, fmt.Errorf("create the backup directory of %q: %w", published.id, err)
		}
		dirInfo, err := os.Lstat(backupDir)
		if err != nil {
			return nil, fmt.Errorf("inspect the backup directory of %q: %w", published.id, err)
		}
		if !dirInfo.IsDir() {
			return nil, fmt.Errorf("the backup directory of %q is not a directory", published.id)
		}
		if err := os.Chmod(backupDir, 0o700); err != nil {
			return nil, fmt.Errorf("restrict the backup directory of %q: %w", published.id, err)
		}
	}

	info, err := os.Lstat(backupPath)
	backupExists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect the backup of %q: %w", published.id, err)
	}
	if backupExists {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("the backup path for %q is not a regular file", published.id)
		}
		backup, err := os.ReadFile(backupPath)
		if err != nil {
			return nil, fmt.Errorf("read the backup of %q: %w", published.id, err)
		}
		if digest(backup) != backupDigest {
			return nil, fmt.Errorf("the existing backup of %q does not match its digest", published.id)
		}
		if !req.DryRun && info.Mode().Perm() != 0o600 {
			if err := writePrivateFileAtomic(backupPath, backup); err != nil {
				return nil, fmt.Errorf("restrict the existing backup of %q: %w", published.id, err)
			}
			published.backupWritten = true
		}
	} else if !req.DryRun {
		if err := writePrivateFileAtomic(backupPath, existing); err != nil {
			return nil, fmt.Errorf("write the backup of %q: %w", published.id, err)
		}
		published.backupWritten = true
		undo.add(func() error {
			current, err := os.ReadFile(path)
			if err != nil || digest(current) != backupDigest {
				return nil
			}
			return removeFile(backupPath)
		})
		backup, err := os.ReadFile(backupPath)
		if err != nil {
			return nil, fmt.Errorf("verify the backup of %q: %w", published.id, err)
		}
		if digest(backup) != backupDigest {
			return nil, fmt.Errorf("the backup of %q does not match the original body", published.id)
		}
	} else {
		published.backupWritten = true
	}

	published.record.BackupPath = backupPath
	published.record.BackupDigest = backupDigest
	published.record.Created = false
	if !req.DryRun {
		if err := writeFileAtomic(path, published.body.Content); err != nil {
			return nil, fmt.Errorf("publish the adopted body of %q: %w", published.id, err)
		}
		undo.add(func() error { return writeFileAtomic(path, existing) })
	}
	published.action = ActionAdopted
	return published, nil
}

func isPandorxBuiltinSkill(id, source string) bool {
	if (id != "pandorx" && !strings.HasPrefix(id, "pandorx:")) || source != "builtin:"+id {
		return false
	}
	_, ok := capabilities.BuiltinSkillBodyForMode(id, true)
	return ok
}

func backupPathForDigest(root, id, backupDigest string) string {
	name := canonicalSkillDirName(id)
	if !safeCanonicalSkillID(id) {
		return ""
	}
	suffix := strings.TrimPrefix(backupDigest, "sha256:")
	if len(suffix) != 64 {
		return ""
	}
	for _, char := range suffix {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return ""
		}
	}
	return filepath.Join(root, ".pandorx-backups", name+"-"+suffix+".bak")
}

// publishForAgent publishes a skill for one agent.
func (s *Service) publishForAgent(req Request, plan agentPlan, body *publishedBody, previous *agents.PublishedAgent, index *agents.IndexFile, undo *undoList) (*Publication, error) {
	switch plan.mechanism.kind {
	case agents.PublishedNative:
		// The agent scans the shared layer: the canonical file is the
		// destination and there is nothing else to write.
		if err := plan.assertWritable(body.record.Path); err != nil {
			return nil, err
		}
		return &Publication{
			Agent:     plan.id,
			Skill:     body.id,
			Mechanism: agents.PublishedNative,
			Target:    body.record.Path,
			Action:    body.action,
		}, nil
	case agents.PublishedSymlink:
		return s.publishSymlink(req, plan, body, undo)
	case agents.PublishedIndex:
		return s.publishIndex(req, plan, body, previous, index, undo)
	default:
		return nil, fmt.Errorf("the apply does not know the mechanism %q", plan.mechanism.kind)
	}
}

// publishSymlink writes the link that points at the canonical body.
//
// The link is relative: a link that names an absolute path does not survive
// a move of the home, and one that points at .pandorx arrives broken at
// the team.
func (s *Service) publishSymlink(req Request, plan agentPlan, body *publishedBody, undo *undoList) (*Publication, error) {
	dirName := canonicalSkillDirName(body.id)
	link := filepath.Join(plan.root, plan.mechanism.skillsDir, dirName)
	canonical := filepath.Dir(body.record.Path)

	if err := plan.assertWritable(link); err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(filepath.Dir(link), canonical)
	if err != nil {
		return nil, fmt.Errorf("the link to %q cannot be written: %w", body.id, err)
	}
	if strings.Contains(relative, ".."+string(filepath.Separator)+".pandorx") {
		return nil, fmt.Errorf("the link to %q would point at .pandorx", body.id)
	}

	publication := &Publication{
		Agent:     plan.id,
		Skill:     body.id,
		Mechanism: agents.PublishedSymlink,
		Target:    link,
	}

	info, err := os.Lstat(link)
	switch {
	case err == nil:
		if info.Mode()&os.ModeSymlink == 0 {
			return nil, conflict{reason: fmt.Sprintf("the path %s is already there and it is not a link", link)}
		}
		target, err := os.Readlink(link)
		if err != nil {
			return nil, fmt.Errorf("read the link %s: %w", link, err)
		}
		resolved := target
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(filepath.Dir(link), resolved)
		}
		if filepath.Clean(resolved) != filepath.Clean(canonical) {
			return nil, conflict{reason: fmt.Sprintf("the link %s points somewhere else", link)}
		}
		publication.Action = ActionUnchanged
		return publication, nil
	case errors.Is(err, os.ErrNotExist):
		publication.Action = ActionWritten
		if req.DryRun {
			return publication, nil
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			return nil, fmt.Errorf("create the directory of the link %s: %w", link, err)
		}
		if err := os.Symlink(relative, link); err != nil {
			return nil, fmt.Errorf("write the link %s: %w", link, err)
		}
		undo.add(func() error {
			if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		})
		return publication, nil
	default:
		return nil, fmt.Errorf("inspect the link %s: %w", link, err)
	}
}

// reconcileIndexIncludeOnly rewrites the include_only list of the index
// entry that points at the canonical layer to the skills that are still
// active for the agent, and removes the entry when none are.
func (s *Service) reconcileIndexIncludeOnly(req Request, plan agentPlan, index *agents.IndexFile, active []string, undo *undoList) (*agents.IndexFile, error) {
	normalizedActive := make([]string, 0, len(active))
	for _, id := range active {
		normalizedActive = append(normalizedActive, canonicalSkillDirName(id))
	}
	active = normalizedActive
	indexPath := filepath.Join(plan.home, filepath.FromSlash(plan.mechanism.indexFile))
	document, entries, existed, original, err := readIndex(indexPath)
	if err != nil {
		return nil, err
	}
	kept := make([]json.RawMessage, 0, len(entries))
	reconciled := &agents.IndexFile{Path: indexPath, Created: index.Created, Entries: []agents.IndexEntry{}}
	found := false
	for _, raw := range entries {
		var entry indexEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			kept = append(kept, raw)
			continue
		}
		if entry.Path != plan.canonicalRoot {
			kept = append(kept, raw)
			continue
		}
		found = true
		if len(active) == 0 {
			continue
		}
		newEntry := agents.IndexEntry{Path: entry.Path, IncludeOnly: active}
		encoded, err := json.Marshal(newEntry)
		if err != nil {
			return nil, err
		}
		kept = append(kept, encoded)
		reconciled.Entries = append(reconciled.Entries, newEntry)
	}
	if found {
		if !req.DryRun {
			if err := writeIndex(indexPath, document, kept); err != nil {
				return nil, err
			}
			undo.add(func() error { return writeFileAtomic(indexPath, original) })
			reconciled.Created = existed || index.Created
			if len(reconciled.Entries) == 0 && index.Created {
				if err := os.Remove(indexPath); err != nil && !errors.Is(err, os.ErrNotExist) {
					return nil, err
				}
			}
		}
	}
	return reconciled, nil
}

// indexEntry is one entry of an index file, as it is read.
type indexEntry struct {
	Path        string   `json:"path"`
	IncludeOnly []string `json:"include_only,omitempty"`
	Exclude     []string `json:"exclude,omitempty"`
}

// publishIndex writes the entry that names the canonical body.
//
// The index file belongs to the agent and to the tools that share it, so
// pandorx only touches its own entry: every other key and every other
// entry is carried over untouched.
func (s *Service) publishIndex(req Request, plan agentPlan, body *publishedBody, previous *agents.PublishedAgent, index *agents.IndexFile, undo *undoList) (*Publication, error) {
	indexPath := filepath.Join(plan.home, filepath.FromSlash(plan.mechanism.indexFile))
	if err := plan.assertWritable(indexPath); err != nil {
		return nil, err
	}
	entry := agents.IndexEntry{Path: plan.canonicalRoot, IncludeOnly: []string{canonicalSkillDirName(body.id)}}

	document, entries, existed, original, err := readIndex(indexPath)
	if err != nil {
		return nil, err
	}

	// The entries pandorx wrote before, and whether the file is its own.
	wroteBefore := map[string]bool{}
	createdBefore := false
	if previous != nil && previous.Index != nil {
		for _, written := range previous.Index.Entries {
			wroteBefore[indexKey(written)] = true
		}
		createdBefore = previous.Index.Created
	}
	if index != nil {
		index.Path = indexPath
		index.Created = createdBefore || !existed
	}

	publication := &Publication{
		Agent:     plan.id,
		Skill:     body.id,
		Mechanism: agents.PublishedIndex,
		Target:    indexPath,
	}

	for i, raw := range entries {
		var existing indexEntry
		if err := json.Unmarshal(raw, &existing); err != nil {
			continue
		}
		if existing.Path != entry.Path {
			continue
		}
		// Found the entry pandorx owns for this canonical root. Merge the
		// skill into include_only instead of treating a different skill as
		// a conflict: several skills share one index entry per canonical
		// layer, and the entry must name all of them.
		merged := mergeStrings(existing.IncludeOnly, entry.IncludeOnly)
		mergedEntry := agents.IndexEntry{Path: existing.Path, IncludeOnly: merged}
		if sameStrings(merged, existing.IncludeOnly) {
			publication.Action = ActionUnchanged
			if index != nil && (wroteBefore[indexKey(entry)] || wroteBefore[indexKey(mergedEntry)] || hasEntryForPath(index.Entries, existing.Path)) {
				index.Entries = upsertEntryByPath(index.Entries, mergedEntry)
			}
			return publication, nil
		}
		encoded, err := json.Marshal(mergedEntry)
		if err != nil {
			return nil, fmt.Errorf("encode the merged entry of %q: %w", body.id, err)
		}
		entries[i] = encoded
		publication.Action = ActionWritten
		if req.DryRun {
			if index != nil {
				index.Entries = upsertEntryByPath(index.Entries, mergedEntry)
			}
			return publication, nil
		}
		if err := writeIndex(indexPath, document, entries); err != nil {
			return nil, fmt.Errorf("write the index %s: %w", indexPath, err)
		}
		if index != nil {
			index.Entries = upsertEntryByPath(index.Entries, mergedEntry)
		}
		if !existed {
			undo.add(func() error {
				if err := os.Remove(indexPath); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
				return nil
			})
		} else {
			undo.add(func() error { return writeFileAtomic(indexPath, original) })
		}
		return publication, nil
	}

	publication.Action = ActionWritten
	if req.DryRun {
		if index != nil {
			index.Entries = appendEntry(index.Entries, entry)
		}
		return publication, nil
	}

	encoded, err := json.Marshal(entry)
	if err != nil {
		return nil, fmt.Errorf("encode the entry of %q: %w", body.id, err)
	}
	if err := writeIndex(indexPath, document, append(entries, encoded)); err != nil {
		return nil, fmt.Errorf("write the index %s: %w", indexPath, err)
	}
	if index != nil {
		index.Entries = appendEntry(index.Entries, entry)
	}
	if !existed {
		undo.add(func() error {
			if err := os.Remove(indexPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		})
	} else {
		undo.add(func() error { return writeFileAtomic(indexPath, original) })
	}
	return publication, nil
}

// indexKey identifies an entry of an index file.
func indexKey(entry agents.IndexEntry) string {
	return entry.Path + "\x00" + strings.Join(entry.IncludeOnly, "\x00")
}

// appendEntry adds an entry to a list, when it is not already there.
func appendEntry(entries []agents.IndexEntry, entry agents.IndexEntry) []agents.IndexEntry {
	for _, existing := range entries {
		if indexKey(existing) == indexKey(entry) {
			return entries
		}
	}
	return append(entries, entry)
}

// hasEntryForPath reports whether entries already holds an entry for path.
func hasEntryForPath(entries []agents.IndexEntry, path string) bool {
	for _, existing := range entries {
		if existing.Path == path {
			return true
		}
	}
	return false
}

// upsertEntryByPath replaces an existing entry for entry.Path or appends it.
func upsertEntryByPath(entries []agents.IndexEntry, entry agents.IndexEntry) []agents.IndexEntry {
	for i, existing := range entries {
		if existing.Path == entry.Path {
			entries[i] = entry
			return entries
		}
	}
	return append(entries, entry)
}

// publicationRecord is what the manifest says about a published skill.
func publicationRecord(publication *Publication, body *publishedBody) agents.PublishedSkill {
	return agents.PublishedSkill{
		ID:     publication.Skill,
		Target: publication.Target,
		Kind:   publication.Mechanism,
		Source: body.record.Path,
		Digest: body.record.Digest,
		// A link that pandorx wrote is undone by removing it. A body
		// that was already in the shared layer is left alone.
		Created: publication.Mechanism == agents.PublishedSymlink,
	}
}

// readIndex reads an index file.
//
// The file may not exist: an agent that has no index yet gets one. A file
// that exists and does not parse is an error, because writing over it
// would throw away whatever it held.
func readIndex(path string) (map[string]json.RawMessage, []json.RawMessage, bool, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]json.RawMessage{}, nil, false, nil, nil
		}
		return nil, nil, false, nil, fmt.Errorf("read the index %s: %w", path, err)
	}

	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, nil, true, nil, fmt.Errorf("the index %s does not parse: %w", path, err)
	}
	if document == nil {
		document = map[string]json.RawMessage{}
	}

	var entries []json.RawMessage
	if rawEntries, ok := document["entries"]; ok {
		if err := json.Unmarshal(rawEntries, &entries); err != nil {
			return nil, nil, true, nil, fmt.Errorf("the entries of %s do not parse: %w", path, err)
		}
	}
	return document, entries, true, raw, nil
}

// writeIndex writes an index file with the entries it holds.
//
// Every key of the document that is not the list of entries is carried
// over: the file belongs to the agent, and pandorx only owns the entries
// it wrote.
func writeIndex(path string, document map[string]json.RawMessage, entries []json.RawMessage) error {
	encoded, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	document["entries"] = encoded
	payload, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(payload, '\n'))
}

// sameStrings says whether two lists hold the same strings in the same
// order.
func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// mergeStrings returns the union of a and b, preserving the order of a and
// appending the elements of b that are not already in a. No duplicates.
func mergeStrings(a, b []string) []string {
	seen := make(map[string]bool, len(a))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range b {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
