package config

import (
	"slices"
	"strings"
	"testing"
)

// TestTheCatalogOffersTheModelsEachAgentOffers checks that the catalog is
// grouped by the agent that offers the models, and that every entry says
// which agent offers it and which runtime runs it.
func TestTheCatalogOffersTheModelsEachAgentOffers(t *testing.T) {
	offers := GroupByAgent(DefaultModelCatalog())

	want := []string{AgentClaude, AgentCodex, AgentAntigravity, AgentMCode, AgentOpenCode, AgentJunie, AgentDevin}
	if len(offers) != len(want) {
		t.Fatalf("the catalog offers %d agents, want %d", len(offers), len(want))
	}
	for i, agent := range want {
		if offers[i].Agent != agent {
			t.Fatalf("the offer %d is %q, want %q", i, offers[i].Agent, agent)
		}
		if offers[i].DisplayName == "" {
			t.Fatalf("the offer %q has no name the person can read", offers[i].Agent)
		}
		if offers[i].Provider == "" {
			t.Fatalf("the offer %q has no runtime", offers[i].Agent)
		}
		if len(offers[i].Models) == 0 {
			t.Fatalf("the offer %q has no models", offers[i].Agent)
		}
		for _, model := range offers[i].Models {
			if model.Agent != offers[i].Agent {
				t.Fatalf("the model %q says it belongs to %q, want %q", model.ID, model.Agent, offers[i].Agent)
			}
			if model.Provider != offers[i].Provider {
				t.Fatalf("the model %q says it runs on %q, want %q", model.ID, model.Provider, offers[i].Provider)
			}
		}
	}
}

// TestTheDevinSweFamilyIsTheCuratedFreeOffer checks the three Devin entries:
// the prefix routes them to the Devin adapter, they declare the 262K context
// and they carry $0 only while the SWE family is free.
func TestTheDevinSweFamilyIsTheCuratedFreeOffer(t *testing.T) {
	want := map[string][]string{
		"devin/swe-2":       {"orchestrator", "implementer"},
		"devin/swe-2-1":     {"orchestrator", "reviewer"},
		"devin/swe-2-flash": {"implementer", "reviewer"},
	}
	for _, entry := range DefaultModelCatalog() {
		roles, ok := want[entry.ID]
		if !ok {
			continue
		}
		delete(want, entry.ID)
		if entry.Provider != ProviderDevin || entry.Agent != AgentDevin {
			t.Errorf("the model %q runs on %q/%q, want %q/%q",
				entry.ID, entry.Provider, entry.Agent, ProviderDevin, AgentDevin)
		}
		if entry.MaxContextTokens != 262000 {
			t.Errorf("the model %q declares %d context tokens, want 262000", entry.ID, entry.MaxContextTokens)
		}
		if entry.InputCostPerMToken != 0 || entry.OutputCostPerMToken != 0 {
			t.Errorf("the model %q costs %v/%v while the offer is free",
				entry.ID, entry.InputCostPerMToken, entry.OutputCostPerMToken)
		}
		if !strings.Contains(entry.DisplayName, "(Gratis)") {
			t.Errorf("the model %q is free but is not marked (Gratis): %q", entry.ID, entry.DisplayName)
		}
		if !slices.Equal(entry.RecommendedRoles, roles) {
			t.Errorf("the model %q recommends %v, want %v", entry.ID, entry.RecommendedRoles, roles)
		}
	}
	for id := range want {
		t.Errorf("the catalog does not offer the Devin model %q", id)
	}
}

// TestTheCatalogHasNoModelTwice checks that no id appears twice.
//
// The assignment of a role stores one id, and the runtime is deduced from the
// entry of the catalog: two entries with the same id would run the choice of
// the person in the runtime that comes first in the list.
func TestTheCatalogHasNoModelTwice(t *testing.T) {
	seen := map[string]bool{}
	for _, entry := range DefaultModelCatalog() {
		if seen[entry.ID] {
			t.Fatalf("the catalog offers %q twice", entry.ID)
		}
		seen[entry.ID] = true
	}

	cfg := NewConfig()
	if err := cfg.AddCustomModel(ModelCatalogEntry{
		ID: "custom-only", Provider: ProviderGemini, DisplayName: "Custom",
		InputCostPerMToken: 0.1, OutputCostPerMToken: 0.2,
	}); err != nil {
		t.Fatal(err)
	}
	seen = map[string]bool{}
	for _, entry := range cfg.GetCombinedCatalog() {
		if seen[entry.ID] {
			t.Fatalf("the combined catalog offers %q twice", entry.ID)
		}
		seen[entry.ID] = true
	}
}

