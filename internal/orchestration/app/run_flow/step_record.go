package run_flow

import (
	"time"

	contextmgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// RecordOwnEstimate persists the harness's own count of the step: the
// heuristic counter (the same one A42 uses, identified by id and version)
// over the prompt that was sent and the output that came back. The provider
// counts stay in their own fields for reconciliation and never decide
// (ADR 0046 D3).
func RecordOwnEstimate(sr *orchestration.StepRecord, prompt, output string) {
	if sr == nil {
		return
	}
	counter := contextmgmt.NewHeuristicCounter()
	sr.EstimatedTokens = counter.CountTokens(prompt) + counter.CountTokens(output)
	sr.EstimateCounter = CounterID
}

// BuildStepRecord assembles a StepRecord from the common inputs. Findings is
// only set for lens steps.
//
// promptHash is the hash of the exact prompt the provider received, never the
// hash of the task or of a reference the prompt was built from (ADR 0034 §9).
// A step that ran with a frozen manifest gets the manifest's prompt_hash via
// AttachPromptProvenance.
func BuildStepRecord(
	lineageID, stepID, parentStepID string,
	sequence int,
	kind orchestration.StepKind,
	lens orchestration.Lens,
	ref *orchestration.ProviderRef,
	promptHash string,
	resp ProviderResponse,
	startedAt time.Time,
	findings []orchestration.Finding,
) *orchestration.StepRecord {
	sr := &orchestration.StepRecord{
		Schema:            orchestration.SchemaStepRecord,
		StepID:            stepID,
		LineageID:         lineageID,
		ParentStepID:      parentStepID,
		Sequence:          sequence,
		Kind:              kind,
		Lens:              lens,
		Provider:          ref.Provider,
		Model:             ref.Model,
		PromptHash:        promptHash,
		OutputHash:        governance.HashString(resp.Output),
		Output:            resp.Output,
		TokensIn:          resp.TokensIn,
		TokensOut:         resp.TokensOut,
		CostUSD:           resp.CostUSD,
		TokensInMeasured:  resp.TokensInMeasured,
		TokensOutMeasured: resp.TokensOutMeasured,
		CostMeasured:      resp.CostMeasured,
		DurationMs:        resp.DurationMs,
		StartedAt:         startedAt,
		Findings:          findings,
		ProviderSessionID: resp.SessionID,
	}
	if resp.DurationMs == 0 {
		sr.DurationMs = time.Since(startedAt).Milliseconds()
	}
	return sr
}

// AttachPromptProvenance binds the frozen manifest to the step it describes:
// PromptHash becomes the manifest's prompt_hash (the hash of the whole
// prompt), PackageID names the manifest and PackageRef points at the stored
// bytes. A nil package or reference leaves the step untouched, so a legacy
// step keeps the value it was sealed with.
func AttachPromptProvenance(sr *orchestration.StepRecord, pkg *ContextPackage, ref *sdomain.ArtifactRef) {
	if sr == nil || pkg == nil {
		return
	}
	sr.PromptHash = pkg.PromptHash
	sr.PackageID = pkg.PackageID
	sr.PackageRef = ref
}

// SelectCapabilityRecords picks the capabilities a profile references out of
// the catalog. A reference the catalog does not hold yields no record: the
// profile resolution already refuses a role that references a capability it
// does not hold, so an absent one here means the catalog changed underneath.
func SelectCapabilityRecords(profile governance.AgentProfile, skills []governance.Skill, servers []governance.MCPServer) CapabilityRecords {
	records := CapabilityRecords{Profile: profile, ToolAllowlist: append([]string{}, profile.ToolAllowlist...)}
	for _, id := range profile.SkillIDs {
		for _, skill := range skills {
			if skill.ID == id {
				records.Skills = append(records.Skills, skill)
				break
			}
		}
	}
	for _, id := range profile.MCPServerIDs {
		for _, server := range servers {
			if server.ID == id {
				records.MCPServers = append(records.MCPServers, server)
				break
			}
		}
	}
	return records
}
