package domain

import (
	"errors"
	"fmt"
	"strings"
)

// ApprovalMetadataKey is the living-document metadata field that records the
// refinement approval projected into the current task revision (ADR 0039 D5).
const ApprovalMetadataKey = "approval"

// ApprovalSectionHeading is the body section owned by the projection.
const ApprovalSectionHeading = "## Refinement Approval"

// ApprovalID returns the single Approval value of a document, or "".
func ApprovalID(content []byte) (string, error) {
	values := metadataValues(inspectMetadataDocument(content, ApprovalMetadataKey))
	if len(values) > 1 {
		return "", fmt.Errorf("document has %d Approval fields; exactly one is allowed", len(values))
	}
	if len(values) == 0 {
		return "", nil
	}
	return strings.TrimSpace(values[0]), nil
}

// RewriteApproval sets Approval in the metadata region, preserving every
// other byte of the document.
func RewriteApproval(content []byte, approvalID string) ([]byte, error) {
	if strings.TrimSpace(approvalID) == "" {
		return nil, errors.New("approval id is required")
	}
	return rewriteMetadataField(content, ApprovalMetadataKey, strings.TrimSpace(approvalID))
}

// RewriteRevision sets Revision without touching Status: the projection
// preserves the authoritative Status of the living document.
func RewriteRevision(content []byte, revision int64) ([]byte, error) {
	if revision < 0 || revision > MaxRevision {
		return nil, fmt.Errorf("revision %d is out of range [0, %d]", revision, MaxRevision)
	}
	return rewriteMetadataField(content, "revision", fmt.Sprintf("%d", revision))
}

// UpsertApprovalSection writes the canonical approval section at the end of
// the document: a previous section is replaced and the rest of the body is
// preserved byte for byte.
func UpsertApprovalSection(content []byte, body string) []byte {
	text := strings.TrimRight(string(content), "\n")
	section := ApprovalSectionHeading + "\n\n" + strings.TrimRight(body, "\n") + "\n"
	if start := strings.LastIndex(text, "\n"+ApprovalSectionHeading); start >= 0 {
		return []byte(text[:start+1] + section)
	}
	if text == "" {
		return []byte(section)
	}
	return []byte(text + "\n\n" + section)
}
