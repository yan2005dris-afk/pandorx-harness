package project

import (
	"fmt"
)

// The questions of the wizard, verbatim from ADR 0009. The text, the
// options and their letters are the contract between the wizard and the
// human: a confirmed proposal and an answered question are indistinguishable
// downstream, so both carry the same labels.
//
// The letters are part of the contract too. A stored decision names the
// option by letter, and a letter that moves to a different option silently
// rewrites the meaning of every decision ever stored.

// Option is one option of a question.
type Option struct {
	// Letter is the option letter, from "A" onwards.
	Letter string `json:"letter"`

	// Label is the option text.
	Label string `json:"label"`

	// Detail is the guidance that goes with the option, if any.
	Detail string `json:"detail,omitempty"`

	// FreeText tells that the option expects the human to write the
	// answer. The "Other" option of every question does.
	FreeText bool `json:"free_text,omitempty"`

	// FollowUps are the conditional questions asked when the human picks
	// this option. Multiple follow-ups let one option capture several
	// pieces of context (for example the protected-contracts follow-up
	// plus a business justification and the guardrails an AI agent must
	// respect).
	FollowUps []*Question `json:"follow_ups,omitempty"`
}

// Question is a question of the wizard: one of the eight stage questions, or
// a conditional follow-up of one of them.
type Question struct {
	// ID identifies the question. A stage question uses the stage name; a
	// follow-up uses "<stage>.<name>".
	ID string `json:"id"`

	// Title is the short name of the question.
	Title string `json:"title"`

	// Text is the question itself.
	Text string `json:"text"`

	// Options are the choices, in order.
	Options []Option `json:"options"`
}

// Find returns the option with the given letter.
func (q Question) Find(letter string) (Option, bool) {
	for _, option := range q.Options {
		if option.Letter == letter {
			return option, true
		}
	}
	return Option{}, false
}

// FindOther returns the option that expects the human to write the answer.
func (q Question) FindOther() (Option, bool) {
	for _, option := range q.Options {
		if option.FreeText {
			return option, true
		}
	}
	return Option{}, false
}

// Validate reports whether the question is well formed.
func (q Question) Validate() error {
	if q.ID == "" {
		return fmt.Errorf("question: ID is required")
	}
	if q.Text == "" {
		return fmt.Errorf("question %q: text is required", q.ID)
	}
	if len(q.Options) == 0 {
		return fmt.Errorf("question %q: options are required", q.ID)
	}
	seen := map[string]bool{}
	for _, option := range q.Options {
		if option.Letter == "" {
			return fmt.Errorf("question %q: an option has no letter", q.ID)
		}
		if seen[option.Letter] {
			return fmt.Errorf("question %q: duplicate option %q", q.ID, option.Letter)
		}
		seen[option.Letter] = true
		if option.Label == "" {
			return fmt.Errorf("question %q: option %q has no label", q.ID, option.Letter)
		}
	}
	return nil
}

