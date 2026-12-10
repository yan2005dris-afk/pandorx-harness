package run_flow

import (
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// BuildStepRecord assembles a StepRecord from the common inputs. Findings is
// only set for lens steps.
//
// The input hash is the attestation of what the step received: in a flow it is
// the hash of the previous step's output, and in a delegation it is the hash of
// the task. The record binds it, so a sealed step proves which input produced
// it, and not merely that some prompt ran.
func BuildStepRecord(
	lineageID, stepID, parentStepID string,
	sequence int,
	kind orchestration.StepKind,
	lens orchestration.Lens,
	ref *orchestration.ProviderRef,
	inputHash string,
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
		PromptHash:        inputHash,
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
