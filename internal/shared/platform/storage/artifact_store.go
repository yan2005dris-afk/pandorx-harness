package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// artifactObjectDir versions the on-disk layout (ADR 0047 D3).
const artifactObjectDir = "sha256"

// ArtifactStore is the immutable, content-addressed filesystem store of one
// artifact owner (ADR 0047 D1-D3/D7).
//
// An object lives at <root>/sha256/<first two hex digits>/<hex>. Writing the
// same bytes returns the same reference; there is no update or overwrite API.
// Publishing is atomic (temp file, verify, fsync, link), so a reader sees the
// whole object or nothing. Files are 0600 in directories 0700.
type ArtifactStore struct {
	root  string
	owner string
}

var _ domain.ArtifactResolver = (*ArtifactStore)(nil)

// NewArtifactStore returns the store of owner rooted at root. The root is
// created by the first write.
func NewArtifactStore(root, owner string) (*ArtifactStore, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("artifact store: root is required")
	}
	if err := domain.ValidateArtifactOwner(owner); err != nil {
		return nil, err
	}
	return &ArtifactStore{root: root, owner: owner}, nil
}

// Register adds the store to a resolver registry under its owner.
func (s *ArtifactStore) Register(registry *domain.ArtifactResolverRegistry) error {
	if registry == nil {
		return fmt.Errorf("artifact store: nil registry")
	}
	return registry.Register(s.owner, s)
}

// Write stores content and returns its reference. Equal bytes return the same
// reference (idempotent) and different bytes a new one. An existing object is
// verified, never overwritten: a corrupt one is an error, not a repair.
//
// The creation time of a reference is the object's modification time, so
// rereading an artifact yields the same reference.
func (s *ArtifactStore) Write(mediaType string, content []byte) (domain.ArtifactRef, error) {
	if len(content) == 0 {
		return domain.ArtifactRef{}, fmt.Errorf("artifact store: refusing to store empty content")
	}
	hash := domain.ArtifactHash(content)
	rel, err := objectRel(hash)
	if err != nil {
		return domain.ArtifactRef{}, err
	}
	dirRel := filepath.Dir(rel)
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return domain.ArtifactRef{}, fmt.Errorf("artifact store: create root %q: %w", s.root, err)
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return domain.ArtifactRef{}, fmt.Errorf("artifact store: open root %q: %w", s.root, err)
	}
	defer root.Close()
	if err := ensureObjectDir(root, dirRel); err != nil {
		return domain.ArtifactRef{}, err
	}

	ref, err := s.existing(root, rel, hash, mediaType)
	if err == nil {
		return ref, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return domain.ArtifactRef{}, err
	}

	tmpRel, tmp, err := createExclusive(root, dirRel)
	if err != nil {
		return domain.ArtifactRef{}, err
	}
	discard := func() {
		tmp.Close()
		root.Remove(tmpRel)
	}
	if _, err := tmp.Write(content); err != nil {
		discard()
		return domain.ArtifactRef{}, fmt.Errorf("artifact store: write temporary object: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		discard()
		return domain.ArtifactRef{}, fmt.Errorf("artifact store: sync temporary object: %w", err)
	}
	if err := tmp.Close(); err != nil {
		root.Remove(tmpRel)
		return domain.ArtifactRef{}, fmt.Errorf("artifact store: close temporary object: %w", err)
	}
	if err := verifyObject(root, tmpRel, hash, int64(len(content))); err != nil {
		root.Remove(tmpRel)
		return domain.ArtifactRef{}, err
	}
	if err := root.Link(tmpRel, rel); err != nil {
		root.Remove(tmpRel)
		if errors.Is(err, fs.ErrExist) {
			// Another writer published the same bytes first: its object is
			// identical by construction, so reuse it instead of clobbering.
			return s.existing(root, rel, hash, mediaType)
		}
		return domain.ArtifactRef{}, fmt.Errorf("artifact store: publish %s: %w", hash, err)
	}
	root.Remove(tmpRel)
	if err := syncDir(root, dirRel); err != nil {
		return domain.ArtifactRef{}, err
	}
	return s.existing(root, rel, hash, mediaType)
}

// Resolve returns the exact bytes a reference identifies, or a typed error;
// never empty content with a nil error (ADR 0047 D2/D6).
func (s *ArtifactStore) Resolve(ctx context.Context, ref domain.ArtifactRef) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	if ref.Owner != s.owner {
		return nil, fmt.Errorf("%w: store owns %q, reference names %q", domain.ErrArtifactOwnerUnknown, s.owner, ref.Owner)
	}
	rel, err := objectRel(ref.Hash)
	if err != nil {
		return nil, err
	}
	file, err := OpenConfined(s.root, rel)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", domain.ErrArtifactNotFound, ref.Hash)
		}
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("artifact store: read %s: %w", ref.Hash, err)
	}
	if int64(len(content)) != ref.Size || domain.ArtifactHash(content) != ref.Hash {
		return nil, fmt.Errorf("%w: %s does not match its reference", domain.ErrArtifactCorrupt, ref.Hash)
	}
	return content, nil
}

