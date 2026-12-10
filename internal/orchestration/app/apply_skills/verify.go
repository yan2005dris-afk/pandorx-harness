package apply_skills

import (
	"context"
	"encoding/json"
	"fmt"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	fsadapter "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Verification is what the verification found.
//
// It is the answer to a question the person can ask at any time: is the
// machine in the state the manifest describes?
type Verification struct {
	// OK are the checks that passed.
	OK []string `json:"ok"`

	// Problems are the checks that failed, and what is wrong.
	Problems []Problem `json:"problems"`
}

// Problem is a check that failed.
type Problem struct {
	// Check says what was verified.
	Check string `json:"check"`

	// Target is what the problem is about.
	Target string `json:"target,omitempty"`

	// Reason says what is wrong.
	Reason string `json:"reason"`
}

// The checks of the verification.
const (
	// CheckStructural says that what the manifest lists is really there.
	CheckStructural = "structural"

	// CheckAgent says that what was written is in a place the agent reads.
	CheckAgent = "agent"

	// CheckContent says that what was published is a valid skill.
	CheckContent = "content"

	// CheckIntact says that nothing of somebody else was touched.
	CheckIntact = "intact"
)

// Verify checks that what the manifest says is published is really there.
//
// The verification is read-only: it looks at the disk and at the manifest,
// and it says what it finds. It never repairs anything: a machine that
// drifted is a decision for the person, not something to fix behind their
// back.
func (s *Service) Verify(ctx context.Context) (*Verification, error) {
	manifest, _, err := s.manifest.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the manifest: %w", err)
	}
	home, err := s.env.HomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}

	out := &Verification{}
	for _, record := range manifest.Global.Canonical {
		out.checkCanonical(record)
	}
	for id, agent := range manifest.Global.Published {
		plan, err := s.planFor(id, home)
		if err != nil {
			out.problem(CheckAgent, string(id), err.Error())
			continue
		}
		for _, skill := range agent.Skills {
			out.checkSkill(plan, skill)
		}
		if agent.Index != nil {
			out.checkIndex(agent.Index)
		}
		for _, server := range agent.MCPServers {
			out.checkMCPServer(plan, server)
		}
	}
	return out, nil
}

// checkCanonical checks that the body is there, that nobody changed it, and
// that it is a skill the agents recognize.
func (v *Verification) checkCanonical(record agents.CanonicalSkill) {
	content, err := os.ReadFile(record.Path)
	if err != nil {
		v.problem(CheckStructural, record.Path, "the body is not there: "+err.Error())
		return
	}
	if record.Digest != "" && digest(content) != record.Digest {
		v.problem(CheckIntact, record.Path, "the body was changed outside pandorx")
		return
	}
	body, err := parseSkill(content)
	if err != nil {
		v.problem(CheckContent, record.Path, err.Error())
		return
	}
	directory := filepath.Base(filepath.Dir(record.Path))
	if !matchesSkillName(body.Name, directory) {
		v.problem(CheckContent, record.Path,
			fmt.Sprintf("the body names the skill %q and the directory is named %q", body.Name, directory))
		return
	}
	v.ok(fmt.Sprintf("the body of %s is there and it is a valid skill", record.ID))
}

// checkSkill checks the reference of one skill in one agent.
func (v *Verification) checkSkill(plan agentPlan, skill agents.PublishedSkill) {
	// The destination has to be in a place the agent reads, and it has to
	// be outside every location of kind state.
	if err := plan.assertWritable(skill.Target); err != nil {
		v.problem(CheckIntact, skill.Target, err.Error())
	}
	switch skill.Kind {
	case agents.PublishedSymlink:
		info, err := os.Lstat(skill.Target)
		if err != nil {
			v.problem(CheckStructural, skill.Target, "the link is not there: "+err.Error())
			return
		}
		if info.Mode()&os.ModeSymlink == 0 {
			v.problem(CheckStructural, skill.Target, "the path is not a link anymore")
			return
		}
		resolved, err := filepath.EvalSymlinks(skill.Target)
		if err != nil {
			v.problem(CheckStructural, skill.Target, "the link points to nothing: "+err.Error())
			return
		}
		if filepath.Clean(resolved) != filepath.Clean(filepath.Dir(skill.Source)) {
			v.problem(CheckStructural, skill.Target,
				fmt.Sprintf("the link points at %q and it should point at %q", resolved, filepath.Dir(skill.Source)))
			return
		}
		v.ok(fmt.Sprintf("%s has the link of %s", plan.id, skill.ID))
	case agents.PublishedNative:
		// The body is the canonical, and the canonical loop checked it.
		v.ok(fmt.Sprintf("%s reads the body of %s", plan.id, skill.ID))
	case agents.PublishedIndex:
		// The index is checked apart: it is shared by all the skills of
		// the agent.
		v.ok(fmt.Sprintf("%s finds %s through its index", plan.id, skill.ID))
	}
}