// StageQuestions returns the eight stage questions of ADR 0009, in the order
// the wizard asks them.
func StageQuestions() []Question {
	return []Question{
		{
			ID:    string(StageSystemNature),
			Title: "Nature and domain of the system",
			Text:  "What is the domain, business model and type of system you are building?",
			Options: []Option{
				{Letter: "A", Label: "Data pipeline / analytics / ML model (batch processing, data intelligence)."},
				{Letter: "B", Label: "Backend API / Microservice (headless services, platform integration)."},
				{Letter: "C", Label: "Full-stack application (B2B SaaS or B2C user-facing product)."},
				{Letter: "D", Label: "CLI tool / developer utility (internal automation or engineering tooling)."},
				{Letter: "E", Label: "Library / SDK / package (shared reusable capability)."},
				{Letter: "F", Label: "Other (specify).", FreeText: true},
			},
		},
		{
			ID:    string(StageScopeMVP),
			Title: "System maturity and intervention horizon",
			Text:  "What is the lifecycle maturity of this system and the scope of this intervention?",
			Options: []Option{
				{Letter: "A", Label: "Greenfield / new product: initial functional release with defined boundaries."},
				{Letter: "B", Label: "Production system / ongoing evolution: active users, preserve contracts and uptime."},
				{Letter: "C", Label: "Technical refactor / modernization: reduce technical debt, decouple components."},
				{Letter: "D", Label: "Maintenance / hardening: bug fixes, security enhancements, performance tuning."},
				{Letter: "E", Label: "Exploration / technical spike: scoped prototype validating technical feasibility."},
				{Letter: "F", Label: "Other (specify).", FreeText: true},
			},
		},
		{
			ID:    string(StageConcurrencyLoad),
			Title: "Concurrency, load and performance",
			Text:  "What is the expected usage volume and performance profile?",
			Options: []Option{
				{Letter: "A", Label: "Low concurrency / single user / local execution."},
				{Letter: "B", Label: "Moderate concurrency (< 1,000 req/min), standard web traffic."},
				{Letter: "C", Label: "High concurrency with traffic spikes (needs queues, workers, caching)."},
				{Letter: "D", Label: "Real-time / streaming (WebSockets, SSE, event-driven)."},
				{Letter: "E", Label: "Other (specify).", FreeText: true},
			},
		},
		{
			ID:    string(StageDataArchitecture),
			Title: "Data architecture and persistence",
			Text:  "How will the system store and manage data?",
			Options: []Option{
				{Letter: "A", Label: "Relational database (PostgreSQL, MySQL, SQLite)."},
				{Letter: "B", Label: "Document store (MongoDB, DynamoDB)."},
				{Letter: "C", Label: "In-memory / cache-first (Redis, Memcached)."},
				{Letter: "D", Label: "File-based / object storage (S3, local filesystem, Parquet)."},
				{Letter: "E", Label: "No persistent storage needed (stateless)."},
				{Letter: "F", Label: "Other (specify).", FreeText: true},
			},
		},
		{
			ID:    string(StageAuthSecurity),
			Title: "Authentication and security",
			Text:  "Does the system require user authentication?",
			Options: []Option{
				{Letter: "A", Label: "No authentication needed (public tool or internal script)."},
				{Letter: "B", Label: "Simple API key / token-based auth."},
				{Letter: "C", Label: "Full user authentication (login, registration, sessions/JWT)."},
				{Letter: "D", Label: "OAuth2 / SSO integration (Google, GitHub, enterprise IdP)."},
				{Letter: "E", Label: "Multi-tenant with role-based access control (RBAC/ABAC)."},
				{Letter: "F", Label: "Other (specify).", FreeText: true},
			},
		},
		{
			ID:    string(StageTestingStrategy),
			Title: "Testing and quality strategy",
			Text:  "What testing approach do you want from the start?",
			Options: []Option{
				{Letter: "A", Label: "Unit tests only for critical business logic."},
				{Letter: "B", Label: "Unit + integration tests with CI automation."},
				{Letter: "C", Label: "Full test pyramid (unit + integration + E2E)."},
				{Letter: "D", Label: "No automated tests for now (manual QA only)."},
				{Letter: "E", Label: "Other (specify).", FreeText: true},
			},
		},
		{
			ID:    string(StageInfrastructureDeployment),
			Title: "Infrastructure and deployment",
			Text:  "How will this system be deployed and run?",
			Options: []Option{
				{Letter: "A", Label: "Local only / no deployment (scripts, notebooks, CLI tools)."},
				{Letter: "B", Label: "Single container (Docker / Podman) on a VPS or local server."},
				{Letter: "C", Label: "Container orchestration (Docker Compose / Podman Quadlet)."},
				{Letter: "D", Label: "Kubernetes / cloud-native (AWS ECS, GKE, etc.)."},
				{Letter: "E", Label: "Serverless (AWS Lambda, Cloud Functions, Vercel)."},
				{Letter: "F", Label: "Other (specify).", FreeText: true},
			},
		},
		{
			ID:    string(StageObservability),
			Title: "Observability and monitoring",
			Text:  "How will you monitor the system in production?",
			Options: []Option{
				{Letter: "A", Label: "Not needed (local tool / learning project)."},
				{Letter: "B", Label: "Basic structured logging (stdout / file)."},
				{Letter: "C", Label: "Centralized logging + error tracking (Sentry, Datadog, etc.)."},
				{Letter: "D", Label: "Full observability: logs + metrics + traces (OpenTelemetry)."},
				{Letter: "E", Label: "Other (specify).", FreeText: true},
			},
		},
	}
}

