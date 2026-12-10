// Package community is the HTTP CommunityProvider adapter: it searches
// StackOverflow (Stack Exchange API) and Reddit for an answer, strips the
// HTML noise and synthesizes CommunityFinding values the cache can persist.
//
// Both providers are consulted on every search; a provider that fails is
// dropped (fail-soft) and only when both fail does the search return an
// error. No API key is required for either endpoint.
package community

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
)

// Default endpoints of the public, key-less APIs.
const (
	DefaultStackExchangeURL = "https://api.stackexchange.com"
	DefaultRedditURL        = "https://www.reddit.com"

	// maxFindings bounds the merged result so a noisy query cannot flood
	// the cache.
	maxFindings = 5

	// answerFetchTimeout bounds the extra answers round-trip.
	answerFetchTimeout = 5 * time.Second

	problemRunes  = 600
	solutionRunes = 1200
)

// Provider fetches community findings over HTTP.
type Provider struct {
	client            *http.Client
	stackExchangeBase string
	redditBase        string
}

// Compile-time port satisfaction.
var _ doccache.CommunityProvider = (*Provider)(nil)

// New wires the default multi-source community provider (StackOverflow/Reddit,
// GitHub Issues, and Hacker News) with a shared HTTP client and bounded timeout.
func New() *CompositeProvider {
	client := &http.Client{Timeout: 10 * time.Second}
	return NewComposite(
		defaultCompositeTimeout,
		NewWith(client, DefaultStackExchangeURL, DefaultRedditURL),
		NewGitHubIssuesProvider(client, DefaultGitHubAPIURL),
		NewHackerNewsProvider(client, DefaultHackerNewsURL),
	)
}

// NewWith wires the provider with a test client and base URLs.
func NewWith(client *http.Client, stackExchangeBase, redditBase string) *Provider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Provider{
		client:            client,
		stackExchangeBase: strings.TrimRight(stackExchangeBase, "/"),
		redditBase:        strings.TrimRight(redditBase, "/"),
	}
}

// SearchCommunity queries both providers and returns the merged findings,
// best first (score descending, then community and title for determinism).
func (p *Provider) SearchCommunity(ctx context.Context, query string) ([]project.CommunityFinding, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("community search: query is required")
	}

	var findings []project.CommunityFinding
	var errs []string

	so, err := p.searchStackExchange(ctx, query)
	if err != nil {
		errs = append(errs, "stackoverflow: "+err.Error())
	}
	findings = append(findings, so...)

	rd, err := p.searchReddit(ctx, query)
	if err != nil {
		errs = append(errs, "reddit: "+err.Error())
	}
	findings = append(findings, rd...)

	if len(findings) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("community search: %s", strings.Join(errs, "; "))
	}

	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Score != findings[j].Score {
			return findings[i].Score > findings[j].Score
		}
		if findings[i].Community != findings[j].Community {
			return findings[i].Community < findings[j].Community
		}
		return findings[i].Title < findings[j].Title
	})
	if len(findings) > maxFindings {
		findings = findings[:maxFindings]
	}
	return findings, nil
}

// searchStackExchange runs the two-step Stack Exchange flow: find the
// questions, then take the top answer of the best one as the solution.
func (p *Provider) searchStackExchange(ctx context.Context, query string) ([]project.CommunityFinding, error) {
	endpoint := p.stackExchangeBase + "/2.3/search/advanced?" + url.Values{
		"order":    {"desc"},
		"sort":     {"relevance"},
		"q":        {query},
		"site":     {"stackoverflow"},
		"pagesize": {"3"},
		"filter":   {"withbody"},
	}.Encode()

	var payload struct {
		Items []struct {
			QuestionID int    `json:"question_id"`
			Title      string `json:"title"`
			Link       string `json:"link"`
			Score      int    `json:"score"`
			Body       string `json:"body"`
		} `json:"items"`
	}
	if err := p.getJSON(ctx, endpoint, &payload); err != nil {
		return nil, err
	}

	findings := make([]project.CommunityFinding, 0, len(payload.Items))
	for i, item := range payload.Items {
		solution := ""
		// The answer of the top question is the actual solution; later
		// questions keep an empty solution rather than failing the batch.
		if i == 0 {
			solution = p.topAnswer(ctx, item.QuestionID)
		}
		findings = append(findings, project.CommunityFinding{
			Query:     query,
			Title:     item.Title,
			Problem:   truncateRunes(stripHTML(item.Body), problemRunes),
			Solution:  truncateRunes(stripHTML(solution), solutionRunes),
			SourceURL: item.Link,
			Community: "StackOverflow",
			Score:     item.Score,
		})
	}
	return findings, nil
}

