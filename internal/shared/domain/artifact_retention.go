package domain

import (
	"context"
	"fmt"
	"strings"
)

// ArtifactRetention is the declared retention class of one artifact store
// (ADR 0047 D4). It never allows breaking a live reference without force.
type ArtifactRetention string

const (
	// ArtifactRetentionDurable is authoritative content: a prune refuses it
	// until it is forced.
	ArtifactRetentionDurable ArtifactRetention = "durable"
	// ArtifactRetentionPrunable is content that may be deleted once it is
	// older than the cutoff and no live reference points at it.
	ArtifactRetentionPrunable ArtifactRetention = "prunable"
	// ArtifactRetentionEphemeral is derived, regenerable content: it ages out
	// like prunable content and declares that losing it is cheap.
	ArtifactRetentionEphemeral ArtifactRetention = "ephemeral"
)

// ParseArtifactRetention validates the name of a retention class.
func ParseArtifactRetention(value string) (ArtifactRetention, error) {
	switch class := ArtifactRetention(strings.TrimSpace(value)); class {
	case ArtifactRetentionDurable, ArtifactRetentionPrunable, ArtifactRetentionEphemeral:
		return class, nil
	default:
		return "", fmt.Errorf("artifact: unknown retention class %q (valid: durable, prunable, ephemeral)", value)
	}
}

// RequiresForce reports whether deleting content of this class needs force.
func (r ArtifactRetention) RequiresForce() bool { return r == ArtifactRetentionDurable }

// ArtifactReference names one live use of stored content: owner, hash and
// where it was found. No content, no path.
type ArtifactReference struct {
	Owner  string `json:"owner"`
	Hash   string `json:"hash"`
	Source string `json:"source"`
}

// ArtifactReferenceIndex reports the references persisted by the owners of a
// store, keyed by content hash. A prune protects every hash it knows, whichever
// owner it prunes: owners that share a root share content (ADR 0047 D4).
type ArtifactReferenceIndex interface {
	References(ctx context.Context) (map[string][]ArtifactReference, error)
}
