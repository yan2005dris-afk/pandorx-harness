package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type Representation string

const (
	RepresentationMarkdown Representation = "markdown"
	RepresentationSQLite   Representation = "sqlite"
)

var ErrRevisionConflict = errors.New("revision conflict")

// RevisionConflictError reports a CAS mismatch; nothing was written.
type RevisionConflictError struct {
	Slug           string         `json:"slug"`
	Representation Representation `json:"representation"`
	Expected       int64          `json:"expected_revision"`
	Actual         int64          `json:"actual_revision"`
}

func (e *RevisionConflictError) Error() string {
	return fmt.Sprintf("revision conflict for task %q (%s): expected %d, current %d; re-read and retry", e.Slug, e.Representation, e.Expected, e.Actual)
}

func (e *RevisionConflictError) Unwrap() error { return ErrRevisionConflict }

func (e *RevisionConflictError) Code() string { return "revision_conflict" }

func RevisionRequired(slug string, representation Representation, current int64) error {
	return fmt.Errorf("task %q (%s) is at revision %d; pass --expected-revision %d to update it", slug, representation, current, current)
}

func DocumentStatus(content []byte) (string, error) {
	values := StatusValues(content)
	if len(values) > 1 {
		return "", fmt.Errorf("document has %d Status fields; exactly one is allowed", len(values))
	}
	if len(values) == 0 {
		return "", nil
	}
	return values[0], nil
}

func DocumentRevision(content []byte) (int64, error) {
	values := RevisionValues(content)
	if len(values) > 1 {
		return 0, fmt.Errorf("document has %d Revision fields; exactly one is allowed", len(values))
	}
	if len(values) == 0 {
		return 0, nil
	}
	return ParseRevision(values[0])
}

// RewriteStatusAndRevision sets Status and Revision in the metadata region,
// preserving every other byte. A missing Revision is inserted after Status.
func RewriteStatusAndRevision(content []byte, status string, revision int64) ([]byte, error) {
	if !IsCanonicalStatus(status) {
		return nil, fmt.Errorf("invalid canonical status %q", status)
	}
	if revision < 0 || revision > MaxRevision {
		return nil, fmt.Errorf("revision %d is out of range [0, %d]", revision, MaxRevision)
	}
	updated, err := rewriteMetadataField(content, "status", status)
	if err != nil {
		return nil, err
	}
	return rewriteMetadataField(updated, "revision", strconv.FormatInt(revision, 10))
}

func rewriteMetadataField(content []byte, key, value string) ([]byte, error) {
	doc := inspectMetadataDocument(content, key)
	if len(doc.Fields) > 1 {
		return nil, fmt.Errorf("document has %d %s fields; exactly one is allowed", len(doc.Fields), key)
	}
	if len(doc.Fields) == 1 {
		field := doc.Fields[0]
		replacement := []byte(field.Prefix + value + field.Ending)
		updated := make([]byte, 0, len(content)-(field.End-field.Start)+len(replacement))
		updated = append(updated, content[:field.Start]...)
		updated = append(updated, replacement...)
		return append(updated, content[field.End:]...), nil
	}
	offset := doc.InsertOffset
	if key == "revision" {
		if statusDoc := InspectStatusDocument(content); len(statusDoc.Fields) == 1 {
			offset = statusDoc.Fields[0].End
		}
	}
	label := "Status"
	switch key {
	case "revision":
		label = "Revision"
	case ApprovalMetadataKey:
		label = "Approval"
	}
	if doc.HasFrontmatter {
		label = strings.ToLower(label)
	}
	ending := documentLineEnding(content)
	line := label + ": " + value + ending
	if offset > 0 && offset <= len(content) && content[offset-1] != '\n' {
		line = ending + line
	}
	return insertAt(content, offset, line), nil
}
