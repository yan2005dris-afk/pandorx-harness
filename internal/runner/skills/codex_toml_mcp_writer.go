package skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// CodexTOMLWriter is the port the Codex TOML writer satisfies: it writes a
// single [mcp_servers.<id>] block into a config.toml without parsing the
// rest of the file.
type CodexTOMLWriter interface {
	Write(configPath string, id string, entries map[string]string) error
}

// CodexTOMLMCPWriter writes MCP server configuration to Codex's config.toml file.
// It uses a block-based approach: it locates the "[mcp_servers.<id>]" section,
// replaces it, and preserves all other content (comments, other tables, etc.) byte-for-byte.
type CodexTOMLMCPWriter struct{}

// Compile-time assertion: the writer satisfies its port.
var _ CodexTOMLWriter = (*CodexTOMLMCPWriter)(nil)

// FormatBlock renders the canonical TOML block for one server id with the
// given entries, sorted by key for determinism. The publisher and the
// manifest digest share this canonical form.
func FormatBlock(id string, entries map[string]string) string {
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
		b.WriteString(fmt.Sprintf("%s = %s\n", quoteKey(k), quoteValue(entries[k])))
	}
	return b.String()
}

// Write replaces (or appends) the "[mcp_servers.<id>]" section in config.toml
// with entries, preserving every other byte of the file. A missing file is
// created. Only the matching id is touched: other [mcp_servers.other]
// sections and all other tables keep their bytes. The write is atomic
// (temporary file plus rename) and uses restrictive permissions.
func (w *CodexTOMLMCPWriter) Write(configPath string, id string, entries map[string]string) error {
	content, existed, err := readFileIfExists(configPath)
	if err != nil {
		return err
	}

	lines := splitLinesKeep(string(content))

	block := strings.Split(strings.TrimSuffix(FormatBlock(id, entries), "\n"), "\n")

	// Collect every block range for this id (duplicates collapse into one).
	// The range ends at the last non-blank line of the block; blank lines
	// that separate it from the next header are not part of the block and
	// survive the replacement.
	type blockRange struct{ start, trimmedEnd, fullEnd int }
	var ranges []blockRange
	i := 0
	for i < len(lines) {
		if isSectionHeaderFor(lines[i], id) {
			j := i + 1
			for j < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[j]), "[") {
				j++
			}
			end := j
			for end > i+1 && strings.TrimSpace(lines[end-1]) == "" {
				end--
			}
			ranges = append(ranges, blockRange{start: i, trimmedEnd: end, fullEnd: j})
			i = j
			continue
		}
		i++
	}

	var newLines []string
	if len(ranges) == 0 {
		newLines = append(newLines, lines...)
		newLines = append(newLines, block...)
	} else {
		// Replace the first occurrence in place; drop later duplicates.
		first := ranges[0]
		newLines = append(newLines, lines[:first.start]...)
		newLines = append(newLines, block...)
		cursor := first.trimmedEnd
		for k := 1; k < len(ranges); k++ {
			dup := ranges[k]
			newLines = append(newLines, lines[cursor:dup.start]...)
			cursor = dup.trimmedEnd
		}
		if len(ranges) == 1 {
			newLines = append(newLines, lines[cursor:]...)
		} else {
			newLines = append(newLines, lines[cursor:]...)
		}
	}

	newContent := joinLinesKeep(newLines, existed, string(content), len(ranges) == 0)
	return writeFileAtomicFS(configPath, []byte(newContent))
}

// Remove deletes the "[mcp_servers.<id>]" section from config.toml, keeping
// every other byte intact. A missing section is a no-op success.
func (w *CodexTOMLMCPWriter) Remove(configPath string, id string) error {
	content, _, err := readFileIfExists(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	lines := splitLinesKeep(string(content))
	var ranges [][2]int
	i := 0
	for i < len(lines) {
		if isSectionHeaderFor(lines[i], id) {
			j := i + 1
			for j < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[j]), "[") {
				j++
			}
			end := j
			for end > i+1 && strings.TrimSpace(lines[end-1]) == "" {
				end--
			}
			ranges = append(ranges, [2]int{i, end})
			i = j
			continue
		}
		i++
	}
	if len(ranges) == 0 {
		return nil
	}
	var newLines []string
	cursor := 0
	for _, r := range ranges {
		newLines = append(newLines, lines[cursor:r[0]]...)
		cursor = r[1]
	}
	newLines = append(newLines, lines[cursor:]...)
	return writeFileAtomicFS(configPath, []byte(joinLinesKeep(newLines, true, string(content), false)))
}

// isSectionHeaderFor reports whether line is the header of [mcp_servers.<id>]
// in bare or TOML-quoted form.
func isSectionHeaderFor(line, id string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "[mcp_servers."+id+"]" {
		return true
	}
	if trimmed == `[mcp_servers."`+id+`"]` {
		return true
	}
	return false
}

// ExtractBlock returns the raw lines of the [mcp_servers.<id>] block (header
// plus its lines, up to the next header), or nil when absent.
func ExtractBlock(content []byte, id string) []string {
	lines := splitLinesKeep(string(content))
	for i, line := range lines {
		if isSectionHeaderFor(line, id) {
			j := i + 1
			for j < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[j]), "[") {
				j++
			}
			return lines[i:j]
		}
	}
	return nil
}

