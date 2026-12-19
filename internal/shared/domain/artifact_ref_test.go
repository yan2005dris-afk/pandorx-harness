package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func testArtifactRef(t *testing.T, owner string, content []byte) ArtifactRef {
	t.Helper()
	ref, err := NewArtifactRef(owner, "text/markdown", content, time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("NewArtifactRef(%q): %v", owner, err)
	}
	return ref
}

func TestArtifactRefJSONRoundTrip(t *testing.T) {
	ref := testArtifactRef(t, "lineage", []byte("the plan"))

	data, err := json.Marshal(ref)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "path") {
		t.Errorf("a reference must not carry a path: %s", data)
	}

	var back ArtifactRef
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back != ref {
		t.Errorf("round trip = %+v, want %+v", back, ref)
	}
}

func TestNewArtifactRefIsContentAddressed(t *testing.T) {
	same := testArtifactRef(t, "lineage", []byte("same bytes"))
	other := testArtifactRef(t, "lineage", []byte("other bytes"))

	if same.Hash != ArtifactHash([]byte("same bytes")) {
		t.Errorf("hash = %q, want %q", same.Hash, ArtifactHash([]byte("same bytes")))
	}
	if same.Hash == other.Hash {
		t.Error("different bytes produced the same identity")
	}
	if same.Size != int64(len("same bytes")) {
		t.Errorf("size = %d, want %d", same.Size, len("same bytes"))
	}
	if same.Owner != "lineage" || same.Schema != ArtifactRefSchemaV1 {
		t.Errorf("unexpected reference metadata: %+v", same)
	}
}

func TestArtifactRefValidateRejectsMalformed(t *testing.T) {
	valid := testArtifactRef(t, "lineage", []byte("content"))
	cases := []struct {
		name   string
		mutate func(*ArtifactRef)
	}{
		{name: "zero reference", mutate: func(r *ArtifactRef) { *r = ArtifactRef{} }},
		{name: "wrong schema", mutate: func(r *ArtifactRef) { r.Schema = "pandorx.artifact_ref/v2" }},
		{name: "empty owner", mutate: func(r *ArtifactRef) { r.Owner = "" }},
		{name: "owner with a parent component", mutate: func(r *ArtifactRef) { r.Owner = ".." }},
		{name: "owner with a separator", mutate: func(r *ArtifactRef) { r.Owner = "lineage/store" }},
		{name: "hash without prefix", mutate: func(r *ArtifactRef) { r.Hash = strings.TrimPrefix(r.Hash, ArtifactHashPrefix) }},
		{name: "hash uppercase", mutate: func(r *ArtifactRef) { r.Hash = strings.ToUpper(r.Hash) }},
		{name: "hash short", mutate: func(r *ArtifactRef) { r.Hash = ArtifactHashPrefix + "abc" }},
		{name: "empty media type", mutate: func(r *ArtifactRef) { r.MediaType = "" }},
		{name: "media type with spaces", mutate: func(r *ArtifactRef) { r.MediaType = "text/markdown; charset" }},
		{name: "negative size", mutate: func(r *ArtifactRef) { r.Size = -1 }},
		{name: "zero date", mutate: func(r *ArtifactRef) { r.CreatedAt = time.Time{} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref := valid
			tc.mutate(&ref)
			if err := ref.Validate(); err == nil {
				t.Fatalf("Validate() accepted %+v", ref)
			}
		})
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("Validate() rejected a valid reference: %v", err)
	}
}

// fakeArtifactResolver is a hand-rolled owner for the registry tests.
type fakeArtifactResolver struct {
	content []byte
	err     error
	calls   int
}

func (f *fakeArtifactResolver) Resolve(_ context.Context, _ ArtifactRef) ([]byte, error) {
	f.calls++
	return f.content, f.err
}

func TestArtifactResolverRegistryResolvesThroughTheOwner(t *testing.T) {
	lineage := &fakeArtifactResolver{content: []byte("from lineage")}
	reports := &fakeArtifactResolver{content: []byte("from reports")}
	registry := NewArtifactResolverRegistry()
	if err := registry.Register("lineage", lineage); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("reports", reports); err != nil {
		t.Fatal(err)
	}

	got, err := registry.Resolve(context.Background(), testArtifactRef(t, "reports", []byte("from reports")))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if string(got) != "from reports" {
		t.Errorf("content = %q, want the reports owner's bytes", got)
	}
	if reports.calls != 1 || lineage.calls != 0 {
		t.Errorf("owners called: reports=%d lineage=%d, want 1 and 0", reports.calls, lineage.calls)
	}
}

func TestArtifactResolverRegistryRefusesUnknownOwner(t *testing.T) {
	registry := NewArtifactResolverRegistry()
	got, err := registry.Resolve(context.Background(), testArtifactRef(t, "ghost", []byte("content")))
	if !errors.Is(err, ErrArtifactOwnerUnknown) {
		t.Fatalf("error = %v, want ErrArtifactOwnerUnknown", err)
	}
	if got != nil {
		t.Errorf("content = %q, want nil", got)
	}
}

func TestArtifactResolverRegistryBrokenReferenceIsTyped(t *testing.T) {
	ref := testArtifactRef(t, "lineage", []byte("the artifact"))
	cases := []struct {
		name     string
		resolver *fakeArtifactResolver
		want     error
	}{
		{name: "missing", resolver: &fakeArtifactResolver{err: fs.ErrNotExist}, want: ErrArtifactNotFound},
		{name: "missing wrapped", resolver: &fakeArtifactResolver{err: fmt.Errorf("store: %w", fs.ErrNotExist)}, want: ErrArtifactNotFound},
		{name: "hash mismatch", resolver: &fakeArtifactResolver{content: []byte("different")}, want: ErrArtifactCorrupt},
		{name: "empty content", resolver: &fakeArtifactResolver{content: []byte{}}, want: ErrArtifactCorrupt},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registry := NewArtifactResolverRegistry()
			if err := registry.Register("lineage", tc.resolver); err != nil {
				t.Fatal(err)
			}
			got, err := registry.Resolve(context.Background(), ref)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if got != nil {
				t.Errorf("content = %q, want nil on error", got)
			}
		})
	}

	registry := NewArtifactResolverRegistry()
	if err := registry.Register("lineage", &fakeArtifactResolver{err: fs.ErrNotExist}); err != nil {
		t.Fatal(err)
	}
	_, err := registry.Resolve(context.Background(), ref)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("not-found error = %v, want it to wrap fs.ErrNotExist", err)
	}
}

func TestArtifactResolverRegistryRegisterValidates(t *testing.T) {
	registry := NewArtifactResolverRegistry()
	resolver := &fakeArtifactResolver{content: []byte("x")}
	if err := registry.Register("Lineage!", resolver); err == nil {
		t.Error("Register accepted an invalid owner")
	}
	if err := registry.Register("lineage", nil); err == nil {
		t.Error("Register accepted a nil resolver")
	}
	if err := registry.Register("lineage", resolver); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := registry.Register("lineage", resolver); err == nil {
		t.Error("Register accepted a duplicate owner")
	}
	if _, err := registry.Resolve(context.Background(), ArtifactRef{}); err == nil || errors.Is(err, ErrArtifactOwnerUnknown) {
		t.Errorf("Resolve(zero) error = %v, want a validation error before the owner lookup", err)
	}
}
