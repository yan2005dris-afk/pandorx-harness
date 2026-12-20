package lineage

import (
	"strings"
	"testing"
)

func TestFlowSpecProfileOverride(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want []string
	}{
		{"absent", validFlowYAML, nil},
		{"several profiles", "profile: [backend-go, frontend]\n" + validFlowYAML, []string{"backend-go", "frontend"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := ParseFlowSpec([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if strings.Join(spec.Profiles, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("Profiles = %v, want %v", spec.Profiles, tt.want)
			}
		})
	}
}
