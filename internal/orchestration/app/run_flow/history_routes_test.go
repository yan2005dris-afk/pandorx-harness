package run_flow_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestEveryRoleReplaysPersistedHistory is A42 WU4: every role route decides
// resume versus replay by declaration and replays persisted identities.
func TestEveryRoleReplaysPersistedHistory(t *testing.T) {
	for name, continuity := range map[string]bool{"replay": false, "resume": true} {
		t.Run(name, func(t *testing.T) {
			spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
			if err != nil {
				t.Fatalf("parse flow: %v", err)
			}
			caps := run_flow.ProviderCapabilitySet{SessionContinuity: continuity}
			pA := &scriptedProvider{name: "a", capabilities: &caps, resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
			pB := &scriptedProvider{name: "b", capabilities: &caps, resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code"}}}
			lens := run_flow.ProviderResponse{Output: "lens output"}
			pC := &scriptedProvider{name: "c", capabilities: &caps, resp: []run_flow.ProviderResponse{lens, lens, lens, lens}}
			if _, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
				FlowSpec: spec, Task: "task", Providers: []run_flow.Provider{pA, pB, pC}, Sink: newMemorySink(),
			}); err != nil {
				t.Fatalf("Run: %v", err)
			}

			for role, provider := range map[string]*scriptedProvider{"implementer": pB, "reviewer": pC} {
				got := provider.requests[0]
				if continuity {
					if len(got.History) != 0 {
						t.Fatalf("%s replayed %#v while the session could be resumed", role, got.History)
					}
					continue
				}
				if got.SessionID != "" || len(got.History) == 0 {
					t.Fatalf("%s received neither session nor history", role)
				}
				for _, turn := range got.History {
					if turn.ID == "" || turn.Role == "" || strings.Contains(turn.Content, "Continue the work") {
						t.Fatalf("%s replayed %#v", role, turn)
					}
				}
			}
		})
	}
}
