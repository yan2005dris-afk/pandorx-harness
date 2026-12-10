package community

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// DefaultHackerNewsURL is the public Algolia Hacker News search API base URL.
const (
	DefaultHackerNewsURL = "https://hn.algolia.com"
	defaultHNLimit       = 3
)

// HackerNewsProvider searches Hacker News stories via the Algolia HN API.
type HackerNewsProvider struct {
	client  *http.Client
	baseURL string
	limit   int
}

// Compile-time port satisfaction.
var _ doccache.CommunityProvider = (*HackerNewsProvider)(nil)

// NewHackerNewsProvider creates a HackerNewsProvider with the given HTTP
// client and base URL (defaulting to DefaultHackerNewsURL when empty).
func NewHackerNewsProvider(client *http.Client, baseURL string) *HackerNewsProvider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultHackerNewsURL
	}
	return &HackerNewsProvider{
		client:  client,
		baseURL: strings.TrimRight(baseURL, "/"),
		limit:   defaultHNLimit,
	}
}

// SearchCommunity queries the Algolia HN story search endpoint and maps hits
// to CommunityFinding values.
func (p *HackerNewsProvider) SearchCommunity(ctx context.Context, query string) ([]project.CommunityFinding, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("hackernews search: query is required")
	}

	limit := p.limit
	if limit <= 0 {
		limit = defaultHNLimit
	}

	endpoint := p.baseURL + "/api/v1/search?" + url.Values{
		"query":       {query},
		"tags":        {"story"},
		"hitsPerPage": {strconv.Itoa(limit)},
	}.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pandorx")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("hackernews: status %d", resp.StatusCode)
	}

	var payload struct {
		Hits []struct {
			ObjectID    string `json:"objectID"`
			Title       string `json:"title"`
			URL         string `json:"url"`
			Points      int    `json:"points"`
			NumComments int    `json:"num_comments"`
			StoryText   string `json:"story_text"`
		} `json:"hits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("hackernews: decode: %w", err)
	}

	findings := make([]project.CommunityFinding, 0, len(payload.Hits))
	for _, hit := range payload.Hits {
		hnItemURL := ""
		if strings.TrimSpace(hit.ObjectID) != "" {
			hnItemURL = "https://news.ycombinator.com/item?id=" + hit.ObjectID
		}
		sourceURL := strings.TrimSpace(hit.URL)
		if sourceURL == "" {
			sourceURL = hnItemURL
		}
		if sourceURL == "" {
			continue
		}

		excerpt := truncateRunes(stripHTML(hit.StoryText), problemRunes)
		meta := fmt.Sprintf("%d points, %d comments", hit.Points, hit.NumComments)
		if hnItemURL != "" {
			meta += " — " + hnItemURL
		}
		solution := meta
		if excerpt != "" {
			solution = truncateRunes(excerpt+"\n\n"+meta, solutionRunes)
		}

		findings = append(findings, project.CommunityFinding{
			Query:     query,
			Title:     hit.Title,
			Problem:   excerpt,
			Solution:  solution,
			SourceURL: sourceURL,
			Community: "Hacker News",
			Score:     hit.Points,
		})
	}
	return findings, nil
}
