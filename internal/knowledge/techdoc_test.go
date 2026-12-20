package knowledge

import (
	"context"
	"testing"
)

// TestTechDocValidate table: valid entries pass, missing fields fail.
func TestTechDocValidate(t *testing.T) {
	valid := TechDoc{LibraryID: "/go.etcd.io/bbolt", Technology: "bbolt", Content: "doc"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid TechDoc: %v", err)
	}
	cases := []struct {
		name string
		doc  TechDoc
	}{
		{"no library id", TechDoc{Technology: "bbolt", Content: "doc"}},
		{"no technology", TechDoc{LibraryID: "/go.etcd.io/bbolt", Content: "doc"}},
		{"no content", TechDoc{LibraryID: "/go.etcd.io/bbolt", Technology: "bbolt"}},
	}
	for _, tc := range cases {
		if err := tc.doc.Validate(); err == nil {
			t.Fatalf("%s: expected an error, got none", tc.name)
		}
	}
}

// TestTechDocComputeHashIsDeterministic pins the hash to be stable.
func TestTechDocComputeHashIsDeterministic(t *testing.T) {
	a := TechDoc{LibraryID: "/x", Technology: "x", Content: "c"}
	b := TechDoc{LibraryID: "/x", Technology: "x", Content: "c"}
	a.ComputeHash()
	b.ComputeHash()
	if a.Hash == "" || a.Hash != b.Hash {
		t.Fatalf("hashes differ: %q vs %q", a.Hash, b.Hash)
	}
	c := TechDoc{LibraryID: "/x", Technology: "x", Content: "different"}
	c.ComputeHash()
	if c.Hash == a.Hash {
		t.Fatalf("different content produced the same hash")
	}
}

// TestTechDocRefCarriesTheIndexFields pins Ref to copy the index fields.
func TestTechDocRefCarriesTheIndexFields(t *testing.T) {
	d := TechDoc{LibraryID: "/l", Technology: "t", Version: "v1", Content: "c"}
	d.ComputeHash()
	r := d.Ref()
	if r.Technology != "t" || r.LibraryID != "/l" || r.Version != "v1" || r.Hash != d.Hash {
		t.Fatalf("Ref = %+v, want t//l/v1+%s", r, d.Hash)
	}
}

// beware: this file must not import bbolt or the other context adapters;
// the compile-time assertions live in the adapter package.
var _ = context.Background
