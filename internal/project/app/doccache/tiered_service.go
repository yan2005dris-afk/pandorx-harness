package doccache

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/inspect"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// Source labels of the tiered cascade (S4). The CLI prints them verbatim so
// the user always knows which level answered.
const (
	SourceLocal     = "LOCAL CACHE"
	SourceContext7  = "CONTEXT7"
	SourceCommunity = "COMMUNITY" // rendered as "COMMUNITY: <name>"
	SourceNone      = "NONE"
)

// TieredResult is the answer of one cascade run.
type TieredResult struct {
	// Source names the level that answered: LOCAL CACHE, CONTEXT7,
	// COMMUNITY: <name>, or NONE when nothing could answer.
	Source string

	// Content is the knowledge block (markdown), empty when Source is NONE.
	Content string

	// Warning carries non-fatal failures (offline, quota): the cascade
	// degrades to what it has, it never panics.
	Warning string
}

// TieredService is the three-level knowledge cascade (S3):
//
//  1. Local: cached gotchas and cached official docs — free and instant.
//  2. Context7: official documentation for a library named in the query,
//     fetched on miss and persisted for the next time.
//  3. Community: StackOverflow/Reddit for diagnostic questions, synthesized
//     into a finding and persisted so the next answer is offline.
//
// Every external result is written back to the local cache: the first query
// pays the network, every later query pays nothing.
type TieredService struct {
	docs      *Service
	community CommunityStore
	provider  CommunityProvider
}

// NewTieredService wires the cascade. docs may be nil (no official-docs
// level); community or provider may be nil to disable their levels.
func NewTieredService(docs *Service, community CommunityStore, provider CommunityProvider) *TieredService {
	return &TieredService{docs: docs, community: community, provider: provider}
}

// diagnosticMarkers are the words that turn a question into a troubleshooting
// question: documentation does not answer these, the community does.
var diagnosticMarkers = []string{
	"error", "errors", "panic", "exception", "fails", "failed", "failure",
	"bug", "crash", "crashes", "undefined", "not working", "doesn't work",
	"compile", "compilation", "stack trace", "traceback", "deadlock",
	"race", "racy", "leak", "hung", "hangs", "segfault", "core dumped",
}

// looksDiagnostic reports whether a question is about a failure rather than
// an API reference.
func looksDiagnostic(query string) bool {
	lower := strings.ToLower(query)
	for _, marker := range diagnosticMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// Retrieve runs the cascade for query. forceWeb skips the local levels and
// re-fetches everything external.
func (t *TieredService) Retrieve(ctx context.Context, query string, forceWeb bool) TieredResult {
	q := strings.TrimSpace(query)
	if q == "" {
		return TieredResult{Source: SourceNone}
	}
	diagnostic := looksDiagnostic(q)
	techs := inspect.KnownTechnologiesIn(q)
	var warnings []string
	note := func(prefix string, err error) {
		if err != nil {
			warnings = append(warnings, prefix+": "+err.Error())
		}
	}
	warning := func() string { return strings.Join(warnings, "; ") }

	// --- Level 1: local cache ---------------------------------------------
	if !forceWeb {
		if t.community != nil {
			finding, err := t.community.GetFinding(ctx, q)
			note("local gotcha", err)
			if finding != nil {
				return TieredResult{Source: SourceLocal, Content: renderFinding(*finding), Warning: warning()}
			}
		}
		// Official docs only answer reference questions: a spec block
		// never fixes a panic.
		if t.docs != nil && len(techs) > 0 && !diagnostic {
			block, err := t.docs.GetTechContext(ctx, techs)
			note("local docs", err)
			if strings.TrimSpace(block) != "" {
				return TieredResult{Source: SourceLocal, Content: block, Warning: warning()}
			}
		}
	}

	// --- Level 2: official documentation (Context7) -----------------------
	if t.docs != nil && len(techs) > 0 && !diagnostic {
		if _, err := t.docs.SyncTechnologies(ctx, techs, forceWeb); err != nil {
			note("context7", err)
		}
		block, err := t.docs.GetTechContext(ctx, techs)
		note("context7", err)
		if strings.TrimSpace(block) != "" {
			return TieredResult{Source: SourceContext7, Content: block, Warning: warning()}
		}
	}

	// --- Level 3: community ----------------------------------------------
	if t.provider != nil {
		findings, err := t.provider.SearchCommunity(ctx, q)
		note("community", err)
		if len(findings) > 0 {
			best := pickBestFinding(findings)
			best.Query = q
			if best.CachedAt.IsZero() {
				best.CachedAt = time.Now().UTC()
			}
			if t.community != nil {
				note("cache write", t.community.PutFinding(ctx, best))
			}
			return TieredResult{
				Source:  SourceCommunity + ": " + best.Community,
				Content: renderFinding(best),
				Warning: warning(),
			}
		}
	}

	return TieredResult{Source: SourceNone, Warning: warning()}
}

// pickBestFinding returns the highest-scored finding; ties keep the first.
func pickBestFinding(findings []project.CommunityFinding) project.CommunityFinding {
	best := findings[0]
	for _, f := range findings[1:] {
		if f.Score > best.Score {
			best = f
		}
	}
	return best
}

// renderFinding synthesizes a finding into the markdown block the Planner
// and the CLI both display: problem, solution and provenance.
func renderFinding(f project.CommunityFinding) string {
	title := strings.TrimSpace(f.Title)
	if title == "" {
		title = strings.TrimSpace(f.Query)
	}
	var b strings.Builder
	b.WriteString("### " + title + "\n\n")
	if p := strings.TrimSpace(f.Problem); p != "" {
		b.WriteString("**Problem:** " + p + "\n\n")
	}
	if s := strings.TrimSpace(f.Solution); s != "" {
		b.WriteString("**Solution:** " + s + "\n\n")
	}
	b.WriteString("**Source:** [" + f.Community + "] " + f.SourceURL +
		" (score " + strconv.Itoa(f.Score) + ")")
	return b.String()
}