// TestTheCatalogHasNoRetiredModel checks that the ids the provider retired are
// gone. They are what the screen showed before: a model nobody can run.
func TestTheCatalogHasNoRetiredModel(t *testing.T) {
	retired := []string{"MiniMax-Text-01", "abab6.5s-chat"}
	for _, entry := range DefaultModelCatalog() {
		for _, id := range retired {
			if entry.ID == id {
				t.Fatalf("the catalog still offers the retired model %q", id)
			}
		}
	}
}

// TestTheCuratedAntigravityIdsAreTheOnesTheAgentServes checks that the
// fallback of Antigravity offers the ids the agent answers with.
//
// The live list wins when the source answers; this list is what the screen
// offers when it does not. A fallback that names the ids the agent retired is
// a list of models nobody can run.
func TestTheCuratedAntigravityIdsAreTheOnesTheAgentServes(t *testing.T) {
	want := []string{
		"gemini-4-argon-low",
		"gemini-4-argon-medium",
		"gemini-4-argon-high",
		"gemini-3.8-flash-low",
		"gemini-3.8-flash-medium",
		"gemini-3.8-flash-high",
		"claude-opus-5-5-low",
		"claude-opus-5-5-medium",
		"claude-opus-5-5-high",
		"claude-sonnet-5-5-low",
		"claude-sonnet-5-5-medium",
		"claude-sonnet-5-5-high",
		"gpt-oss-120b-medium",
	}
	got := map[string]bool{}
	for _, entry := range DefaultModelCatalog() {
		if entry.Agent == AgentAntigravity {
			got[entry.ID] = true
		}
	}
	for _, id := range want {
		if !got[id] {
			t.Errorf("the catalog of Antigravity does not offer %q", id)
		}
		delete(got, id)
	}
	for id := range got {
		t.Errorf("the catalog of Antigravity offers %q, which the agent does not serve", id)
	}
}

// TestTheRetiredAntigravityIdsMigrateToLiveOnes checks that a machine
// configured with the ids Antigravity retired lands on an id it serves.
//
// The ids leave the catalog when the agent stops serving them. A machine
// that still names one has to be migrated, and its migration cannot name
// another id nobody serves.
func TestTheRetiredAntigravityIdsMigrateToLiveOnes(t *testing.T) {
	retired := []string{
		"gemini-3.1-pro",
		"gemini-3.8-flash",
		"gemini-3.7-flash",
		"gemini-3.6-flash",
		"gemini-3.5-flash",
		"gemini-3.1-flash-lite",
		"gemini-3-flash",
	}
	known := map[string]bool{}
	for _, entry := range DefaultModelCatalog() {
		known[entry.ID] = true
	}
	for _, id := range retired {
		if known[id] {
			t.Errorf("the catalog still offers the retired model %q", id)
		}
		migrated := MigratedModel(id)
		if migrated == id {
			t.Errorf("the retired model %q does not migrate to another one", id)
			continue
		}
		if !known[migrated] {
			t.Errorf("the retired model %q migrates to %q, which the catalog does not have", id, migrated)
		}
	}
}

// TestTheDefaultModelsOfTheRolesExistInTheCatalog checks that the models the
// roles use when nobody configured anything are models the catalog knows. A
// default that the catalog does not have is a flow that refuses to start.
func TestTheDefaultModelsOfTheRolesExistInTheCatalog(t *testing.T) {
	defaults := map[string]string{
		"orchestrator": DefaultOrchestratorModel,
		"implementer":  DefaultImplementerModel,
		"reviewer":     DefaultReviewerModel,
	}
	known := map[string]bool{}
	for _, entry := range DefaultModelCatalog() {
		known[entry.ID] = true
	}
	for role, id := range defaults {
		if !known[id] {
			t.Fatalf("the default of %s is %q, which the catalog does not have", role, id)
		}
	}
}