// checkIndex checks that the entries pandorx wrote are still in the index of
// the agent.
func (v *Verification) checkIndex(index *agents.IndexFile) {
	_, entries, existed, _, err := readIndex(index.Path)
	if err != nil {
		v.problem(CheckStructural, index.Path, err.Error())
		return
	}
	if !existed {
		v.problem(CheckStructural, index.Path, "the index is not there")
		return
	}
	for _, written := range index.Entries {
		found := false
		for _, raw := range entries {
			var entry indexEntry
			if err := json.Unmarshal(raw, &entry); err != nil {
				continue
			}
			if entry.Path == written.Path && sameStrings(entry.IncludeOnly, written.IncludeOnly) {
				found = true
			}
		}
		if !found {
			v.problem(CheckStructural, index.Path,
				fmt.Sprintf("the entry of %v is not in the index", written.IncludeOnly))
			continue
		}
	}
	v.ok(fmt.Sprintf("the index %s holds the entries of pandorx", index.Path))
}

// checkMCPServer checks that one recorded MCP entry is still in the agent's
// file and still matches what pandorx published.
func (v *Verification) checkMCPServer(plan agentPlan, server agents.PublishedMCPServer) {
	if plan.mechanism.mcpConfigFile == "" {
		v.problem(CheckAgent, server.Target,
			fmt.Sprintf("the agent %s has no MCP file", plan.id))
		return
	}
	content, err := os.ReadFile(server.Target)
	if err != nil {
		v.problem(CheckStructural, server.Target,
			fmt.Sprintf("the MCP entry of %s is not there: %v", server.ID, err))
		return
	}
	var current string
	var found bool
	switch plan.mechanism.mcpFormat {
	case mcpFormatJSONServers:
		var document map[string]any
		if err := json.Unmarshal(content, &document); err != nil {
			v.problem(CheckStructural, server.Target,
				fmt.Sprintf("the MCP file of %s does not parse: %v", server.ID, err))
			return
		}
		current, found = entryDigestFromJSONServers(document, server.ID)
	case mcpFormatJSONMCP:
		var document map[string]any
		if err := json.Unmarshal(content, &document); err != nil {
			v.problem(CheckStructural, server.Target,
				fmt.Sprintf("the MCP file of %s does not parse: %v", server.ID, err))
			return
		}
		current, found = entryDigestFromJSONMCP(document, server.ID)
	case mcpFormatCodexTOML:
		current, found = entryDigestFromCodexTOML(content, server.ID)
	default:
		v.problem(CheckAgent, server.Target,
			fmt.Sprintf("the apply does not know the MCP format %q", plan.mechanism.mcpFormat))
		return
	}
	if !found {
		v.problem(CheckStructural, server.Target,
			fmt.Sprintf("the MCP entry of %s is not in the file", server.ID))
		return
	}
	if server.Digest != "" && server.Digest != current {
		v.problem(CheckIntact, server.Target,
			fmt.Sprintf("the MCP entry of %s was changed outside pandorx", server.ID))
		return
	}
	v.ok(fmt.Sprintf("%s has the MCP server %s", plan.id, server.ID))
}

// entryDigestFromJSONServers returns the canonical digest of one mcpServers
// entry in a parsed document.
func entryDigestFromJSONServers(document map[string]any, id string) (string, bool) {
	raw, ok := document["mcpServers"].(map[string]any)
	if !ok {
		return "", false
	}
	entryRaw, ok := raw[id].(map[string]any)
	if !ok {
		return "", false
	}
	encoded, err := json.Marshal(entryRaw)
	if err != nil {
		return "", false
	}
	var entry mcpServerEntry
	if err := json.Unmarshal(encoded, &entry); err != nil {
		return "", false
	}
	d, err := entryDigestJSONServers(entry)
	if err != nil {
		return "", false
	}
	return d, true
}

// entryDigestFromJSONMCP returns the canonical digest of one OpenCode mcp
// entry in a parsed document.
func entryDigestFromJSONMCP(document map[string]any, id string) (string, bool) {
	raw, ok := document["mcp"].(map[string]any)
	if !ok {
		return "", false
	}
	entry, ok := raw[id].(map[string]any)
	if !ok {
		return "", false
	}
	d, err := entryDigestJSONMCP(entry)
	if err != nil {
		return "", false
	}
	return d, true
}

// entryDigestFromCodexTOML returns the canonical digest of one
// [mcp_servers.<id>] block in a config.toml. The block is parsed into
// key/value pairs and re-rendered canonically, so whitespace and key order
// do not change the digest.
func entryDigestFromCodexTOML(content []byte, id string) (string, bool) {
	block := fsadapter.ExtractBlock(content, id)
	if block == nil {
		return "", false
	}
	entries := map[string]string{}
	for _, line := range block[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		entries[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	if len(entries) == 0 {
		return "", false
	}
	// Deterministic canonical form (same as the publisher).
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("[mcp_servers.")
	b.WriteString(id)
	b.WriteString("]\n")
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(" = ")
		b.WriteString(entries[k])
		b.WriteString("\n")
	}
	return digest([]byte(b.String())), true
}

// ok records a check that passed.
func (v *Verification) ok(message string) {
	v.OK = append(v.OK, message)
}

// problem records a check that failed.
func (v *Verification) problem(check, target, reason string) {
	v.Problems = append(v.Problems, Problem{Check: check, Target: target, Reason: reason})
}
