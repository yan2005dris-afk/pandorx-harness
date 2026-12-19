package domain

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
)

// ArtifactResolver is the port of an artifact store owner. Resolve returns
// the exact bytes the reference identifies, or a typed error; it never
// returns empty content with a nil error (ADR 0047 D2/D6).
type ArtifactResolver interface {
	Resolve(ctx context.Context, ref ArtifactRef) ([]byte, error)
}

// ArtifactResolverRegistry routes a reference to the owner of its store.
// Owners are registered by composition; an unregistered owner is an error,
// never a fallback to a filesystem path.
type ArtifactResolverRegistry struct {
	resolvers map[string]ArtifactResolver
}

// NewArtifactResolverRegistry returns an empty registry.
func NewArtifactResolverRegistry() *ArtifactResolverRegistry {
	return &ArtifactResolverRegistry{resolvers: make(map[string]ArtifactResolver)}
}

// Register adds the resolver of one owner. Registering the same owner twice
// is refused so the composition cannot silently shadow a store.
func (r *ArtifactResolverRegistry) Register(owner string, resolver ArtifactResolver) error {
	if !artifactOwnerRe.MatchString(owner) {
		return fmt.Errorf("artifact: invalid owner %q", owner)
	}
	if resolver == nil {
		return fmt.Errorf("artifact: owner %q has a nil resolver", owner)
	}
	if r.resolvers == nil {
		r.resolvers = make(map[string]ArtifactResolver)
	}
	if _, exists := r.resolvers[owner]; exists {
		return fmt.Errorf("artifact: owner %q already registered", owner)
	}
	r.resolvers[owner] = resolver
	return nil
}

// Resolve validates the reference, asks its owner for the content and
// verifies identity and size before returning it. The result is either the
// exact content or a typed error wrapping ErrArtifactNotFound,
// ErrArtifactCorrupt or ErrArtifactOwnerUnknown; it is never ("", nil).
func (r *ArtifactResolverRegistry) Resolve(ctx context.Context, ref ArtifactRef) ([]byte, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	resolver, ok := r.resolvers[ref.Owner]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrArtifactOwnerUnknown, ref.Owner)
	}
	content, err := resolver.Resolve(ctx, ref)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && !errors.Is(err, ErrArtifactNotFound) {
			return nil, fmt.Errorf("%w: %w", ErrArtifactNotFound, err)
		}
		return nil, err
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("%w: owner %q returned no content for %s", ErrArtifactCorrupt, ref.Owner, ref.Hash)
	}
	if got := ArtifactHash(content); got != ref.Hash {
		return nil, fmt.Errorf("%w: owner %q returned %s, want %s", ErrArtifactCorrupt, ref.Owner, got, ref.Hash)
	}
	if int64(len(content)) != ref.Size {
		return nil, fmt.Errorf("%w: owner %q returned %d bytes, want %d", ErrArtifactCorrupt, ref.Owner, len(content), ref.Size)
	}
	return content, nil
}
