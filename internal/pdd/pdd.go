// Package pdd is the PDD context: canonical work-item columns and status
// rules, the task board, the doctor, refinement approvals and their SQLite
// stores.
package pdd

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	ColumnPlan     = "plan"
	ColumnProgress = "progress"
	ColumnReview   = "review"
	ColumnArchive  = "archive"
)

var canonicalColumns = [...]string{ColumnPlan, ColumnProgress, ColumnReview, ColumnArchive}

var canonicalStatuses = map[string]string{
	ColumnPlan:     "plan",
	ColumnProgress: "progress",
	ColumnReview:   "review",
	ColumnArchive:  "done",
}

// Columns returns the canonical PDD columns in lifecycle order.
func Columns() []string {
	return append([]string(nil), canonicalColumns[:]...)
}

// StatusFor returns the canonical Status value for a column.
func StatusFor(column string) (string, bool) {
	status, ok := canonicalStatuses[column]
	return status, ok
}

// IsCanonicalStatus reports whether value is one of the canonical Status values.
func IsCanonicalStatus(value string) bool {
	for _, status := range canonicalStatuses {
		if value == status {
			return true
		}
	}
	return false
}

// ColumnFromPath returns the canonical column encoded in a pdd/<column>/ path.
func ColumnFromPath(path string) (string, bool) {
	clean := filepath.ToSlash(filepath.Clean(path))
	parts := strings.Split(clean, "/")
	if len(parts) != 3 || parts[0] != "pdd" || !strings.HasSuffix(parts[2], ".md") {
		return "", false
	}
	if _, ok := StatusFor(parts[1]); !ok {
		return "", false
	}
	return parts[1], true
}

// StatusField describes a Status field located in a document's metadata
// region. Start and End are byte offsets delimiting the complete source line.
type StatusField struct {
	Start  int
	End    int
	Prefix string
	Value  string
	Ending string
}

// StatusDocument contains Status fields found only in the document metadata
// region and the position where a missing field belongs.
type StatusDocument struct {
	Fields         []StatusField
	HasFrontmatter bool
	InsertOffset   int
}

// InspectStatusDocument recognizes Status fields in YAML frontmatter, or in
// the Markdown header before the first level-two heading when no frontmatter
// exists. Fenced code blocks are ignored in either region.
func InspectStatusDocument(content []byte) StatusDocument {
	return inspectMetadataDocument(content, "status")
}

// inspectMetadataDocument recognizes fields named key in the metadata region.
func inspectMetadataDocument(content []byte, key string) StatusDocument {
	lines := strings.SplitAfter(string(content), "\n")
	doc := StatusDocument{InsertOffset: len(content)}
	if len(content) == 0 {
		return doc
	}
	first := strings.TrimPrefix(trimLineEnding(lines[0]), "\uFEFF")
	doc.HasFrontmatter = strings.TrimSpace(first) == "---"

	start, end := 0, len(lines)
	if doc.HasFrontmatter {
		start = 1
		for i := 1; i < len(lines); i++ {
			if isFrontmatterDelimiter(lines[i]) {
				doc.InsertOffset = lineOffset(lines, i)
				end = i
				break
			}
		}
	} else {
		var fence byte
		fenceSize := 0
		for i, line := range lines {
			if skipFencedLine(line, &fence, &fenceSize) {
				continue
			}
			if isIndentedCodeLine(line) {
				continue
			}
			if isH2Heading(line) {
				doc.InsertOffset = lineOffset(lines, i)
				end = i
				break
			}
		}
	}

	var fence byte
	fenceSize := 0
	offset := 0
	for i, line := range lines {
		lineStart := offset
		offset += len(line)
		if i < start || i >= end {
			continue
		}
		if skipFencedLine(line, &fence, &fenceSize) {
			continue
		}
		if !doc.HasFrontmatter && isIndentedCodeLine(line) {
			continue
		}
		var field StatusField
		var ok bool
		if doc.HasFrontmatter {
			field, ok = parseYAMLFieldLine(line, key)
		} else {
			field, ok = parseFieldLine(line, key)
		}
		if ok {
			field.Start = lineStart
			field.End = offset
			doc.Fields = append(doc.Fields, field)
		}
	}
	return doc
}

// StatusValues returns the values of Status fields in the document metadata
// region, excluding body text and fenced code blocks.
func StatusValues(content []byte) []string {
	return metadataValues(InspectStatusDocument(content))
}

// MaxRevision is the largest accepted task revision (ADR 0033: int64).
const MaxRevision int64 = 1<<63 - 1

// ParseRevision parses one Revision field value: a non-negative decimal
// integer within int64. Anything else is rejected, never clamped.
func ParseRevision(value string) (int64, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.TrimLeft(trimmed, "0123456789") != "" {
		return 0, fmt.Errorf("revision %q is not a non-negative decimal integer", value)
	}
	revision, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("revision %q overflows int64 (max %d)", value, MaxRevision)
	}
	return revision, nil
}

