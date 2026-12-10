// Package context7 is the HTTP DocProvider adapter: it resolves a technology
// name to its canonical Context7 library ID and fetches the documentation
// markdown over the public REST API, without MCP subprocesses.
package context7

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// DefaultBaseURL is the public Context7 REST API. The MCP entry in the
// governance catalog (https://mcp.context7.com/mcp) ships resolve-library-id
// and query-docs as MCP tools; this adapter talks to the same service over
// HTTP so tests can use httptest.Server.
const DefaultBaseURL = "https://context7.com"

// Provider fetches documentation from Context7 over HTTP.
type Provider struct {
	client  *http.Client
	baseURL string
	apiKey  string
}

// Compile-time port satisfaction.
var _ doccache.DocProvider = (*Provider)(nil)

// New wires the provider with a real HTTP client, the default base URL,
// and CONTEXT7_API_KEY from the environment if set.
func New() *Provider {
	return &Provider{
		client:  &http.Client{Timeout: 30 * time.Second},
		baseURL: DefaultBaseURL,
		apiKey:  strings.TrimSpace(os.Getenv("CONTEXT7_API_KEY")),
	}
}

// NewWith wires the provider with a test client and base URL.
func NewWith(client *http.Client, baseURL string) *Provider {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &Provider{
		client:  client,
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  strings.TrimSpace(os.Getenv("CONTEXT7_API_KEY")),
	}
}

func (p *Provider) attachAuth(req *http.Request) {
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
}

// ResolveAndFetch resolves techName to a canonical library ID, then fetches
// the documentation. A missing library or any network/quota failure is a
// typed error the use case turns into a warning.
func (p *Provider) ResolveAndFetch(ctx context.Context, techName string) (*project.TechDoc, error) {
	libraryID, err := p.resolveLibraryID(ctx, techName)
	if err != nil {
		return nil, err
	}
	content, err := p.queryDocs(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	return &project.TechDoc{
		LibraryID:  libraryID,
		Technology: techName,
		Content:    content,
		CachedAt:   time.Now().UTC(),
	}, nil
}

func (p *Provider) resolveLibraryID(ctx context.Context, techName string) (string, error) {
	// Context7 v2 resolve endpoint: GET /api/v2/libs/search?query=<tech>
	u := p.baseURL + "/api/v2/libs/search?query=" + url.QueryEscape(techName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", fmt.Errorf("context7 resolve: %w", err)
	}
	p.attachAuth(req)
	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("context7 resolve: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("context7 resolve: status %d for %q", resp.StatusCode, techName)
	}
	var payload struct {
		Results []struct {
			ID string `json:"id"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("context7 resolve: decode: %w", err)
	}
	if len(payload.Results) == 0 || payload.Results[0].ID == "" {
		return "", fmt.Errorf("context7 resolve: no library found for %q", techName)
	}
	return payload.Results[0].ID, nil
}

func (p *Provider) queryDocs(ctx context.Context, libraryID string) (string, error) {
	// Context7 v2 context endpoint: GET /api/v2/context?libraryId=<id>&query=overview
	// Note: Context7 requires a query parameter (e.g. query=overview); omitting it causes a validation_error.
	u := p.baseURL + "/api/v2/context?libraryId=" + url.QueryEscape(libraryID) + "&query=overview"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", fmt.Errorf("context7 query: %w", err)
	}
	p.attachAuth(req)
	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("context7 query: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("context7 query: status %d for %q", resp.StatusCode, libraryID)
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("context7 query: read: %w", err)
	}

	// Context7 may return raw markdown/text directly or a JSON object with a "context" field.
	trimmed := strings.TrimSpace(string(bodyBytes))
	if strings.HasPrefix(trimmed, "{") {
		var payload struct {
			Context string `json:"context"`
		}
		if err := json.Unmarshal(bodyBytes, &payload); err == nil && payload.Context != "" {
			trimmed = strings.TrimSpace(payload.Context)
		}
	}

	if trimmed == "" {
		return "", fmt.Errorf("context7 query: empty context for %q", libraryID)
	}
	return trimmed, nil
}
