package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// MaxContentSize sets an upper limit on the content size (64KB) to prevent unbounded DB bloating.
const MaxContentSize = 64 * 1024

// RememberKnowledgeInput specifies the parameters for storing knowledge findings.
type RememberKnowledgeInput struct {
	Query     string   `json:"query"`
	Title     string   `json:"title"`
	Content   string   `json:"content"`
	SourceURL string   `json:"source_url"`
	Tags      []string `json:"tags,omitempty"`
	// Version is an optional explicit version label (e.g. "v2"). If omitted
	// and the query already exists, the service auto-increments the version.
	Version string `json:"version,omitempty"`
	// Kind is optional: "gotcha" (default) or "practice".
	// When kind="practice", the entry is stored as a practice guideline
	// with state "unverified" until a human promotes it.
	Kind string `json:"kind,omitempty"`
}

// RememberProjectInput specifies the parameters for storing project memories.
type RememberProjectInput struct {
	Category  string `json:"category"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	SourceURL string `json:"source_url"`
	// Provenance describes the origin of the declaration. Empty defaults to agent.
	Provenance    project.MemoryProvenance `json:"provenance,omitempty"`
	Tags          []string                 `json:"tags,omitempty"`
	AllowOther    bool                     `json:"-"`
	GotchaContent *project.GotchaContent   `json:"-"`
}

// RememberResult is the outcome of a remember operation.
type RememberResult struct {
	Stored     bool                     `json:"stored"`
	Updated    bool                     `json:"updated"`
	ID         string                   `json:"id"`
	Category   string                   `json:"category"`
	State      project.MemoryState      `json:"state,omitempty"`
	Provenance project.MemoryProvenance `json:"provenance,omitempty"`
	Version    string                   `json:"version,omitempty"`    // "v1", "v2", etc.
	Supersedes string                   `json:"supersedes,omitempty"` // ID of the previous version superseded
	Refinement string                   `json:"refinement,omitempty"` // short description of what changed
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlugChars.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// Service provides use cases for persisting knowledge and project decisions.
type Service struct {
	store  KnowledgeStore
	topics TopicsRepository
}

// NewService wires a knowledge use case with the given store.
func NewService(store KnowledgeStore) *Service {
	return &Service{store: store}
}

// WithTopicsRepository configures the topics repository on the service.
func (s *Service) WithTopicsRepository(topics TopicsRepository) *Service {
	s.topics = topics
	return s
}

// ListTopics returns all topics from the topics repository.
func (s *Service) ListTopics(ctx context.Context) ([]Topic, error) {
	if s.topics == nil {
		return nil, fmt.Errorf("knowledge service: topics repository is not configured")
	}
	return s.topics.ListTopics(ctx)
}

// GetTopicWithSubtopics returns the topic with its subtopics by slug or id.
func (s *Service) GetTopicWithSubtopics(ctx context.Context, slugOrID string) (*TopicWithSubtopics, error) {
	if s.topics == nil {
		return nil, fmt.Errorf("knowledge service: topics repository is not configured")
	}
	return s.topics.GetTopicWithSubtopics(ctx, slugOrID)
}

// RememberKnowledge validates and stores a community finding in the global knowledge store.
// If the query already exists, it creates a new versioned entry (v2, v3, ...) and records
// a supersedes relation linking the new version to the previous one.
func (s *Service) RememberKnowledge(ctx context.Context, in RememberKnowledgeInput) (*RememberResult, error) {
	if s.store == nil {
		return nil, fmt.Errorf("knowledge service: store is not initialized")
	}
	if strings.TrimSpace(in.Query) == "" {
		return nil, fmt.Errorf("knowledge service: query is required")
	}
	if strings.TrimSpace(in.Title) == "" {
		return nil, fmt.Errorf("knowledge service: title is required")
	}
	if strings.TrimSpace(in.Content) == "" {
		return nil, fmt.Errorf("knowledge service: content is required")
	}
	if strings.TrimSpace(in.SourceURL) == "" {
		return nil, fmt.Errorf("knowledge service: source_url is required (a finding without source is an opinion, not evidence)")
	}
	if len(in.Content) > MaxContentSize {
		return nil, fmt.Errorf("knowledge service: content exceeds maximum allowed size (%d bytes)", MaxContentSize)
	}

	normQuery := project.NormalizeKnowledgeQuery(in.Query)

	// Handle kind="practice" path
	if strings.TrimSpace(in.Kind) == "practice" {
		return s.rememberPractice(ctx, in, normQuery)
	}

	// Determine version: check if an existing finding for this query exists.
	existing, version, supersedesID, err := s.findExistingVersion(ctx, normQuery, in.Version)
	if err != nil {
		return nil, fmt.Errorf("knowledge service: find existing version: %w", err)
	}

	// Compute a refinement description if this is an update.
	refinement := ""
	if existing != nil {
		refinement = ComputeRefinement(existing.Solution, strings.TrimSpace(in.Content))
	}

	finding := project.CommunityFinding{
		Query:     normQuery,
		Title:     strings.TrimSpace(in.Title),
		Problem:   normQuery,
		Solution:  strings.TrimSpace(in.Content),
		SourceURL: strings.TrimSpace(in.SourceURL),
		Community: "agent",
		Score:     100,
		CachedAt:  time.Now().UTC(),
	}

	updated, err := s.store.PutFinding(ctx, finding)
	if err != nil {
		return nil, fmt.Errorf("knowledge service: put finding: %w", err)
	}

	return &RememberResult{
		Stored:     true,
		Updated:    updated,
		ID:         normQuery,
		Category:   "knowledge",
		Version:    version,
		Supersedes: supersedesID,
		Refinement: refinement,
	}, nil
}

// rememberPractice stores a practice guideline via the knowledge store.
func (s *Service) rememberPractice(ctx context.Context, in RememberKnowledgeInput, normQuery string) (*RememberResult, error) {
	content := strings.TrimSpace(in.Content)
	h := sha256.Sum256([]byte(content))
	hash := hex.EncodeToString(h[:])

	name := slugify(in.Title)
	if name == "" {
		name = normQuery
	}

	p := project.PracticeItem{
		Schema:    project.SchemaPractice,
		ID:        "practice:custom:" + name,
		Profile:   "custom",
		Name:      name,
		Title:     strings.TrimSpace(in.Title),
		Content:   content,
		SourceURL: strings.TrimSpace(in.SourceURL),
		Hash:      hash,
		State:     "unverified",
	}

	stored, updated, err := s.store.SyncPractice(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("knowledge service: sync practice: %w", err)
	}

	return &RememberResult{
		Stored:   stored,
		Updated:  updated,
		ID:       p.ID,
		Category: "practice",
	}, nil
}

// findExistingVersion checks whether a finding for the given query already exists
// and returns the next version string and the ID of the superseded entry.
func (s *Service) findExistingVersion(ctx context.Context, normQuery, explicitVersion string) (*project.CommunityFinding, string, string, error) {
	// Search for existing findings with the same normalized query.
	results, err := s.store.SearchFree(ctx, normQuery, 10)
	if err != nil {
		return nil, "", "", err
	}

	var existing *project.CommunityFinding
	var prevVersion string
	for _, r := range results {
		if r.ID == "gotcha:"+normQuery || strings.HasSuffix(r.ID, ":"+normQuery) {
			existing = &project.CommunityFinding{
				Query:     normQuery,
				Title:     r.Title,
				Solution:  r.Content,
				SourceURL: r.SourceURL,
			}
			prevVersion = r.ID
			break
		}
	}

	if existing == nil {
		// First version — use explicit version if provided, otherwise default to v1.
		ver := explicitVersion
		if ver == "" {
			ver = "v1"
		}
		return nil, ver, "", nil
	}

	// Existing finding found — compute next version.
	if explicitVersion != "" {
		return existing, explicitVersion, prevVersion, nil
	}
	return existing, nextVersion(prevVersion), prevVersion, nil
}

// nextVersion returns the next incremental version string.
// If the previous ID contains a version suffix like ":v1", it increments it.
// Otherwise it appends ":v2".
func nextVersion(prevID string) string {
	// Try to extract version from the ID (e.g. "gotcha:query:v1" -> "v2").
	parts := strings.Split(prevID, ":")
	if len(parts) >= 2 {
		last := parts[len(parts)-1]
		if strings.HasPrefix(last, "v") {
			if n, err := extractVersionInt(last); err == nil {
				return fmt.Sprintf("v%d", n+1)
			}
		}
	}
	return "v2"
}

func extractVersionInt(v string) (int, error) {
	n := 0
	for _, r := range strings.TrimPrefix(v, "v") {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("invalid version: %q", v)
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

// ComputeRefinement returns a short description of what changed between the old
// and new content. If the content is identical, it returns an empty string.
func ComputeRefinement(oldContent, newContent string) string {
	if oldContent == newContent {
		return ""
	}
	oldLen := len(oldContent)
	newLen := len(newContent)
	if newLen > oldLen {
		return fmt.Sprintf("content expanded from %d to %d bytes", oldLen, newLen)
	}
	if newLen < oldLen {
		return fmt.Sprintf("content reduced from %d to %d bytes", oldLen, newLen)
	}
	return "content updated (same length, different text)"
}

// normalizeProjectCategory maps supported category names and legacy aliases
// to the canonical project-memory taxonomy.
func normalizeProjectCategory(raw string) string {
	cat := strings.TrimSpace(strings.ToLower(raw))
	switch cat {
	case "decision", "architecture", "architectural", "design", "adr", "fix", "bug_fix":
		return "decision"
	case "pattern", "convention":
		return "convention"
	case "proposal", "idea", "consideration", "note":
		return "proposal"
	case "gotcha", "risk", "warning", "caveat":
		return "gotcha"
	case "constraint", "invariant":
		return "constraint"
	case "history", "log", "episode":
		return "history"
	default:
		return cat
	}
}

// NormalizeProjectCategory applies the canonical project-memory D2 aliases.
func NormalizeProjectCategory(raw string) string { return normalizeProjectCategory(raw) }

// ProjectCategoryApprovalRequired indicates that the caller must ask before
// saving the declaration under the reserved other category.
type ProjectCategoryApprovalRequired struct {
	Category string             `json:"category"`
	Accepted []project.Category `json:"accepted_categories"`
}

func (e *ProjectCategoryApprovalRequired) Error() string {
	return fmt.Sprintf("knowledge service: category %q requires approval to save as other", e.Category)
}

// RememberProject stores structured declarations as approved while preserving
// their provenance. Declarations without human provenance require a source.
func (s *Service) RememberProject(ctx context.Context, in RememberProjectInput) (*RememberResult, error) {
	if s.store == nil {
		return nil, fmt.Errorf("knowledge service: store is not initialized")
	}
	cat := normalizeProjectCategory(in.Category)
	if cat == "" {
		return nil, fmt.Errorf("knowledge service: category is required")
	}
	projectCat := project.Category(cat)
	switch projectCat {
	case project.CategoryDecision, project.CategoryConvention, project.CategoryProposal, project.CategoryGotcha, project.CategoryConstraint, project.CategoryHistory, project.CategoryProcedure:
	default:
		if !in.AllowOther {
			return nil, &ProjectCategoryApprovalRequired{
				Category: in.Category,
				Accepted: []project.Category{project.CategoryDecision, project.CategoryConvention, project.CategoryProposal, project.CategoryGotcha, project.CategoryConstraint, project.CategoryHistory, project.CategoryProcedure},
			}
		}
		projectCat = project.CategoryOther
	}

	if in.GotchaContent != nil {
		if projectCat != project.CategoryGotcha {
			return nil, fmt.Errorf("knowledge service: object content is supported only for gotcha")
		}
		content, err := renderGotchaContent(*in.GotchaContent)
		if err != nil {
			return nil, err
		}
		in.Content = content
	}

	if strings.TrimSpace(in.Title) == "" {
		return nil, fmt.Errorf("knowledge service: title is required")
	}
	if strings.TrimSpace(in.Content) == "" {
		return nil, fmt.Errorf("knowledge service: content is required")
	}
	provenance := in.Provenance
	if provenance == "" {
		provenance = project.MemoryProvenanceAgent
	}
	if provenance != project.MemoryProvenanceHumanConfirmed && provenance != project.MemoryProvenanceRepositoryEvidence && provenance != project.MemoryProvenanceAgent {
		return nil, fmt.Errorf("knowledge service: provenance must be human_confirmed, repository_evidence, or agent, got %q", provenance)
	}
	if provenance != project.MemoryProvenanceHumanConfirmed && strings.TrimSpace(in.SourceURL) == "" {
		return nil, fmt.Errorf("knowledge service: source_url is required unless provenance is human_confirmed")
	}
	if len(in.Content) > MaxContentSize {
		return nil, fmt.Errorf("knowledge service: content exceeds maximum allowed size (%d bytes)", MaxContentSize)
	}

	id := slugify(in.Title)
	if id == "" {
		id = fmt.Sprintf("%s-%d", cat, time.Now().UTC().UnixNano())
	}

	now := time.Now().UTC()
	state := project.MemoryStateApproved
	source := project.ProvenanceDerived
	var evidence []string
	if sourceURL := strings.TrimSpace(in.SourceURL); sourceURL != "" {
		evidence = []string{sourceURL}
	}
	if provenance == project.MemoryProvenanceHumanConfirmed {
		source = project.ProvenanceUser
		if len(evidence) > 0 {
			source = project.ProvenanceConfirmed
		}
	}
	decision := project.Decision{
		Schema:        project.SchemaDecision,
		ID:            id,
		Category:      projectCat,
		Title:         strings.TrimSpace(in.Title),
		Content:       strings.TrimSpace(in.Content),
		GotchaContent: in.GotchaContent,
		Justification: strings.TrimSpace(in.Content),
		Source:        source,
		Evidence:      evidence,
		State:         state,
		Provenance:    provenance,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := decision.Validate(); err != nil {
		return nil, fmt.Errorf("knowledge service: invalid decision: %w", err)
	}

	updated, err := s.store.PutDecision(ctx, decision)
	if err != nil {
		return nil, fmt.Errorf("knowledge service: put decision: %w", err)
	}

	return &RememberResult{
		Stored:     true,
		Updated:    updated,
		ID:         id,
		Category:   "project",
		State:      state,
		Provenance: provenance,
	}, nil
}

// Reindex fills the embedding vector of every stored document and reports
// what happened. It is the explicit entry point of the reindexing: writes
// alone never embed. A failing store returns the counts it reached together
// with the error, so the caller can tell "indexed nothing" from "indexed
// nothing because everything failed".
func (s *Service) Reindex(ctx context.Context) (project.ReindexResult, error) {
	if s.store == nil {
		return project.ReindexResult{}, fmt.Errorf("knowledge service: store is not initialized")
	}
	result, err := s.store.ReindexKnowledge(ctx)
	if err != nil {
		return result, fmt.Errorf("knowledge service: reindex: %w", err)
	}
	return result, nil
}
