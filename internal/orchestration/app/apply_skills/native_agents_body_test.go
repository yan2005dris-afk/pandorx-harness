package apply_skills

import (
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestNativeBodyCarriesTheConfiguredNativeAgents(t *testing.T) {
	agents := map[string]map[string]string{"claude-code": {"implementer": "senior-dev"}}
	s := &Service{}
	tests := []struct {
		name      string
		skillID   string
		multi     bool
		wantTable bool
	}{
		{"native pandorx skill", "pandorx", false, true},
		{"native delegate skill", "pandorx:delegate", false, true},
		{"multi-provider pandorx skill", "pandorx", true, false},
		{"unrelated native skill", "pandorx:status", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			skill := governance.Skill{ID: tt.skillID, Source: "builtin:" + tt.skillID}
			body, _, err := s.readBodyForMode(t.TempDir(), skill, tt.multi, agents)
			if err != nil {
				t.Fatal(err)
			}
			has := strings.Contains(string(body.Content), "| claude-code | implementer | `senior-dev` |")
			if has != tt.wantTable {
				t.Fatalf("table present = %t, want %t", has, tt.wantTable)
			}
			if has && body.Digest != digest(body.Content) {
				t.Fatal("digest must cover the appended section")
			}
		})
	}
}