// TestACustomModelWithoutAgentInheritsTheOneOfItsProvider checks that a model
// registered before the agent existed does not disappear from the catalog.
func TestACustomModelWithoutAgentInheritsTheOneOfItsProvider(t *testing.T) {
	offers := GroupByAgent([]ModelCatalogEntry{
		{ID: "legacy", Provider: ProviderMiniMax},
	})
	if len(offers) != 1 {
		t.Fatalf("the catalog groups the legacy model in %d offers, want 1", len(offers))
	}
	if offers[0].Agent != ProviderMiniMax {
		t.Fatalf("the legacy model is grouped under %q, want %q", offers[0].Agent, ProviderMiniMax)
	}
}

// TestCredentialForFollowsTheRegistry proves the registry is the single source
// of truth for the credential question: every registered provider answers
// exactly as its descriptor says, and a provider pandorx does not know needs
// none. Antigravity and Codex carry their own session, so they take none.
func TestCredentialForFollowsTheRegistry(t *testing.T) {
	for _, desc := range AllProviders() {
		credential, needed := CredentialFor(desc.ID)
		if needed != desc.TakesCredential {
			t.Errorf("%q: CredentialFor needed=%v, descriptor TakesCredential=%v", desc.ID, needed, desc.TakesCredential)
		}
		if needed && credential != desc.ID {
			t.Errorf("%q: CredentialFor returned credential %q, want the provider id", desc.ID, credential)
		}
		if !needed && credential != "" {
			t.Errorf("%q: CredentialFor returned credential %q for a provider that needs none", desc.ID, credential)
		}
	}
	for _, provider := range []string{ProviderAntigravity, ProviderCodex} {
		if credential, needed := CredentialFor(provider); needed || credential != "" {
			t.Errorf("%q carries its own session but CredentialFor = (%q, %v)", provider, credential, needed)
		}
	}
	if credential, needed := CredentialFor("not-a-provider"); needed || credential != "" {
		t.Errorf("an unregistered provider = (%q, %v), want no credential", credential, needed)
	}
}

// TestRuntimeHasAdapterFollowsTheRegistry proves availability is not a second
// map: every runtime answers like its descriptor, and an unknown runtime has
// no adapter.
func TestRuntimeHasAdapterFollowsTheRegistry(t *testing.T) {
	for _, desc := range AllProviders() {
		if got := RuntimeHasAdapter(desc.ID); got != desc.HasFlowAdapter {
			t.Errorf("RuntimeHasAdapter(%q) = %v, descriptor HasFlowAdapter = %v", desc.ID, got, desc.HasFlowAdapter)
		}
	}
	if RuntimeHasAdapter("not-a-provider") {
		t.Error("an unregistered runtime reported an adapter")
	}
}

// TestARetiredModelIsMigratedToTheOneThatReplacesIt checks that a machine
// configured before the catalog was curated keeps working.
//
// A configuration names models the provider retired. The migration rewrites
// the id on the way out, so the role runs instead of refusing to start.
func TestARetiredModelIsMigratedToTheOneThatReplacesIt(t *testing.T) {
	cfg := NewConfig()
	cfg.RoleAssignments = RoleAssignments{
		OrchestratorModel: "claude-3-7-sonnet-20250219",
		PlannerModel:      "claude-3-5-haiku-20241022",
		ImplementerModel:  "gemini-2.5-flash",
		ReviewerModel:     "MiniMax-Text-01",
	}

	got := cfg.EffectiveRoleAssignments()
	tests := map[string]string{
		"orchestrator": got.OrchestratorModel,
		"planner":      got.PlannerModel,
		"implementer":  got.ImplementerModel,
		"reviewer":     got.ReviewerModel,
	}
	want := map[string]string{
		"orchestrator": "claude-sonnet-4-6",
		"planner":      "claude-haiku-4-5",
		"implementer":  "gemini-3.8-flash-medium",
		"reviewer":     "MiniMax-M3",
	}
	for role, id := range tests {
		if id != want[role] {
			t.Fatalf("the %s model migrated to %q, want %q", role, id, want[role])
		}
	}
}

