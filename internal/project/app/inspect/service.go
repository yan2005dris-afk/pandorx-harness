// Package inspect derives the onboarding stage answers of ADR 0009 from what
// a workspace actually contains.
//
// The inspection is deterministic: the same workspace always yields the same
// facts and the same proposals. Nothing here asks a model anything, and
// nothing here guesses. A stage is proposed only when the repository holds
// positive evidence for it, and the proposal carries that evidence so the
// human checks the proposal instead of trusting it.
//
// A stage with no evidence produces no proposal and stays open for the
// interview. That is the discipline the whole design rests on: the eight
// stages are always resolved, but only the ones the repository can answer
// are answered on its behalf.
package inspect

import (
	"context"
	"fmt"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// The option labels of the ADR 0009 questions, verbatim. A proposal uses
// the same text the human would see, so a confirmed proposal and an
// answered question are indistinguishable downstream.
const (
	optionNatureDataPipeline = "Data pipeline / analytics / ML model (batch processing, data intelligence)."
	optionNatureBackend      = "Backend API / Microservice (headless services, platform integration)."
	optionNatureFullStack    = "Full-stack application (B2B SaaS or B2C user-facing product)."
	optionNatureCLI          = "CLI tool / developer utility (internal automation or engineering tooling)."
	optionNatureLibrary      = "Library / SDK / package (shared reusable capability)."

	optionMaturityProduction = "Production system / ongoing evolution: active users, preserve contracts and uptime."

	optionLoadLow      = "Low concurrency / single user / local execution."
	optionLoadModerate = "Moderate concurrency (< 1,000 req/min), standard web traffic."
	optionLoadHigh     = "High concurrency with traffic spikes (needs queues, workers, caching)."
	optionLoadRealtime = "Real-time / streaming (WebSockets, SSE, event-driven)."

	optionDataRelational = "Relational database (PostgreSQL, MySQL, SQLite)."
	optionDataDocument   = "Document store (MongoDB, DynamoDB)."
	optionDataCache      = "In-memory / cache-first (Redis, Memcached)."
	optionDataFile       = "File-based / object storage (S3, local filesystem, Parquet)."
	optionDataStateless  = "No persistent storage needed (stateless)."

	optionAuthNone   = "No authentication needed (public tool or internal script)."
	optionAuthAPIKey = "Simple API key / token-based auth."
	optionAuthFull   = "Full user authentication (login, registration, sessions/JWT)."
	optionAuthOAuth2 = "OAuth2 / SSO integration (Google, GitHub, enterprise IdP)."
	optionAuthRBAC   = "Multi-tenant with role-based access control (RBAC/ABAC)."

	optionTestUnit    = "Unit tests only for critical business logic."
	optionTestCI      = "Unit + integration tests with CI automation."
	optionTestPyramid = "Full test pyramid (unit + integration + E2E)."
	optionTestManual  = "No automated tests for now (manual QA only)."

	optionDeployLocal      = "Local only / no deployment (scripts, notebooks, CLI tools)."
	optionDeployContainer  = "Single container (Docker / Podman) on a VPS or local server."
	optionDeployCompose    = "Container orchestration (Docker Compose / Podman Quadlet)."
	optionDeployKubernetes = "Kubernetes / cloud-native (AWS ECS, GKE, etc.)."
	optionDeployServerless = "Serverless (AWS Lambda, Cloud Functions, Vercel)."

	optionObsNone    = "Not needed (local tool / learning project)."
	optionObsLogging = "Basic structured logging (stdout / file)."
	optionObsCentral = "Centralized logging + error tracking (Sentry, Datadog, etc.)."
	optionObsFull    = "Full observability: logs + metrics + traces (OpenTelemetry)."
)

// stageRule says that a detected signal implies an option of a stage.
//
// The rules of a stage are tried in order and the first match wins, so the
// order encodes specificity: the shape that excludes the others comes first.
// A rule with an "also" field needs a second signal to match.
type stageRule struct {
	signal string
	also   string
	option string
	label  string
}

// stageRules maps a stage to the rules that can answer it.
//
// The scope of the project has no rule. It is a business fact, not a
// repository fact: a repository can show that it deploys to Kubernetes, but
// it cannot show whether the project is a proof of concept, an internal tool
// or a product for external users. That stage stays open for the interview
// instead of being guessed from a Dockerfile.
var stageRules = map[project.Stage][]stageRule{
	project.StageSystemNature: {
		{signal: "entrypoint.data", option: "A", label: optionNatureDataPipeline},
		{signal: "entrypoint.desktop", option: "C", label: optionNatureFullStack},
		{signal: "entrypoint.frontend", option: "C", label: optionNatureFullStack},
		{signal: "entrypoint.backend", option: "B", label: optionNatureBackend},
		{signal: "entrypoint.cli", option: "D", label: optionNatureCLI},
		{signal: "entrypoint.library", option: "E", label: optionNatureLibrary},
	},
	project.StageScopeMVP: {
		{signal: "maturity.production", option: "B", label: optionMaturityProduction},
	},
	project.StageConcurrencyLoad: {
		{signal: "concurrency.realtime", option: "D", label: optionLoadRealtime},
		{signal: "concurrency.queue", option: "C", label: optionLoadHigh},
	},
	project.StageDataArchitecture: {
		{signal: "persistence.relational", option: "A", label: optionDataRelational},
		{signal: "persistence.document", option: "B", label: optionDataDocument},
		{signal: "persistence.embedded", option: "D", label: optionDataFile},
		{signal: "persistence.cache", option: "C", label: optionDataCache},
		{signal: "persistence.object", option: "D", label: optionDataFile},
	},
	project.StageAuthSecurity: {
		{signal: "auth.rbac", option: "E", label: optionAuthRBAC},
		{signal: "auth.oauth2", option: "D", label: optionAuthOAuth2},
		{signal: "auth.session", option: "C", label: optionAuthFull},
		{signal: "auth.apikey", option: "B", label: optionAuthAPIKey},
	},
	project.StageTestingStrategy: {
		{signal: "test.e2e", option: "C", label: optionTestPyramid},
		{signal: "test.ci", also: "test.unit", option: "B", label: optionTestCI},
		{signal: "test.unit", option: "A", label: optionTestUnit},
		{signal: "test.none", option: "D", label: optionTestManual},
	},
	project.StageInfrastructureDeployment: {
		{signal: "deploy.kubernetes", option: "D", label: optionDeployKubernetes},
		{signal: "deploy.serverless", option: "E", label: optionDeployServerless},
		{signal: "deploy.compose", option: "C", label: optionDeployCompose},
		{signal: "deploy.container", option: "B", label: optionDeployContainer},
	},
	project.StageObservability: {
		{signal: "observability.otel", option: "D", label: optionObsFull},
		{signal: "observability.tracking", option: "C", label: optionObsCentral},
		{signal: "observability.logging", option: "B", label: optionObsLogging},
	},
}

// Service derives the stage proposals of a workspace.
type Service struct {
	reader WorkspaceReader
}

// NewService wires the service to a reader.
func NewService(reader WorkspaceReader) *Service {
	return &Service{reader: reader}
}

// Inspect reads the workspace and returns the raw facts found in it.
func (s *Service) Inspect(ctx context.Context, dir string) (*project.Inspection, error) {
	if s == nil || s.reader == nil {
		return nil, fmt.Errorf("inspect: reader is required")
	}
	if dir == "" {
		return nil, fmt.Errorf("inspect: directory is required")
	}
	inspection, err := s.reader.Read(ctx, dir)
	if err != nil {
		return nil, err
	}
	if inspection == nil {
		return nil, fmt.Errorf("inspect: reader returned no inspection")
	}
	if err := inspection.Validate(); err != nil {
		return nil, fmt.Errorf("inspect: %w", err)
	}
	return inspection, nil
}

// Propose reads the workspace and returns one proposal per stage the
// repository holds positive evidence for.
//
// The proposals come back in the order the wizard asks the stages. A stage
// with no evidence produces no proposal, and stays open for the interview.
func (s *Service) Propose(ctx context.Context, dir string) ([]project.StageProposal, error) {
	inspection, err := s.Inspect(ctx, dir)
	if err != nil {
		return nil, err
	}
	proposals := []project.StageProposal{}
	for _, stage := range project.Stages {
		rule, ok := matchRule(stage, inspection)
		if !ok {
			continue
		}
		evidence := inspection.EvidenceFor(rule.signal)
		if rule.also != "" {
			evidence = append(evidence, inspection.EvidenceFor(rule.also)...)
		}
		proposal := project.StageProposal{
			Stage:    stage,
			Option:   rule.option,
			Label:    rule.label,
			Evidence: evidence,
		}
		justification, guardrails := stageKnowledge(stage, rule.signal, inspection)
		proposal.Justification = justification
		proposal.Guardrails = guardrails
		if err := proposal.Validate(); err != nil {
			return nil, fmt.Errorf("inspect: %w", err)
		}
		proposals = append(proposals, proposal)
	}
	return proposals, nil
}

// stageKnowledge derives the business "why" and the inviolable constraints
// an AI agent must respect, from the signal the inspector detected for a
// stage. It returns empty strings when the signal carries no KDD knowledge
// yet: the human fills those during the interview instead.
func stageKnowledge(stage project.Stage, signal string, _ *project.Inspection) (string, []string) {
	switch stage {
	case project.StageDataArchitecture:
		switch signal {
		case "persistence.embedded":
			return "La persistencia embebida en un solo archivo elimina dependencias externas de base de datos y simplifica el despliegue.",
				[]string{"Abrir la base de datos por llamada y cerrar antes de devolver", "Nunca acceder a la base de datos desde dos procesos simultáneamente"}
		case "persistence.relational":
			return "", []string{"Nunca eliminar el aislamiento transaccional de la base de datos relacional"}
		}
	case project.StageAuthSecurity:
		switch signal {
		case "auth.apikey":
			return "", []string{"Nunca escribir credenciales de API en el código fuente", "Rotar las claves de API regularmente"}
		}
	}
	return "", nil
}

// matchRule returns the first rule of the stage the inspection satisfies.
func matchRule(stage project.Stage, inspection *project.Inspection) (stageRule, bool) {
	for _, rule := range stageRules[stage] {
		if !inspection.Has(rule.signal) {
			continue
		}
		if rule.also != "" && !inspection.Has(rule.also) {
			continue
		}
		return rule, true
	}
	return stageRule{}, false
}

// UnproposedStages returns the stages that no proposal answers, in wizard
// order. Those are the stages the interview has to ask.
func UnproposedStages(proposals []project.StageProposal) []project.Stage {
	answered := make(map[project.Stage]bool, len(proposals))
	for _, p := range proposals {
		answered[p.Stage] = true
	}
	out := make([]project.Stage, 0, len(project.Stages))
	for _, stage := range project.Stages {
		if !answered[stage] {
			out = append(out, stage)
		}
	}
	return out
}