// Path returns the confined path of the object a reference names, for the
// owner that hands a local file to its own consumer (ADR 0047 D2).
func (s *ArtifactStore) Path(ref domain.ArtifactRef) (string, error) {
	if err := ref.Validate(); err != nil {
		return "", err
	}
	if ref.Owner != s.owner {
		return "", fmt.Errorf("%w: store owns %q, reference names %q", domain.ErrArtifactOwnerUnknown, s.owner, ref.Owner)
	}
	rel, err := objectRel(ref.Hash)
	if err != nil {
		return "", err
	}
	return ConfinedPath(s.root, rel)
}

// existing verifies the object at rel and returns its reference, or
// fs.ErrNotExist, ErrUnsafePath or ErrArtifactCorrupt.
func (s *ArtifactStore) existing(root *os.Root, rel, hash, mediaType string) (domain.ArtifactRef, error) {
	info, err := root.Lstat(rel)
	if err != nil {
		return domain.ArtifactRef{}, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return domain.ArtifactRef{}, fmt.Errorf("%w: %q is a symlink", ErrUnsafePath, rel)
	}
	if !info.Mode().IsRegular() {
		return domain.ArtifactRef{}, fmt.Errorf("%w: %q is not a regular file", domain.ErrArtifactCorrupt, rel)
	}
	content, err := root.ReadFile(rel)
	if err != nil {
		return domain.ArtifactRef{}, fmt.Errorf("artifact store: read %q: %w", rel, err)
	}
	if got := domain.ArtifactHash(content); got != hash {
		return domain.ArtifactRef{}, fmt.Errorf("%w: %q holds %s, want %s", domain.ErrArtifactCorrupt, rel, got, hash)
	}
	return domain.NewArtifactRef(s.owner, mediaType, content, info.ModTime().UTC())
}

// objectRel maps a content identity to its confined location below the root.
func objectRel(hash string) (string, error) {
	digest, ok := strings.CutPrefix(hash, domain.ArtifactHashPrefix)
	if !ok || len(digest) != 64 {
		return "", fmt.Errorf("artifact store: invalid hash %q", hash)
	}
	return filepath.Join(artifactObjectDir, digest[:2], digest), nil
}

// ensureObjectDir creates dirRel one component at a time, refusing symlinks
// and non-directories (ADR 0047 D7).
func ensureObjectDir(root *os.Root, dirRel string) error {
	current := ""
	for _, part := range strings.Split(filepath.Clean(dirRel), string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			if err := root.Mkdir(current, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("artifact store: create %q: %w", current, err)
			}
			info, err = root.Lstat(current)
		}
		if err != nil {
			return fmt.Errorf("artifact store: stat %q: %w", current, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("%w: %q is not a plain directory", ErrUnsafePath, current)
		}
	}
	return nil
}

// createExclusive creates a 0600 temporary file in dirRel below root.
func createExclusive(root *os.Root, dirRel string) (string, *os.File, error) {
	for range 100 {
		var suffix [8]byte
		if _, err := rand.Read(suffix[:]); err != nil {
			return "", nil, fmt.Errorf("artifact store: name temporary object: %w", err)
		}
		rel := filepath.Join(dirRel, ".tmp-"+hex.EncodeToString(suffix[:]))
		file, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", nil, fmt.Errorf("artifact store: create temporary object: %w", err)
		}
		return rel, file, nil
	}
	return "", nil, fmt.Errorf("artifact store: no free temporary name in %q", dirRel)
}

// verifyObject rereads a written object and proves its size and hash.
func verifyObject(root *os.Root, rel, hash string, size int64) error {
	content, err := root.ReadFile(rel)
	if err != nil {
		return fmt.Errorf("artifact store: verify %q: %w", rel, err)
	}
	if int64(len(content)) != size || domain.ArtifactHash(content) != hash {
		return fmt.Errorf("%w: %q does not hold the bytes that were written", domain.ErrArtifactCorrupt, rel)
	}
	return nil
}

// syncDir flushes the directory entry of a published object.
func syncDir(root *os.Root, rel string) error {
	dir, err := root.Open(rel)
	if err != nil {
		return fmt.Errorf("artifact store: open directory %q: %w", rel, err)
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("artifact store: sync directory %q: %w", rel, err)
	}
	return nil
}