// followUpScopeGreenfield is the follow-up for greenfield developments:
// core features in scope and explicit out-of-scope boundaries.
func followUpScopeGreenfield() *Question {
	return &Question{
		ID:    "scope_mvp.features",
		Title: "Features and out-of-scope boundaries",
		Text:  "List 3–5 core features that MUST be in this release and 3 boundaries explicitly OUT of scope.",
		Options: []Option{
			{Letter: "A", Label: "The release boundaries are written below.", FreeText: true},
		},
	}
}

// followUpScopeExisting is the follow-up for production/refactor/maintenance systems:
// critical contracts, APIs or invariants that must never be broken.
func followUpScopeExisting() *Question {
	return &Question{
		ID:    "scope_mvp.constraints",
		Title: "Protected contracts and invariants",
		Text:  "Which existing APIs, contracts, database models or user flows must remain strictly unbroken?",
		Options: []Option{
			{Letter: "A", Label: "The protected contracts and invariants are written below.", FreeText: true},
		},
	}
}

// followUpORM is the follow-up of the fourth stage when the project uses a
// relational database.
func followUpORM() *Question {
	return &Question{
		ID:    "data_architecture.orm",
		Title: "Object relational mapper",
		Text:  "Do you need an ORM?",
		Options: []Option{
			{
				Letter: "A",
				Label:  "Yes, use an ORM.",
				Detail: "Suggestions based on the stack: TypeScript/NestJS → Prisma or TypeORM. Python → SQLAlchemy or Django ORM. Go → sqlc or GORM.",
			},
			{Letter: "B", Label: "No, plain queries."},
			{Letter: "C", Label: "Other (specify).", FreeText: true},
		},
	}
}

// followUpCompliance is the follow-up of the fifth stage when the project
// authenticates users.
func followUpCompliance() *Question {
	return &Question{
		ID:    "auth_security.compliance",
		Title: "Compliance requirements",
		Text:  "Are there compliance requirements?",
		Options: []Option{
			{Letter: "A", Label: "None."},
			{Letter: "B", Label: "GDPR (EU data protection)."},
			{Letter: "C", Label: "HIPAA (healthcare data)."},
			{Letter: "D", Label: "PCI-DSS (payment card data)."},
			{Letter: "E", Label: "Other (specify).", FreeText: true},
		},
	}
}

// followUpCICD is the follow-up of the seventh stage when the project is
// deployed somewhere.
func followUpCICD() *Question {
	return &Question{
		ID:    "infrastructure_deployment.cicd",
		Title: "Continuous integration and delivery",
		Text:  "Do you want CI/CD pipelines configured from day one?",
		Options: []Option{
			{Letter: "A", Label: "Yes, GitHub Actions."},
			{Letter: "B", Label: "Yes, GitLab CI."},
			{Letter: "C", Label: "Yes, other (specify).", FreeText: true},
			{Letter: "D", Label: "Not yet, will add later."},
		},
	}
}

// followUpScopeJustification captures the business "why" behind the scope
// decision of stage 2.
func followUpScopeJustification() *Question {
	return &Question{
		ID:    "scope_mvp.justification",
		Title: "Business justification for the scope",
		Text:  "Why is this scope decision critical for the business?",
		Options: []Option{
			{Letter: "A", Label: "The justification is written below.", FreeText: true},
		},
	}
}

// followUpScopeGuardrails captures the inviolable constraints an AI agent
// must respect when implementing the scope of stage 2.
func followUpScopeGuardrails() *Question {
	return &Question{
		ID:    "scope_mvp.guardrails",
		Title: "Guardrails for the scope",
		Text:  "Which constraints must an AI agent respect when implementing this scope? (one per line)",
		Options: []Option{
			{Letter: "A", Label: "The guardrails are written below.", FreeText: true},
		},
	}
}

