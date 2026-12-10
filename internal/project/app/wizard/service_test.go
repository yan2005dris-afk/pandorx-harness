package wizard

import (
	"context"
	"errors"
	"strings"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// scriptedPrompter replays a session.
type scriptedPrompter struct {
	confirmed map[project.Stage]project.Answer
	asked     map[string]project.Answer
	errors    map[string]error

	confirmedOrder []project.Stage
	askedOrder     []string
}

func (p *scriptedPrompter) Confirm(_ context.Context, proposal project.StageProposal, _ project.Question) (project.Answer, error) {
	p.confirmedOrder = append(p.confirmedOrder, proposal.Stage)
	if err := p.errors["confirm:"+string(proposal.Stage)]; err != nil {
		return project.Answer{}, err
	}
	answer, ok := p.confirmed[proposal.Stage]
	if !ok {
		return project.Answer{}, errors.New("unexpected confirmation")
	}
	return answer, nil
}

func (p *scriptedPrompter) Ask(_ context.Context, question project.Question) (project.Answer, error) {
	p.askedOrder = append(p.askedOrder, question.ID)
	if err := p.errors["ask:"+question.ID]; err != nil {
		return project.Answer{}, err
	}
	answer, ok := p.asked[question.ID]
	if !ok {
		return project.Answer{}, errors.New("unexpected question")
	}
	return answer, nil
}

// stubProposer returns fixed proposals.
type stubProposer struct {
	proposals []project.StageProposal
	err       error
}

func (p stubProposer) Propose(_ context.Context, _ string) ([]project.StageProposal, error) {
	if p.err != nil {
		return nil, p.err
	}
	return p.proposals, nil
}

// recordingStore keeps the decisions.
type recordingStore struct {
	existing  map[string]*project.Decision
	decisions []*project.Decision
	getErr    error
	err       error
}

func (s *recordingStore) GetDecision(_ context.Context, id string) (*project.Decision, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.existing == nil {
		return nil, nil
	}
	decision, ok := s.existing[id]
	if !ok {
		return nil, nil
	}
	copied := *decision
	return &copied, nil
}

func (s *recordingStore) PutDecision(_ context.Context, decision *project.Decision) error {
	if s.err != nil {
		return s.err
	}
	s.decisions = append(s.decisions, decision)
	return nil
}

func proposal(stage project.Stage, option string, evidence ...string) project.StageProposal {
	return project.StageProposal{
		Stage:    stage,
		Option:   option,
		Label:    "derived label",
		Evidence: evidence,
	}
}

func TestRunResolvesEveryStage(t *testing.T) {
	prompter := &scriptedPrompter{
		confirmed: map[project.Stage]project.Answer{
			project.StageSystemNature: {Option: "C"},
		},
		asked: map[string]project.Answer{
			"scope_mvp.features":                          {Option: "A", Other: "the core features"},
			"scope_mvp.constraints":                       {Option: "A", Other: "the core contracts"},
			"scope_mvp.justification":                     {Option: "A", Other: "the business depends on this scope"},
			"scope_mvp.guardrails":                        {Option: "A", Other: "never expose the database\nnever rename transaction_id"},
			"data_architecture.orm":                       {Option: "B"},
			"data_architecture.justification":             {Option: "A", Other: "financial data must be transactional"},
			"auth_security.compliance":                    {Option: "A"},
			"auth_security.guardrails":                    {Option: "A", Other: "never log secrets\nnever allow anonymous write"},
			"infrastructure_deployment.cicd":              {Option: "D"},
			string(project.StageScopeMVP):                 {Option: "C"},
			string(project.StageConcurrencyLoad):          {Option: "A"},
			string(project.StageDataArchitecture):         {Option: "A"},
			string(project.StageAuthSecurity):             {Option: "C"},
			string(project.StageTestingStrategy):          {Option: "B"},
			string(project.StageInfrastructureDeployment): {Option: "A"},
			string(project.StageObservability):            {Option: "B"},
		},
	}
	store := &recordingStore{}
	service := NewService(
		stubProposer{proposals: []project.StageProposal{proposal(project.StageSystemNature, "C", "go.mod: wails")}},
		prompter, store)

	result, err := service.Run(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(result.Profile) != len(project.Stages) {
		t.Fatalf("got %d stages, want %d", len(result.Profile), len(project.Stages))
	}
	if len(store.decisions) != len(project.Stages) {
		t.Fatalf("stored %d decisions", len(store.decisions))
	}
	if len(result.Derived) != 1 || result.Derived[0] != project.StageSystemNature {
		t.Fatalf("derived = %v", result.Derived)
	}
	if len(result.Asked) != len(project.Stages)-1 {
		t.Fatalf("asked = %v", result.Asked)
	}
}

func TestConfirmedStageKeepsTheEvidence(t *testing.T) {
	prompter := &scriptedPrompter{
		confirmed: map[project.Stage]project.Answer{
			project.StageSystemNature: {Option: "C"},
		},
		asked: map[string]project.Answer{
			"scope_mvp.features":                          {Option: "A", Other: "the core features"},
			"data_architecture.orm":                       {Option: "B"},
			"auth_security.compliance":                    {Option: "A"},
			"infrastructure_deployment.cicd":              {Option: "D"},
			string(project.StageScopeMVP):                 {Option: "A"},
			string(project.StageConcurrencyLoad):          {Option: "A"},
			string(project.StageDataArchitecture):         {Option: "E"},
			string(project.StageAuthSecurity):             {Option: "A"},
			string(project.StageTestingStrategy):          {Option: "A"},
			string(project.StageInfrastructureDeployment): {Option: "A"},
			string(project.StageObservability):            {Option: "A"},
		},
	}
	store := &recordingStore{}
	service := NewService(
		stubProposer{proposals: []project.StageProposal{proposal(project.StageSystemNature, "C", "go.mod: wails")}},
		prompter, store)

	if _, err := service.Run(context.Background(), "/tmp/workspace"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	first := store.decisions[0]
	if first.Source != project.ProvenanceConfirmed {
		t.Fatalf("source = %q, want %q", first.Source, project.ProvenanceConfirmed)
	}
	if len(first.Evidence) != 1 || first.Evidence[0] != "go.mod: wails" {
		t.Fatalf("evidence = %v", first.Evidence)
	}
	if first.ID != "stage:01" {
		t.Fatalf("id = %q", first.ID)
	}
}

func TestAskedStageHasNoEvidence(t *testing.T) {
	prompter := &scriptedPrompter{
		asked: map[string]project.Answer{
			"scope_mvp.features":                          {Option: "A", Other: "the core features"},
			"data_architecture.orm":                       {Option: "B"},
			"auth_security.compliance":                    {Option: "A"},
			"infrastructure_deployment.cicd":              {Option: "D"},
			string(project.StageSystemNature):             {Option: "D"},
			string(project.StageScopeMVP):                 {Option: "A"},
			string(project.StageConcurrencyLoad):          {Option: "A"},
			string(project.StageDataArchitecture):         {Option: "E"},
			string(project.StageAuthSecurity):             {Option: "A"},
			string(project.StageTestingStrategy):          {Option: "A"},
			string(project.StageInfrastructureDeployment): {Option: "A"},
			string(project.StageObservability):            {Option: "A"},
		},
	}
	store := &recordingStore{}
	service := NewService(stubProposer{}, prompter, store)

	if _, err := service.Run(context.Background(), "/tmp/workspace"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	first := store.decisions[0]
	if first.Source != project.ProvenanceUser {
		t.Fatalf("source = %q, want %q", first.Source, project.ProvenanceUser)
	}
	if len(first.Evidence) != 0 {
		t.Fatalf("evidence = %v", first.Evidence)
	}
}

func TestFollowUpIsAskedWhenTheOptionHasOne(t *testing.T) {
	prompter := &scriptedPrompter{
		asked: map[string]project.Answer{
			"scope_mvp.features":                          {Option: "A", Other: "the core features"},
			"auth_security.compliance":                    {Option: "A"},
			"infrastructure_deployment.cicd":              {Option: "D"},
			string(project.StageSystemNature):             {Option: "D"},
			string(project.StageScopeMVP):                 {Option: "A"},
			string(project.StageConcurrencyLoad):          {Option: "A"},
			string(project.StageDataArchitecture):         {Option: "A"},
			"data_architecture.orm":                       {Option: "A"},
			"data_architecture.justification":             {Option: "A", Other: "the data model drives the domain"},
			string(project.StageAuthSecurity):             {Option: "A"},
			string(project.StageTestingStrategy):          {Option: "A"},
			string(project.StageInfrastructureDeployment): {Option: "A"},
			string(project.StageObservability):            {Option: "A"},
		},
	}
	store := &recordingStore{}
	service := NewService(stubProposer{}, prompter, store)

	if _, err := service.Run(context.Background(), "/tmp/workspace"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	decision := store.decisions[3]
	if decision.Stage != project.StageDataArchitecture {
		t.Fatalf("decision = %+v", decision)
	}
	if len(decision.FollowUps) != 2 {
		t.Fatalf("follow ups = %v", decision.FollowUps)
	}
	if decision.FollowUps[0].QuestionID != "data_architecture.orm" {
		t.Fatalf("follow up = %+v", decision.FollowUps[0])
	}
	if decision.FollowUps[0].Option != "A" {
		t.Fatalf("follow up option = %q", decision.FollowUps[0].Option)
	}
}

func TestNoFollowUpWhenTheOptionHasNone(t *testing.T) {
	prompter := &scriptedPrompter{
		asked: map[string]project.Answer{
			"scope_mvp.features":                          {Option: "A", Other: "the core features"},
			"data_architecture.orm":                       {Option: "B"},
			"auth_security.compliance":                    {Option: "A"},
			"infrastructure_deployment.cicd":              {Option: "D"},
			string(project.StageSystemNature):             {Option: "D"},
			string(project.StageScopeMVP):                 {Option: "A"},
			string(project.StageConcurrencyLoad):          {Option: "A"},
			string(project.StageDataArchitecture):         {Option: "E"},
			string(project.StageAuthSecurity):             {Option: "A"},
			string(project.StageTestingStrategy):          {Option: "A"},
			string(project.StageInfrastructureDeployment): {Option: "A"},
			string(project.StageObservability):            {Option: "A"},
		},
	}
	store := &recordingStore{}
	service := NewService(stubProposer{}, prompter, store)

	if _, err := service.Run(context.Background(), "/tmp/workspace"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(store.decisions[3].FollowUps) != 0 {
		t.Fatalf("follow ups = %v", store.decisions[3].FollowUps)
	}
}

func TestFreeTextAnswerIsKeptInTheTitle(t *testing.T) {
	prompter := &scriptedPrompter{
		asked: map[string]project.Answer{
			"scope_mvp.features":                          {Option: "A", Other: "the core features"},
			"data_architecture.orm":                       {Option: "B"},
			"auth_security.compliance":                    {Option: "A"},
			"infrastructure_deployment.cicd":              {Option: "D"},
			string(project.StageSystemNature):             {Option: "F", Other: "a plugin marketplace"},
			string(project.StageScopeMVP):                 {Option: "A"},
			string(project.StageConcurrencyLoad):          {Option: "A"},
			string(project.StageDataArchitecture):         {Option: "E"},
			string(project.StageAuthSecurity):             {Option: "A"},
			string(project.StageTestingStrategy):          {Option: "A"},
			string(project.StageInfrastructureDeployment): {Option: "A"},
			string(project.StageObservability):            {Option: "A"},
		},
	}
	store := &recordingStore{}
	service := NewService(stubProposer{}, prompter, store)

	if _, err := service.Run(context.Background(), "/tmp/workspace"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(store.decisions[0].Title, "a plugin marketplace") {
		t.Fatalf("title = %q", store.decisions[0].Title)
	}
	if !strings.Contains(store.decisions[0].Content, "a plugin marketplace") {
		t.Fatalf("content = %q", store.decisions[0].Content)
	}
}

func TestUnknownOptionFails(t *testing.T) {
	prompter := &scriptedPrompter{
		asked: map[string]project.Answer{
			"scope_mvp.features":              {Option: "A", Other: "the core features"},
			"data_architecture.orm":           {Option: "B"},
			"auth_security.compliance":        {Option: "A"},
			"infrastructure_deployment.cicd":  {Option: "D"},
			string(project.StageSystemNature): {Option: "Z"},
		},
	}
	service := NewService(stubProposer{}, prompter, &recordingStore{})
	_, err := service.Run(context.Background(), "/tmp/workspace")
	if err == nil || !strings.Contains(err.Error(), "unknown option") {
		t.Fatalf("expected an unknown option error, got %v", err)
	}
}

func TestPrompterErrorStopsTheWizard(t *testing.T) {
	prompter := &scriptedPrompter{
		asked:  map[string]project.Answer{},
		errors: map[string]error{"ask:system_nature": errors.New("the human left")},
	}
	store := &recordingStore{}
	service := NewService(stubProposer{}, prompter, store)
	_, err := service.Run(context.Background(), "/tmp/workspace")
	if err == nil || !strings.Contains(err.Error(), "the human left") {
		t.Fatalf("expected the prompter error, got %v", err)
	}
	if len(store.decisions) != 0 {
		t.Fatalf("stored %d decisions before failing", len(store.decisions))
	}
}

func TestStoreErrorStopsTheWizard(t *testing.T) {
	prompter := &scriptedPrompter{
		asked: map[string]project.Answer{
			"scope_mvp.features":              {Option: "A", Other: "the core features"},
			"data_architecture.orm":           {Option: "B"},
			"auth_security.compliance":        {Option: "A"},
			"infrastructure_deployment.cicd":  {Option: "D"},
			string(project.StageSystemNature): {Option: "D"},
		},
	}
	service := NewService(stubProposer{}, prompter, &recordingStore{err: errors.New("disk is full")})
	_, err := service.Run(context.Background(), "/tmp/workspace")
	if err == nil || !strings.Contains(err.Error(), "disk is full") {
		t.Fatalf("expected the store error, got %v", err)
	}
}

func TestRunRequiresItsCollaborators(t *testing.T) {
	service := NewService(nil, nil, nil)
	if _, err := service.Run(context.Background(), "/tmp/workspace"); err == nil {
		t.Fatal("expected a missing collaborator to be rejected")
	}
}

func storedDecisionForStage(stage project.Stage, option, title string) *project.Decision {
	key, err := project.StageKey(stage)
	if err != nil {
		panic(err)
	}
	return &project.Decision{
		ID:       key,
		Category: project.CategoryDecision,
		Stage:    stage,
		Option:   option,
		Title:    title,
		Content:  title,
		Source:   project.ProvenanceUser,
	}
}

func TestRunSkipsResolvedStages(t *testing.T) {
	allExisting := func() map[string]*project.Decision {
		m := make(map[string]*project.Decision, len(project.Stages))
		for _, stage := range project.Stages {
			d := storedDecisionForStage(stage, "A", "existing "+string(stage))
			m[d.ID] = d
		}
		return m
	}

	tests := []struct {
		name            string
		existing        map[string]*project.Decision
		proposals       []project.StageProposal
		asked           map[string]project.Answer
		getErr          error
		wantErrContains string
		wantPutCount    int
		wantSkipped     []project.Stage
		wantAsked       []project.Stage
		wantConfirmed   int
	}{
		{
			name: "resolved stage is not asked confirmed or overwritten",
			existing: map[string]*project.Decision{
				"stage:01": storedDecisionForStage(project.StageSystemNature, "D", "Original CLI decision"),
				"stage:02": storedDecisionForStage(project.StageScopeMVP, "A", "Original MVP decision"),
			},
			proposals: []project.StageProposal{
				proposal(project.StageSystemNature, "C", "go.mod: wails"),
			},
			asked: map[string]project.Answer{
				string(project.StageConcurrencyLoad):          {Option: "A"},
				string(project.StageDataArchitecture):         {Option: "E"},
				string(project.StageAuthSecurity):             {Option: "A"},
				"auth_security.compliance":                    {Option: "A"},
				string(project.StageTestingStrategy):          {Option: "A"},
				string(project.StageInfrastructureDeployment): {Option: "A"},
				"infrastructure_deployment.cicd":              {Option: "D"},
				string(project.StageObservability):            {Option: "A"},
			},
			wantPutCount: 6,
			wantSkipped: []project.Stage{
				project.StageSystemNature,
				project.StageScopeMVP,
			},
			wantAsked: []project.Stage{
				project.StageConcurrencyLoad,
				project.StageDataArchitecture,
				project.StageAuthSecurity,
				project.StageTestingStrategy,
				project.StageInfrastructureDeployment,
				project.StageObservability,
			},
			wantConfirmed: 0,
		},
		{
			name:          "all eight stages resolved finishes without calling prompter",
			existing:      allExisting(),
			proposals:     []project.StageProposal{proposal(project.StageSystemNature, "C", "go.mod: wails")},
			asked:         map[string]project.Answer{},
			wantPutCount:  0,
			wantSkipped:   project.Stages,
			wantAsked:     nil,
			wantConfirmed: 0,
		},
		{
			name:            "store read error stops the wizard before prompting",
			getErr:          errors.New("corrupt store"),
			asked:           map[string]project.Answer{},
			wantErrContains: "corrupt store",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prompter := &scriptedPrompter{
				confirmed: map[project.Stage]project.Answer{},
				asked:     tt.asked,
			}
			store := &recordingStore{
				existing: tt.existing,
				getErr:   tt.getErr,
			}
			service := NewService(stubProposer{proposals: tt.proposals}, prompter, store)

			result, err := service.Run(context.Background(), "/tmp/workspace")
			if tt.wantErrContains != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrContains) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErrContains)
				}
				if len(prompter.confirmedOrder) != 0 || len(prompter.askedOrder) != 0 {
					t.Fatalf("prompter was called on read error: confirmed=%v asked=%v", prompter.confirmedOrder, prompter.askedOrder)
				}
				return
			}
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(prompter.confirmedOrder) != tt.wantConfirmed {
				t.Fatalf("confirmed = %v, want %d", prompter.confirmedOrder, tt.wantConfirmed)
			}
			if len(store.decisions) != tt.wantPutCount {
				t.Fatalf("stored %d decisions, want %d", len(store.decisions), tt.wantPutCount)
			}
			if len(result.Profile) != len(project.Stages) {
				t.Fatalf("profile len = %d, want %d", len(result.Profile), len(project.Stages))
			}
			if len(result.Skipped) != len(tt.wantSkipped) {
				t.Fatalf("skipped = %v, want %v", result.Skipped, tt.wantSkipped)
			}
			for i, stage := range tt.wantSkipped {
				if result.Skipped[i] != stage {
					t.Fatalf("skipped[%d] = %q, want %q", i, result.Skipped[i], stage)
				}
			}
			if len(result.Asked) != len(tt.wantAsked) {
				t.Fatalf("asked = %v, want %v", result.Asked, tt.wantAsked)
			}
			for i, stage := range tt.wantAsked {
				if result.Asked[i] != stage {
					t.Fatalf("asked[%d] = %q, want %q", i, result.Asked[i], stage)
				}
			}
			if existing, ok := tt.existing["stage:01"]; ok {
				if result.Profile[0].Title != existing.Title {
					t.Fatalf("profile[0].Title = %q, want preserved %q", result.Profile[0].Title, existing.Title)
				}
			}
		})
	}
}
