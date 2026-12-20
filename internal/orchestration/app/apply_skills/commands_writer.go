package apply_skills

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

// CommandsWriterFS writes slash command files for supported agents to the filesystem.
type CommandsWriterFS struct{}

// NewCommandsWriterFS creates a new CommandsWriterFS instance.
func NewCommandsWriterFS() *CommandsWriterFS {
	return &CommandsWriterFS{}
}

// CommandTargetDir resolves the directory where slash commands should be published
// for a given agent based on its resolved locations or configuration root.
func (w *CommandsWriterFS) CommandTargetDir(agentID agents.AgentID, locations []agents.ResolvedLocation, root string) (string, bool) {
	// First preference: an explicitly declared writable commands directory
	for _, loc := range locations {
		if !loc.Writable || loc.Kind != agents.LocationDirectory {
			continue
		}
		purpose := strings.ToLower(loc.Purpose)
		if strings.Contains(purpose, "slash command") || strings.Contains(loc.Path, "/commands") {
			return loc.Path, true
		}
	}

	// Secondary check: for agents with known roots (Antigravity, OpenCode, etc.),
	// check if a commands directory can be hosted under their effective root.
	if root != "" {
		return filepath.Join(root, "commands"), true
	}

	return "", false
}

// FormatCommandFile generates the filename and content of the command definition for the specified agent.
func (w *CommandsWriterFS) FormatCommandFile(agentID agents.AgentID, cmd agents.SlashCommand) (filename string, content []byte) {
	// For all supported agents (Claude Code, Antigravity, OpenCode), slash commands
	// use Markdown format with YAML frontmatter.
	// For namespacing (e.g. /pandorx:status), the filename is "pandorx:<id>.md".
	filename = fmt.Sprintf("pandorx:%s.md", cmd.ID)

	var buf bytes.Buffer
	buf.WriteString("---\n")
	buf.WriteString(fmt.Sprintf("name: %s\n", cmd.Name))
	buf.WriteString(fmt.Sprintf("description: %s\n", cmd.Description))
	buf.WriteString("---\n\n")
	buf.WriteString(fmt.Sprintf("# %s\n\n", cmd.Name))
	if cmd.Description != "" {
		buf.WriteString(cmd.Description + "\n\n")
	}
	buf.WriteString("Execute the following Pandorx CLI command:\n\n")
	buf.WriteString(fmt.Sprintf("```bash\n%s\n```\n", cmd.Invocation))

	return filename, buf.Bytes()
}

// WriteCommandFile writes a command definition file atomically with 0644 permissions,
// ensuring the directory exists with 0700 permissions.
func (w *CommandsWriterFS) WriteCommandFile(targetPath string, content []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create command directory %s: %w", dir, err)
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(targetPath); err == nil {
		mode = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(dir, ".pandorx-cmd-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, targetPath)
}

// Digest computes the SHA256 hexadecimal digest of content.
func (w *CommandsWriterFS) Digest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// RemoveCommandFile removes a command file, and deletes the parent directory if empty.
func (w *CommandsWriterFS) RemoveCommandFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	if len(entries) == 0 {
		_ = os.Remove(dir)
	}
	return nil
}
