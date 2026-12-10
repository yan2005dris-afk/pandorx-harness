package community

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// DefaultGitHubAPIURL is the public GitHub REST API base URL.
const (
	DefaultGitHubAPIURL = "https://api.github.com"
	defaultGitHubLimit  = 3
)

// GitHubIssuesProvider searches GitHub Issues via the REST search API.
type GitHubIssuesProvider struct {
	client  *http.Client
	baseURL string
	limit   int
}

// Compile-time port satisfaction.
var _ doccache.CommunityProvider = (*GitHubIssuesProvider)(nil)

// NewGitHubIssuesProvider creates a GitHubIssuesProvider with the given HTTP
// client and base URL (defaulting to DefaultGitHubAPIURL when empty).
func NewGitHubIssuesProvider(client *http.Client, baseURL string) *GitHubIssuesProvider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultGitHubAPIURL
	}
	return &GitHubIssuesProvider{
		client:  client,
		baseURL: strings.TrimRight(baseURL, "/"),
		limit:   defaultGitHubLimit,
	}
}

// SearchCommunity queries GitHub's issue search endpoint and maps issues to
// CommunityFinding values.
func (p *GitHubIssuesProvider) SearchCommunity(ctx context.Context, query string) ([]project.CommunityFinding, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("github issues search: query is required")
	}

	limit := p.limit
	if limit <= 0 {
		limit = defaultGitHubLimit
	}

	endpoint := p.baseURL + "/search/issues?" + url.Values{
		"q":        {query + " is:issue"},
		"per_page": {strconv.Itoa(limit)},
	}.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "pandorx")
	if token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("github issues: status %d", resp.StatusCode)
	}

	var payload struct {
		Items []struct {
			Title    string `json:"title"`
			Body     string `json:"body"`
			HTMLURL  string `json:"html_url"`
			State    string `json:"state"`
			Comments int    `json:"comments"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("github issues: decode: %w", err)
	}

	findings := make([]project.CommunityFinding, 0, len(payload.Items))
	for _, item := range payload.Items {
		if strings.TrimSpace(item.HTMLURL) == "" {
			continue
		}
		state := strings.TrimSpace(item.State)
		if state == "" {
			state = "unknown"
		}
		findings = append(findings, project.CommunityFinding{
			Query:     query,
			Title:     item.Title,
			Problem:   truncateRunes(normalizeText(item.Body), problemRunes),
			Solution:  fmt.Sprintf("State: %s (%d comments) — %s", state, item.Comments, item.HTMLURL),
			SourceURL: item.HTMLURL,
			Community: "GitHub Issues",
			Score:     item.Comments,
		})
	}
	return findings, nil
}