// TestEveryMigratedModelIsInTheCatalog checks that the migration does not
// replace a retired model with another model nobody knows.
func TestEveryMigratedModelIsInTheCatalog(t *testing.T) {
	known := map[string]bool{}
	for _, entry := range DefaultModelCatalog() {
		known[entry.ID] = true
	}
	for retired, replacement := range retiredModels {
		if !known[replacement] {
			t.Fatalf("the retired model %q migrates to %q, which the catalog does not have", retired, replacement)
		}
	}
}

// TestAModelThePersonRegisteredKeepsItsID proves that the migration of the
// retired ids does not touch a model the person registered herself.
//
// She chose that id, and the screen has to show the model that is going to
// run: a silent translation between what is shown and what is executed is
// exactly what the migration is for, and it must not reach her own choice.
func TestAModelThePersonRegisteredKeepsItsID(t *testing.T) {
	cfg := NewConfig()
	if err := cfg.AddCustomModel(ModelCatalogEntry{
		ID: "gemini-2.5-flash", Provider: ProviderGemini, DisplayName: "El suyo",
		InputCostPerMToken: 0.1, OutputCostPerMToken: 0.4,
	}); err != nil {
		t.Fatal(err)
	}
	cfg.SetRoleAssignments(RoleAssignments{ImplementerModel: "gemini-2.5-flash"})

	got := cfg.EffectiveRoleAssignments()
	if got.ImplementerModel != "gemini-2.5-flash" {
		t.Fatalf("the model of the person was migrated to %q", got.ImplementerModel)
	}
}

// TestTheCombinedCatalogHasNoModelTwice proves that a custom model whose id
// the official catalog owns does not appear twice.
//
// The assignment of a role stores an id and the runtime is deduced from the
// entry of the catalog: two entries with the same id would run the choice of
// the person in the runtime that comes first.
func TestTheCombinedCatalogHasNoModelTwice(t *testing.T) {
	cfg := NewConfig()
	cfg.CustomModels = append(cfg.CustomModels, ModelCatalogEntry{
		ID: "claude-opus-4-8", Provider: ProviderClaude, DisplayName: "El suyo",
	})

	seen := map[string]bool{}
	for _, entry := range cfg.GetCombinedCatalog() {
		if seen[entry.ID] {
			t.Fatalf("the combined catalog offers %q twice", entry.ID)
		}
		seen[entry.ID] = true
	}
}

// TestAModelTheCatalogDoesNotKnowEntersWithoutPrice proves that a model the
// provider reports and pandorx does not know enters the catalog without a
// price.
//
// The price of the catalog is the estimate of the family. A model that just
// arrived has no family in pandorx, and a made-up price would be a number
// the person would believe.
func TestAModelTheCatalogDoesNotKnowEntersWithoutPrice(t *testing.T) {
	offer := AgentOffer{
		Agent:    AgentMCode,
		Provider: ProviderMiniMax,
		Models: []ModelCatalogEntry{
			{ID: "MiniMax-M3", Provider: ProviderMiniMax, Agent: AgentMCode, InputCostPerMToken: 0.20},
		},
	}

	merged := MergeOffers(offer, []ModelOffer{
		{ID: "MiniMax-M3"},
		{ID: "MiniMax-M2.7-highspeed"},
	})
	if len(merged) != 2 {
		t.Fatalf("the merge returned %d models, want 2", len(merged))
	}
	if merged[0].InputCostPerMToken != 0.20 {
		t.Errorf("the known model lost its price: %v", merged[0].InputCostPerMToken)
	}
	if merged[1].InputCostPerMToken != 0 || merged[1].OutputCostPerMToken != 0 {
		t.Errorf("the unknown model entered with a price: %+v", merged[1])
	}
	if merged[1].Provider != ProviderMiniMax || merged[1].Agent != AgentMCode {
		t.Errorf("the unknown model entered without its runtime: %+v", merged[1])
	}
}