// topAnswer returns the highest-voted answer body of a question, or "" when
// the answers cannot be fetched: a missing answer degrades the finding, it
// never fails the search.
func (p *Provider) topAnswer(ctx context.Context, questionID int) string {
	endpoint := fmt.Sprintf("%s/2.3/questions/%d/answers?%s", p.stackExchangeBase, questionID, url.Values{
		"order":    {"desc"},
		"sort":     {"votes"},
		"site":     {"stackoverflow"},
		"pagesize": {"1"},
		"filter":   {"withbody"},
	}.Encode())

	answerCtx, cancel := context.WithTimeout(ctx, answerFetchTimeout)
	defer cancel()

	var payload struct {
		Items []struct {
			Body string `json:"body"`
		} `json:"items"`
	}
	if err := p.getJSON(answerCtx, endpoint, &payload); err != nil || len(payload.Items) == 0 {
		return ""
	}
	return payload.Items[0].Body
}

// searchReddit queries Reddit's public search endpoint.
func (p *Provider) searchReddit(ctx context.Context, query string) ([]project.CommunityFinding, error) {
	endpoint := p.redditBase + "/search.json?" + url.Values{
		"q":        {query},
		"limit":    {"3"},
		"raw_json": {"1"},
	}.Encode()

	var payload struct {
		Data struct {
			Children []struct {
				Data struct {
					Title     string `json:"title"`
					SelfText  string `json:"selftext"`
					Permalink string `json:"permalink"`
					Score     int    `json:"score"`
					Subreddit string `json:"subreddit"`
				} `json:"data"`
			} `json:"children"`
		} `json:"data"`
	}
	if err := p.getJSON(ctx, endpoint, &payload); err != nil {
		return nil, err
	}

	findings := make([]project.CommunityFinding, 0, len(payload.Data.Children))
	for _, child := range payload.Data.Children {
		item := child.Data
		if item.Permalink == "" {
			continue
		}
		findings = append(findings, project.CommunityFinding{
			Query: query,
			Title: item.Title,
			// A Reddit thread is itself the discussion of the solution;
			// the title carries the problem, the body the solution.
			Problem:   "",
			Solution:  truncateRunes(normalizeText(item.SelfText), solutionRunes),
			SourceURL: "https://www.reddit.com" + item.Permalink,
			Community: "Reddit",
			Score:     item.Score,
		})
	}
	return findings, nil
}

// getJSON performs a GET and decodes the JSON body into out.
func (p *Provider) getJSON(ctx context.Context, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	// Reddit rejects generic user agents with HTTP 403; use Reddit's required
	// descriptive format (<platform>:<app ID>:<version> (by /u/<username>)).
	req.Header.Set("User-Agent", "linux:pandorx.knowledge.cache:v0.1.0 (by /u/pandorx)")

	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Drain so the connection can be reused, then report the status.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

// --- synthesis helpers -----------------------------------------------------

var (
	htmlCommentRe  = regexp.MustCompile(`(?s)<!--.*?-->`)
	scriptStyleRe  = regexp.MustCompile(`(?s)<(script|style)\b[^>]*>.*?</(script|style)>`)
	blockBreakRe   = regexp.MustCompile(`(?i)</?(p|div|li|h[1-6]|pre|tr|blockquote)>|<br\s*/?>`)
	tagRe          = regexp.MustCompile(`(?s)<[^>]+>`)
	multiSpaceRe   = regexp.MustCompile(`[ \t]{2,}`)
	multiNewlineRe = regexp.MustCompile(`\n{3,}`)
	numericEntRe   = regexp.MustCompile(`&#(x?)([0-9a-fA-F]+);`)
)

// stripHTML removes HTML noise from an API body: tags, scripts, comments and
// entities become readable text with paragraph breaks preserved.
func stripHTML(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	s = htmlCommentRe.ReplaceAllString(s, " ")
	s = scriptStyleRe.ReplaceAllString(s, " ")
	s = blockBreakRe.ReplaceAllString(s, "\n")
	s = tagRe.ReplaceAllString(s, " ")
	s = decodeEntities(s)
	s = multiSpaceRe.ReplaceAllString(s, " ")
	s = multiNewlineRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// normalizeText cleans plain-text bodies (Reddit markdown): trim and collapse
// excessive blank lines without touching indentation or markdown.
func normalizeText(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = multiNewlineRe.ReplaceAllString(s, "\n\n")
	return s
}

// decodeEntities decodes the HTML entities an API body can carry.
func decodeEntities(s string) string {
	s = numericEntRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := numericEntRe.FindStringSubmatch(m)
		base := 10
		digits := parts[2]
		if parts[1] == "x" {
			base = 16
		}
		var r rune
		if base == 16 {
			_, err := fmt.Sscanf(digits, "%x", &r)
			if err != nil {
				return m
			}
		} else {
			_, err := fmt.Sscanf(digits, "%d", &r)
			if err != nil {
				return m
			}
		}
		if r == 0 || r > utf8.MaxRune {
			return m
		}
		return string(r)
	})
	replacer := strings.NewReplacer(
		"&nbsp;", " ",
		"&quot;", `"`,
		"&apos;", "'",
		"&#39;", "'",
		"&lt;", "<",
		"&gt;", ">",
		"&amp;", "&",
	)
	return replacer.Replace(s)
}

// truncateRunes shortens s to at most n runes, appending an ellipsis when it
// cuts: a cache entry must stay bounded, a thread can be arbitrarily long.
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n]) + "…"
}