// splitLinesKeep splits s on "\n" keeping the trailing empty element of a
// file that ends with a newline, so joinLinesKeep round-trips the bytes.
func splitLinesKeep(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\n")
}

// joinLinesKeep re-joins lines. When appending to an existing file that did
// not end with a newline, the trailing newline is restored.
func joinLinesKeep(lines []string, existed bool, original string, appended bool) string {
	out := strings.Join(lines, "\n")
	if appended && existed && len(original) > 0 && !strings.HasSuffix(original, "\n") {
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		return out
	}
	// Ensure the file ends with a newline: it either already did (Split
	// produced a trailing empty element) or we appended a block that must
	// be terminated.
	if len(lines) > 0 && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

func readFileIfExists(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}

// writeFileAtomicFS writes content atomically (temp file plus rename) and
// preserves the existing file mode, defaulting to 0600.
func writeFileAtomicFS(path string, content []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".pandorx-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// quoteKey returns a TOML-quoted key string if needed, otherwise returns the key as-is.
func quoteKey(s string) string {
	if strings.ContainsAny(s, " \t\n\r!#$%^&*+|~=`@'{}\\;:\"<>?/") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

// quoteValue returns a TOML-quoted value string if needed, otherwise returns the value as-is.
func quoteValue(s string) string {
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		return s
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// EnsureSandboxWritableRoot ensures dir is listed in [sandbox_workspace_write].writable_roots
// inside Codex's config.toml, preserving all other tables, keys and comments.
// It returns true when the file was modified.
func (w *CodexTOMLMCPWriter) EnsureSandboxWritableRoot(configPath, dir string) (bool, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false, nil
	}
	content, existed, err := readFileIfExists(configPath)
	if err != nil {
		return false, err
	}
	lines := splitLinesKeep(string(content))

	sectionStart := -1
	sectionEnd := len(lines)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "[sandbox_workspace_write]" {
			sectionStart = i
			j := i + 1
			for j < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[j]), "[") {
				j++
			}
			sectionEnd = j
			break
		}
	}

	var newLines []string
	appended := false
	if sectionStart == -1 {
		appended = true
		newLines = append(newLines, lines...)
		if len(newLines) > 0 && strings.TrimSpace(newLines[len(newLines)-1]) != "" {
			newLines = append(newLines, "")
		}
		newLines = append(newLines,
			"[sandbox_workspace_write]",
			"writable_roots = ["+tomlQuoteString(dir)+"]",
		)
	} else {
		keyStart, keyEnd := findTOMLKeyRange(lines, sectionStart+1, sectionEnd, "writable_roots")
		if keyStart == -1 {
			insertAt := sectionEnd
			for insertAt > sectionStart+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
				insertAt--
			}
			newLines = append(newLines, lines[:insertAt]...)
			newLines = append(newLines, "writable_roots = ["+tomlQuoteString(dir)+"]")
			newLines = append(newLines, lines[insertAt:]...)
		} else {
			rawVal := strings.Join(lines[keyStart:keyEnd], "\n")
			existing := parseTOMLStringArray(rawVal)
			for _, item := range existing {
				if filepath.Clean(item) == filepath.Clean(dir) {
					return false, nil
				}
			}
			existing = append(existing, dir)
			quoted := make([]string, len(existing))
			for i, item := range existing {
				quoted[i] = tomlQuoteString(item)
			}
			replacement := "writable_roots = [" + strings.Join(quoted, ", ") + "]"
			newLines = append(newLines, lines[:keyStart]...)
			newLines = append(newLines, replacement)
			newLines = append(newLines, lines[keyEnd:]...)
		}
	}

	newContent := joinLinesKeep(newLines, existed, string(content), appended)
	if err := writeFileAtomicFS(configPath, []byte(newContent)); err != nil {
		return false, err
	}
	return true, nil
}

func tomlQuoteString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// findTOMLKeyRange locates a key assignment (including a multi-line [...] array)
// inside lines[start:end]. Returns (-1, -1) when absent.
func findTOMLKeyRange(lines []string, start, end int, key string) (int, int) {
	for i := start; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "#") || trimmed == "" {
			continue
		}
		lhs, rhs, ok := strings.Cut(trimmed, "=")
		if !ok || strings.TrimSpace(lhs) != key {
			continue
		}
		j := i + 1
		if strings.Contains(rhs, "[") && !strings.Contains(rhs, "]") {
			for j < end {
				if strings.Contains(lines[j], "]") {
					j++
					break
				}
				j++
			}
		}
		return i, j
	}
	return -1, -1
}

// parseTOMLStringArray extracts quoted string items from a TOML array assignment.
func parseTOMLStringArray(assignment string) []string {
	open := strings.IndexByte(assignment, '[')
	close := strings.LastIndexByte(assignment, ']')
	if open == -1 || close <= open {
		return nil
	}
	body := assignment[open+1 : close]
	var items []string
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '"':
			var b strings.Builder
			for i++; i < len(body); i++ {
				if body[i] == '\\' && i+1 < len(body) {
					i++
					b.WriteByte(body[i])
					continue
				}
				if body[i] == '"' {
					break
				}
				b.WriteByte(body[i])
			}
			items = append(items, b.String())
		case '\'':
			start := i + 1
			for i++; i < len(body) && body[i] != '\''; i++ {
			}
			items = append(items, body[start:i])
		}
	}
	return items
}
