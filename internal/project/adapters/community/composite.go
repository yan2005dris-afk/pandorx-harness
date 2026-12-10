package community

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

const defaultCompositeTimeout = 10 * time.Second

// CompositeProvider fans out community searches across multiple providers
// concurrently with a bounded timeout and fail-soft aggregation.
type CompositeProvider struct {
	providers []doccache.CommunityProvider
	timeout   time.Duration
	maxItems  int
}

// Compile-time port satisfaction.
var _ doccache.CommunityProvider = (*CompositeProvider)(nil)

// NewComposite creates a CompositeProvider that queries all non-nil providers
// concurrently and merges their findings.
func NewComposite(timeout time.Duration, providers ...doccache.CommunityProvider) *CompositeProvider {
	if timeout <= 0 {
		timeout = defaultCompositeTimeout
	}
	filtered := make([]doccache.CommunityProvider, 0, len(providers))
	for _, p := range providers {
		if p != nil {
			filtered = append(filtered, p)
		}
	}
	return &CompositeProvider{
		providers: filtered,
		timeout:   timeout,
		maxItems:  maxFindings,
	}
}

// SearchCommunity queries all configured providers concurrently, drops
// individual provider errors when other providers succeed (fail-soft), and
// returns findings sorted by score descending, then community and title.
func (c *CompositeProvider) SearchCommunity(ctx context.Context, query string) ([]project.CommunityFinding, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("community search: query is required")
	}
	if len(c.providers) == 0 {
		return nil, nil
	}

	searchCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	type result struct {
		findings []project.CommunityFinding
		err      error
	}
	results := make([]result, len(c.providers))

	var wg sync.WaitGroup
	for i, provider := range c.providers {
		wg.Add(1)
		go func(idx int, p doccache.CommunityProvider) {
			defer wg.Done()
			f, err := p.SearchCommunity(searchCtx, query)
			results[idx] = result{findings: f, err: err}
		}(i, provider)
	}
	wg.Wait()

	var findings []project.CommunityFinding
	var errs []string
	for _, res := range results {
		if res.err != nil {
			errs = append(errs, res.err.Error())
		}
		findings = append(findings, res.findings...)
	}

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
	limit := c.maxItems
	if limit <= 0 {
		limit = maxFindings
	}
	if len(findings) > limit {
		findings = findings[:limit]
	}
	return findings, nil
}