// followUpDataArchitectureJustification captures the business "why" behind
// the data architecture decision of stage 4.
func followUpDataArchitectureJustification() *Question {
	return &Question{
		ID:    "data_architecture.justification",
		Title: "Business justification for data architecture",
		Text:  "Why is this data architecture decision critical for the business?",
		Options: []Option{
			{Letter: "A", Label: "The justification is written below.", FreeText: true},
		},
	}
}

// followUpAuthSecurityGuardrails captures the inviolable access constraints
// of stage 5.
func followUpAuthSecurityGuardrails() *Question {
	return &Question{
		ID:    "auth_security.guardrails",
		Title: "Guardrails for authentication and security",
		Text:  "Which access constraints must an AI agent respect? (one per line)",
		Options: []Option{
			{Letter: "A", Label: "The guardrails are written below.", FreeText: true},
		},
	}
}

// withFollowUps returns the eight stage questions with their conditional
// follow-ups attached.
//
// The follow-ups are the ones ADR 0009 names: the features of the first
// version, the mapper of a relational project, the compliance regime of an
// authenticated project, and the pipelines of a deployed project.
func withFollowUps() []Question {
	questions := StageQuestions()
	byID := map[string]*Question{}
	for i := range questions {
		byID[questions[i].ID] = &questions[i]
	}
	attach(byID, string(StageScopeMVP), "A", followUpScopeGreenfield())
	attach(byID, string(StageScopeMVP), "B", followUpScopeExisting())
	attach(byID, string(StageScopeMVP), "C", followUpScopeExisting())
	attach(byID, string(StageScopeMVP), "D", followUpScopeExisting())
	attach(byID, string(StageDataArchitecture), "A", followUpORM())
	attach(byID, string(StageAuthSecurity), "C", followUpCompliance())
	attach(byID, string(StageAuthSecurity), "D", followUpCompliance())
	attach(byID, string(StageAuthSecurity), "E", followUpCompliance())
	attach(byID, string(StageInfrastructureDeployment), "B", followUpCICD())
	attach(byID, string(StageInfrastructureDeployment), "C", followUpCICD())
	attach(byID, string(StageInfrastructureDeployment), "D", followUpCICD())

	// KDD: enrich the business-critical stages with justification and
	// guardrails follow-ups.
	attach(byID, string(StageScopeMVP), "B", followUpScopeJustification())
	attach(byID, string(StageScopeMVP), "B", followUpScopeGuardrails())
	attach(byID, string(StageScopeMVP), "C", followUpScopeJustification())
	attach(byID, string(StageScopeMVP), "C", followUpScopeGuardrails())
	attach(byID, string(StageScopeMVP), "D", followUpScopeJustification())
	attach(byID, string(StageScopeMVP), "D", followUpScopeGuardrails())
	attach(byID, string(StageDataArchitecture), "A", followUpDataArchitectureJustification())
	attach(byID, string(StageAuthSecurity), "C", followUpAuthSecurityGuardrails())
	attach(byID, string(StageAuthSecurity), "D", followUpAuthSecurityGuardrails())
	attach(byID, string(StageAuthSecurity), "E", followUpAuthSecurityGuardrails())
	return questions
}

// attach puts a follow-up on the option with the given letter. Multiple
// calls can attach several follow-ups to the same option.
func attach(byID map[string]*Question, stageID, letter string, followUp *Question) {
	question, ok := byID[stageID]
	if !ok {
		return
	}
	for i := range question.Options {
		if question.Options[i].Letter == letter {
			question.Options[i].FollowUps = append(question.Options[i].FollowUps, followUp)
			return
		}
	}
}

// Questions returns the eight stage questions with their follow-ups, in the
// order the wizard asks them.
func Questions() []Question {
	return withFollowUps()
}

// QuestionFor returns the question of a stage, with its follow-ups.
func QuestionFor(stage Stage) (Question, bool) {
	for _, question := range Questions() {
		if question.ID == string(stage) {
			return question, true
		}
	}
	return Question{}, false
}
