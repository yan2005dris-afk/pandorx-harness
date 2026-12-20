package run_flow

import (
	"context"
	"fmt"
	"strings"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// lensInvoker is the callback that executes a single lens against a provider.
// It receives the provider request built for that lens and returns the
// response. The callback is responsible for failover, retries, or any
// strategy the caller wants to apply.
//
// The second return value (failedAttempts) records which providers were tried
// and failed; the caller appends them to the StepRecord.
type lensInvoker func(ctx context.Context, req ProviderRequest) (ProviderResponse, []string, error)

// lensEmitter fires an event before and after each lens step. When nil, no
// events are emitted.
type lensEmitter func(lineageID, lensName, state string, phase EventPhase)

// runReviewerLenses executes one lens at a time: the step spec declares which
// lenses belong to the reviewer step and we run one provider call per lens,
// sealing one StepRecord per lens.
//
// All findings from the per-lens StepRecords are aggregated into a single
// LensResult appended at the end of the pass so decideTerminal sees one
// combined view per review pass.
//
// This function is the shared core of both runReviewer (flow path, with
// failover) and runDelegatedReviewer (delegated path, direct call + events).
func (s *Service) runReviewerLenses(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	step orchestration.StepSpec,
	rc renderContext,
	parentStepID string,
	stepsExecuted *int,
	invoker lensInvoker,
	emitter lensEmitter,
) (string, error) {
	ref := lookupProviderRef(req.FlowSpec, step.ProviderRef)
	if ref == nil {
		return "", fmt.Errorf("reviewer %q: provider_ref %q not in flow spec", step.Name, step.ProviderRef)
	}
	_, ok := lookupProvider(providers, step.ProviderRef)
	if !ok {
		return "", fmt.Errorf("reviewer %q: provider_ref %q not registered", step.Name, step.ProviderRef)
	}
	provider, _ := lookupProvider(providers, step.ProviderRef)
	match := stepKind(orchestration.StepKindLens)
	path, err := historyPath(req, provider, lineage, ref, lastProviderSession(lineage, match), projectHistory(lineage))
	if err != nil {
		return "", fmt.Errorf("reviewer %q: resume session: %w", step.Name, err)
	}

	currentParent := parentStepID
	passResults := make([]orchestration.LensResult, 0, len(step.Lenses))
	for _, lensRaw := range step.Lenses {
		lens, err := orchestration.ParseLens(lensRaw)
		if err != nil {
			return "", fmt.Errorf("reviewer %q: %w", step.Name, err)
		}
		stepID, err := orchestration.NewStepID()
		if err != nil {
			return "", err
		}
		startedAt := time.Now().UTC()
		lineage.SetCurrentStep(stepID, orchestration.StepKindLens, lens, startedAt)
		_ = req.Sink.Save(ctx, lineage)

		// Emit start event (when emitter is set).
		if emitter != nil {
			emitter(lineage.ID, string(lens), string(lineage.State), EventPhaseStart)
		}

		lensRC := rc
		lensRC.Lens = lens
		lensRC.LensMandate = lens.Mandate()
		rendered, err := renderTemplate(step.PromptTemplate, lensRC.toMap(), req.variablePolicy())
		if err != nil {
			return "", fmt.Errorf("reviewer %q lens %s: %w", step.Name, lens, err)
		}
		parts := promptParts{}
		if lensRC.LensMandate != "" && !strings.Contains(rendered.Text, lensRC.LensMandate) {
			parts.add("role_mandate", lensRC.LensMandate, localSource("Lens.Mandate"))
		}
		parts.add("step_template", rendered.Text, stepTemplateSource(lineage, step.Name))
		if lens == orchestration.LensSpecsContract {
			parts.add("plan_reference", reviewPlanReference(lineage, req.StorePath), localSource("PlanReference"))
		}
		prompt := parts.join()
		if err := s.checkExecutionBudget(req, lineage, prompt); err != nil {
			return "", err
		}
		call, err := freezeCall(ctx, req.Sink, lineage, ref, "reviewer", stepID, currentParent, parts, lensRC.toMap(), rendered.Unresolved, req.contextWindowFor(ref.Model))
		if err != nil {
			return "", err
		}
		prompt = call.Prompt

		providerReq := ProviderRequest{
			Provider: ref.Provider, Model: ref.Model, Prompt: prompt, WorkspaceDir: req.WorkspaceDir,
			Capabilities: capabilities[step.ProviderRef], CapabilityRecords: capabilityRecords(req.capabilityRecords, capabilities[step.ProviderRef]), Lens: lens, Vars: lensRC.toMap(), ContextPackage: call.Package,
			SessionID: path.SessionID, History: path.History, HistoryDegraded: path.Degraded,
			LiveWriter: req.LiveWriter,
		}
		resp, failedAttempts, err := invoker(ctx, providerReq)
		if err != nil {
			return "", fmt.Errorf("reviewer %q lens %s: %w", step.Name, lens, err)
		}
		call.Package.recordReported(resp)
		if resp.StopReason != "" {
			return "", fmt.Errorf("reviewer %q lens %s: provider stop_reason=%q",
				step.Name, lens, resp.StopReason)
		}

		findings, err := s.lensFindings(lens, resp)
		if err != nil {
			return "", fmt.Errorf("reviewer %q lens %s: %w", step.Name, lens, err)
		}

		sr := BuildStepRecord(lineage.ID, stepID, currentParent, *stepsExecuted,
			orchestration.StepKindLens, lens, ref, call.Package.PromptHash, resp, startedAt, findings)
		AttachPromptProvenance(sr, call.Package, call.Ref)
		RecordOwnEstimate(sr, prompt, resp.Output)
		if len(failedAttempts) > 0 {
			sr.FailedAttempts = failedAttempts
		}
		if err := lineage.AppendStep(sr); err != nil {
			return "", fmt.Errorf("reviewer %q lens %s: append: %w", step.Name, lens, err)
		}
		passResults = append(passResults, orchestration.LensResult{Lens: lens, Findings: findings})
		*stepsExecuted++
		currentParent = stepID

		// Emit end event (when emitter is set).
		if emitter != nil {
			emitter(lineage.ID, string(lens), string(lineage.State), EventPhaseEnd)
		}
	}

	// Build one combined LensResult covering every lens in this pass.
	combined := combineLensResults(passResults)
	if err := lineage.AppendLensResult(combined); err != nil {
		return "", fmt.Errorf("reviewer %q: append combined lens result: %w", step.Name, err)
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return "", fmt.Errorf("reviewer %q: persist: %w", step.Name, err)
	}
	return currentParent, nil
}

// renderReviewPrompt carries the lens mandate through custom templates too.
func renderReviewPrompt(template string, rc renderContext) (string, error) {
	rendered, err := renderTemplate(template, rc.toMap(), VariablePolicy{})
	if err != nil {
		return "", err
	}
	prompt := rendered.Text
	if rc.LensMandate != "" && !strings.Contains(prompt, rc.LensMandate) {
		return rc.LensMandate + "\n\n" + prompt, nil
	}
	return prompt, nil
}

// reviewPlanReference gives the specs lens the same plan used by the scope gate.
func reviewPlanReference(lineage *orchestration.Lineage, storePath string) string {
	step := latestPlanStep(lineage)
	if step == nil {
		return ""
	}
	ref := PreviousOutputRef{LineageID: lineage.ID, StepID: step.StepID, StorePath: storePath}
	return "\n\nPlan under review:\n" + ref.Render()
}