// RevisionValues returns the values of Revision fields in the document
// metadata region, using the same region rules as StatusValues.
func RevisionValues(content []byte) []string {
	return metadataValues(inspectMetadataDocument(content, "revision"))
}

func metadataValues(doc StatusDocument) []string {
	if len(doc.Fields) == 0 {
		return nil
	}
	values := make([]string, 0, len(doc.Fields))
	for _, field := range doc.Fields {
		values = append(values, field.Value)
	}
	return values
}

// InsertStatusInHeader adds a missing canonical field to the document
// metadata region, preserving all existing content.
func InsertStatusInHeader(content []byte, status string) []byte {
	doc := InspectStatusDocument(content)
	ending := documentLineEnding(content)
	if doc.HasFrontmatter {
		return insertAt(content, doc.InsertOffset, "status: "+status+ending)
	}
	if doc.InsertOffset < len(content) {
		return insertAt(content, doc.InsertOffset, "Status: "+status+ending+ending)
	}
	result := append([]byte(nil), content...)
	if len(result) > 0 && result[len(result)-1] != '\n' {
		result = append(result, ending...)
	}
	return append(result, []byte("Status: "+status+ending)...)
}

func insertAt(content []byte, offset int, value string) []byte {
	result := make([]byte, 0, len(content)+len(value))
	result = append(result, content[:offset]...)
	result = append(result, value...)
	return append(result, content[offset:]...)
}

func lineOffset(lines []string, index int) int {
	offset := 0
	for i := 0; i < index; i++ {
		offset += len(lines[i])
	}
	return offset
}

func trimLineEnding(line string) string {
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
}

func documentLineEnding(content []byte) string {
	if bytes.Contains(content, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

func isFrontmatterDelimiter(line string) bool {
	line = strings.TrimSpace(trimLineEnding(line))
	return line == "---" || line == "..."
}

func isH2Heading(line string) bool {
	line = strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(line, "##") || (len(line) > 2 && line[2] == '#') {
		return false
	}
	return len(line) == 2 || line[2] == ' ' || line[2] == '\t' || line[2] == '\r' || line[2] == '\n'
}

func isIndentedCodeLine(line string) bool {
	return strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
}

func skipFencedLine(line string, fence *byte, fenceSize *int) bool {
	marker, size, rest, ok := fenceMarker(line)
	if *fence != 0 {
		if ok && marker == *fence && size >= *fenceSize && strings.TrimSpace(rest) == "" {
			*fence = 0
			*fenceSize = 0
		}
		return true
	}
	if ok {
		*fence = marker
		*fenceSize = size
		return true
	}
	return false
}

func fenceMarker(line string) (marker byte, size int, rest string, ok bool) {
	line = trimLineEnding(line)
	indent := len(line) - len(strings.TrimLeft(line, " "))
	if indent > 3 || indent == len(line) {
		return 0, 0, "", false
	}
	line = line[indent:]
	if line[0] != '`' && line[0] != '~' {
		return 0, 0, "", false
	}
	marker = line[0]
	for size < len(line) && line[size] == marker {
		size++
	}
	if size < 3 {
		return 0, 0, "", false
	}
	return marker, size, line[size:], true
}

func parseYAMLFieldLine(line, key string) (StatusField, bool) {
	body := trimLineEnding(line)
	colon := strings.IndexByte(body, ':')
	if colon < 0 || !strings.EqualFold(strings.TrimRight(body[:colon], " \t"), key) {
		return StatusField{}, false
	}
	return parseFieldLine(line, key)
}

func parseFieldLine(line, key string) (field StatusField, ok bool) {
	body := line
	switch {
	case strings.HasSuffix(body, "\r\n"):
		field.Ending = "\r\n"
		body = strings.TrimSuffix(body, field.Ending)
	case strings.HasSuffix(body, "\n"):
		field.Ending = "\n"
		body = strings.TrimSuffix(body, field.Ending)
	}
	colon := strings.IndexByte(body, ':')
	if colon < 0 {
		return StatusField{}, false
	}
	fieldKey := strings.TrimSpace(body[:colon])
	fieldKey = strings.TrimSpace(strings.TrimLeft(fieldKey, "-"))
	fieldKey = strings.Trim(fieldKey, "*")
	if !strings.EqualFold(fieldKey, key) {
		return StatusField{}, false
	}
	valuePart := body[colon+1:]
	space := len(valuePart) - len(strings.TrimLeft(valuePart, " \t"))
	field.Prefix = body[:colon+1] + valuePart[:space]
	remaining := valuePart[space:]
	if strings.HasPrefix(remaining, "**") {
		field.Prefix += "**"
		remaining = remaining[2:]
		space = len(remaining) - len(strings.TrimLeft(remaining, " \t"))
		field.Prefix += remaining[:space]
		remaining = remaining[space:]
	}
	field.Value = strings.TrimSpace(remaining)
	return field, true
}
