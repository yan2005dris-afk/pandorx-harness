package lineage

import (
	"strings"
	"testing"
)

func validProfile() Profile {
	return Profile{
		Schema: SchemaProfile,
		Name:   "demo",
		Detect: ProfileDetect{Signals: []string{"entrypoint.frontend"}},
		Roles: map[string]RoleProfile{
			"implementer": {Guidelines: []string{"style"}},
			"reviewer":    {Lenses: []string{"specs-contract"}},
		},
		Verify:     []VerifyCommand{{Name: "test", Command: "go test ./..."}},
		Guidelines: map[string]string{"style": "# Style\n"},
	}
}

func TestProfileValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(p *Profile)
		wantErr string
	}{
		{"valid", func(p *Profile) {}, ""},
		{"empty name", func(p *Profile) { p.Name = " " }, "name"},
		{"bad name chars", func(p *Profile) { p.Name = "Bad Name" }, "name"},
		{"wrong schema", func(p *Profile) { p.Schema = "x/v9" }, "schema"},
		{"unknown role", func(p *Profile) { p.Roles["janitor"] = RoleProfile{} }, "unknown role"},
		{"unknown lens", func(p *Profile) {
			p.Roles["reviewer"] = RoleProfile{Lenses: []string{"ghost-lens"}}
		}, "unknown lens"},
		{"domain lens a11y is valid", func(p *Profile) {
			p.Roles["reviewer"] = RoleProfile{Lenses: []string{"a11y"}}
		}, ""},
		{"domain lens responsive is valid", func(p *Profile) {
			p.Roles["reviewer"] = RoleProfile{Lenses: []string{"responsive"}}
		}, ""},
		{"domain lens performance is valid", func(p *Profile) {
			p.Roles["reviewer"] = RoleProfile{Lenses: []string{"performance"}}
		}, ""},
		{"mixed native and domain lenses", func(p *Profile) {
			p.Roles["reviewer"] = RoleProfile{Lenses: []string{"specs-contract", "a11y", "responsive"}}
		}, ""},
		{"lenses on non reviewer", func(p *Profile) {
			p.Roles["implementer"] = RoleProfile{Lenses: []string{"specs-contract"}}
		}, "lenses"},
		{"missing guideline", func(p *Profile) {
			p.Roles["implementer"] = RoleProfile{Guidelines: []string{"ghost"}}
		}, "guideline"},
		{"verify without command", func(p *Profile) { p.Verify = []VerifyCommand{{Name: "t"}} }, "verify"},
		{"duplicate verify name", func(p *Profile) {
			p.Verify = []VerifyCommand{{Name: "t", Command: "a"}, {Name: "t", Command: "b"}}
		}, "duplicate"},
		{"empty signal", func(p *Profile) { p.Detect.Signals = []string{""} }, "signal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validProfile()
			tt.mutate(&p)
			err := p.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestProfileMatches(t *testing.T) {
	p := validProfile()
	p.Detect.Dependencies = []string{"react"}
	tests := []struct {
		name    string
		signals []string
		deps    []string
		want    bool
	}{
		{"signal match", []string{"entrypoint.frontend"}, nil, true},
		{"dependency match", nil, []string{"react"}, true},
		{"no match", []string{"entrypoint.cli"}, []string{"cobra"}, false},
		{"empty", nil, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := p.Matches(tt.signals, tt.deps); got != tt.want {
				t.Fatalf("Matches = %v, want %v", got, tt.want)
			}
		})
	}
}
