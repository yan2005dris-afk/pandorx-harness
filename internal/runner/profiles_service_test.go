package runner

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

func TestFromInspection(t *testing.T) {
	tests := []struct {
		name string
		in   *project.Inspection
		want ProfilesRequest
	}{
		{"nil keeps override", nil, ProfilesRequest{Override: []string{"x"}}},
		{"signals and deps", &project.Inspection{
			Signals:      []project.Signal{{Name: "entrypoint.frontend", Evidence: "package.json: react"}},
			Dependencies: []string{"react"},
		}, ProfilesRequest{Override: []string{"x"}, Signals: []string{"entrypoint.frontend"}, Dependencies: []string{"react"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FromInspection(tt.in, []string{"x"}); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

type fakeCatalog struct {
	list []orchestration.Profile
	err  error
}

func (f fakeCatalog) List(context.Context) ([]orchestration.Profile, error) { return f.list, f.err }

func prof(name string, signals, deps []string) orchestration.Profile {
	return orchestration.Profile{
		Schema: orchestration.SchemaProfile, Name: name,
		Detect: orchestration.ProfileDetect{Signals: signals, Dependencies: deps},
	}
}

func names(ps []orchestration.Profile) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

func TestServiceSelect(t *testing.T) {
	cat := fakeCatalog{list: []orchestration.Profile{
		prof("backend-go", []string{"entrypoint.backend", "entrypoint.cli"}, nil),
		prof("frontend", []string{"entrypoint.frontend"}, []string{"react", "vue", "svelte"}),
	}}
	tests := []struct {
		name    string
		cat     Catalog
		req     ProfilesRequest
		want    []string
		wantErr bool
	}{
		{"override wins over detection", cat, ProfilesRequest{Override: []string{"frontend"}, Signals: []string{"entrypoint.backend"}}, []string{"frontend"}, false},
		{"override preserves order", cat, ProfilesRequest{Override: []string{"frontend", "backend-go"}}, []string{"frontend", "backend-go"}, false},
		{"override unknown", cat, ProfilesRequest{Override: []string{"nope"}}, nil, true},
		{"detect frontend by signal", cat, ProfilesRequest{Signals: []string{"entrypoint.frontend"}}, []string{"frontend"}, false},
		{"detect frontend by dependency", cat, ProfilesRequest{Dependencies: []string{"svelte"}}, []string{"frontend"}, false},
		{"monorepo yields both", cat, ProfilesRequest{Signals: []string{"entrypoint.backend", "entrypoint.frontend"}}, []string{"backend-go", "frontend"}, false},
		{"nothing detected falls back to default", cat, ProfilesRequest{}, []string{"backend-go"}, false},
		{"catalog error", fakeCatalog{err: errors.New("boom")}, ProfilesRequest{}, nil, true},
		{"default missing from catalog", fakeCatalog{list: []orchestration.Profile{prof("frontend", nil, nil)}}, ProfilesRequest{}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewProfilesService(tt.cat).Select(context.Background(), tt.req)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && !reflect.DeepEqual(names(got), tt.want) {
				t.Fatalf("got %v, want %v", names(got), tt.want)
			}
		})
	}
}
