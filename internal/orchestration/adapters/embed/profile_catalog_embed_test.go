package embed

import (
	"context"
	"testing"
	"testing/fstest"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestCatalogEmbedBuiltins(t *testing.T) {
	ps, err := NewProfileCatalogEmbed().List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	byName := map[string]orchestration.Profile{}
	for _, p := range ps {
		byName[p.Name] = p
	}
	for _, want := range []string{"backend-go", "frontend"} {
		if _, ok := byName[want]; !ok {
			t.Fatalf("missing builtin profile %q", want)
		}
	}
	t.Run("backend-go reproduces current behavior", func(t *testing.T) {
		p := byName["backend-go"]
		if len(p.Verify) != 1 || p.Verify[0].Name != "test" || p.Verify[0].Command != "go test ./... -count=1" {
			t.Fatalf("verify = %+v", p.Verify)
		}
		got := p.Roles["reviewer"].Lenses
		want := make([]string, len(orchestration.NativeLenses()))
		for i, l := range orchestration.NativeLenses() {
			want[i] = string(l)
		}
		if len(got) != len(want) {
			t.Fatalf("lenses = %v, want native %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("lenses = %v, want native %v", got, want)
			}
		}
	})
	t.Run("frontend detects react vue svelte", func(t *testing.T) {
		p := byName["frontend"]
		if !p.Matches([]string{"entrypoint.frontend"}, nil) || !p.Matches(nil, []string{"vue"}) {
			t.Fatal("frontend must match signal and dependencies")
		}
	})
}

func TestCatalogEmbedRejectsInvalid(t *testing.T) {
	head := "schema: " + orchestration.SchemaProfile + "\n"
	tests := []struct {
		name string
		fs   fstest.MapFS
	}{
		{"unknown lens", fstest.MapFS{"profiles/x/profile.yaml": {Data: []byte(head + "name: x\nroles:\n  reviewer:\n    lenses: [ghost-lens]\n")}}},
		{"name differs from dir", fstest.MapFS{"profiles/x/profile.yaml": {Data: []byte(head + "name: y\n")}}},
		{"missing guideline file", fstest.MapFS{"profiles/x/profile.yaml": {Data: []byte(head + "name: x\nroles:\n  implementer:\n    guidelines: [ghost]\n")}}},
		{"bad yaml", fstest.MapFS{"profiles/x/profile.yaml": {Data: []byte("::: not yaml")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := newProfileCatalogFS(tt.fs).List(context.Background()); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	t.Run("guideline loaded", func(t *testing.T) {
		m := fstest.MapFS{
			"profiles/x/profile.yaml":    {Data: []byte(head + "name: x\nroles:\n  implementer:\n    guidelines: [g]\n")},
			"profiles/x/guidelines/g.md": {Data: []byte("# G\n")},
		}
		ps, err := newProfileCatalogFS(m).List(context.Background())
		if err != nil || ps[0].Guidelines["g"] != "# G\n" {
			t.Fatalf("ps=%v err=%v", ps, err)
		}
	})
}
