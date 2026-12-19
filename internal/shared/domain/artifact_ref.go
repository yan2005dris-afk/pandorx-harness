package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"time"
)

// ArtifactRefSchemaV1 versions the opaque artifact reference (ADR 0047 D2).
// A reference names its owner, the identity of the content and its metadata;
// it never carries a filesystem path or the content itself.
const ArtifactRefSchemaV1 = "pandorx.artifact_ref/v1"

// ArtifactHashPrefix versions the content identity encoding (ADR 0047 D3).
// Changing the algorithm or the encoding is a new schema, never a silent
// change: readers compare the whole string.
const ArtifactHashPrefix = "sha256:"

var (
	artifactOwnerRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	artifactHashRe  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// ArtifactRef is the durable, opaque reference to one artifact: the store
// owner, the SHA-256 of the exact bytes, the media type, the size and the
// moment the reference was created. It is a pure value: no I/O, no clock.
//
// Holding a reference authorizes nothing: only the owner of the store can
// resolve it and check the permission (ADR 0032/0040, ADR 0047 D2).
type ArtifactRef struct {
	Schema    string    `json:"schema"`
	Owner     string    `json:"owner"`
	Hash      string    `json:"hash"`
	MediaType string    `json:"media_type"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// ArtifactHash returns the versioned SHA-256 identity of content. Equal
// bytes yield the same identity and different bytes yield a different one
// (ADR 0047 D3).
func ArtifactHash(content []byte) string {
	sum := sha256.Sum256(content)
	return ArtifactHashPrefix + hex.EncodeToString(sum[:])
}

// ValidateArtifactOwner reports whether owner can name an artifact store.
func ValidateArtifactOwner(owner string) error {
	if !artifactOwnerRe.MatchString(owner) {
		return fmt.Errorf("artifact: invalid owner %q", owner)
	}
	return nil
}

// NewArtifactRef builds the reference to content. The identity is computed
// from the exact bytes, so writing the same artifact twice yields the same
// reference.
func NewArtifactRef(owner, mediaType string, content []byte, createdAt time.Time) (ArtifactRef, error) {
	ref := ArtifactRef{
		Schema:    ArtifactRefSchemaV1,
		Owner:     owner,
		Hash:      ArtifactHash(content),
		MediaType: mediaType,
		Size:      int64(len(content)),
		CreatedAt: createdAt,
	}
	if err := ref.Validate(); err != nil {
		return ArtifactRef{}, err
	}
	return ref, nil
}

// Validate reports whether the reference is well formed. Every rejection
// names the field that is wrong: a zero or partial reference is never
// accepted as "no reference".
func (r ArtifactRef) Validate() error {
	if r.Schema != ArtifactRefSchemaV1 {
		return fmt.Errorf("artifact ref: schema %q is not %q", r.Schema, ArtifactRefSchemaV1)
	}
	if !artifactOwnerRe.MatchString(r.Owner) {
		return fmt.Errorf("artifact ref: invalid owner %q", r.Owner)
	}
	if !artifactHashRe.MatchString(r.Hash) {
		return fmt.Errorf("artifact ref: hash %q is not %q followed by 64 lowercase hex digits", r.Hash, ArtifactHashPrefix)
	}
	if mt := r.MediaType; mt == "" || strings.TrimSpace(mt) != mt || strings.ContainsAny(mt, " \t\r\n") {
		return fmt.Errorf("artifact ref: invalid media type %q", r.MediaType)
	}
	if r.Size < 0 {
		return fmt.Errorf("artifact ref: size must be non-negative, got %d", r.Size)
	}
	if r.CreatedAt.IsZero() {
		return fmt.Errorf("artifact ref: created_at is required")
	}
	return nil
}

// Artifact errors. A broken reference is always a typed error, never empty
// content with a nil error (ADR 0047 D6).
var (
	// ErrArtifactNotFound reports content that is absent from its store. It
	// wraps fs.ErrNotExist so callers can use either predicate.
	ErrArtifactNotFound = fmt.Errorf("artifact: not found: %w", fs.ErrNotExist)
	// ErrArtifactCorrupt reports content whose hash or size does not match
	// the reference, or an owner that returned nothing.
	ErrArtifactCorrupt = errors.New("artifact: corrupt")
	// ErrArtifactOwnerUnknown reports a reference to a store that is not
	// registered: it never falls back to a path.
	ErrArtifactOwnerUnknown = errors.New("artifact: owner unknown")
	// ErrArtifactRetentionRefused reports a prune or delete refused because
	// live references still point at the content.
	ErrArtifactRetentionRefused = errors.New("artifact: retention refused")
)
