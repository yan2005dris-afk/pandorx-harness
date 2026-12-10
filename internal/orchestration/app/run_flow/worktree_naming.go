package run_flow

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// WorktreeOptions configures the creation of an isolated Git worktree.
type WorktreeOptions struct {
	JobID      string // Mandatory unique job identifier
	Task       string // The natural language task or command
	TicketID   string // Optional ticket or slug identifier
	Account    string // Explicit account name override (optional)
	BaseBranch string // Remote base branch to fetch before creating a ticket worktree
	BranchName string // Explicit branch name; collisions require Resume
	Directory  string // Explicit worktree directory
	Resume     bool   // Reuse an existing explicit branch and worktree
}

var scpLikeURLRegex = regexp.MustCompile(`^git@([^:]+):([^/]+)/(.+?)(?:\.git)?$`)

// ResolveGitAccount determines the GitHub account/owner from remotes or configuration.
func (m *WorktreeManager) ResolveGitAccount(ctx context.Context) string {
	root, err := m.repoRoot(ctx)
	if err != nil {
		return "pandorx"
	}

	// 1. Try github.user config
	if out, err := m.run(ctx, root, "config", "github.user"); err == nil {
		if u := strings.TrimSpace(string(out)); u != "" {
			return sanitizeSegment(u)
		}
	}

	// 2. Try remote.origin.url
	if out, err := m.run(ctx, root, "remote", "get-url", "origin"); err == nil {
		remote := strings.TrimSpace(string(out))
		if acct := parseRemoteAccount(remote); acct != "" {
			return sanitizeSegment(acct)
		}
	}

	// 3. Try git user.name
	if out, err := m.run(ctx, root, "config", "user.name"); err == nil {
		if name := strings.TrimSpace(string(out)); name != "" {
			// Extract single word or hyphenated slug from user name
			slug := sanitizeSegment(name)
			if slug != "" {
				return slug
			}
		}
	}

	return "pandorx"
}

func parseRemoteAccount(remote string) string {
	if remote == "" {
		return ""
	}

	// Match SSH format: git@github.com:owner/repo.git
	if m := scpLikeURLRegex.FindStringSubmatch(remote); len(m) >= 3 {
		return m[2]
	}

	// Match HTTPS format: https://github.com/owner/repo.git
	if u, err := url.Parse(remote); err == nil {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 1 && parts[0] != "" {
			return parts[0]
		}
	}

	return ""
}

// SynthesizeBranchName formats a Git branch as [account]/[type]/[task].
func SynthesizeBranchName(account string, opts WorktreeOptions) string {
	acct := strings.TrimSpace(account)
	if acct == "" {
		acct = "pandorx"
	}
	acct = sanitizeSegment(acct)

	branchType, taskSlug := extractTypeAndSlug(opts.TicketID, opts.Task, opts.JobID)
	return acct + "/" + branchType + "/" + taskSlug
}

// TicketBranchName returns the PR1 branch name without an account or job suffix.
func TicketBranchName(ticketID, task string) string {
	branchType, _ := extractTypeAndSlug(ticketID, task, "")
	if branchType != "fix" {
		branchType = "feat"
	}
	return branchType + "/" + ticketID
}

func extractTypeAndSlug(ticketID, task, jobID string) (string, string) {
	rawTask := strings.TrimSpace(task)
	ticket := strings.TrimSpace(ticketID)

	// Determine type
	branchType := "feat"
	lower := strings.ToLower(rawTask)
	lowerTicket := strings.ToLower(ticket)

	switch {
	case strings.HasPrefix(lower, "fix") || strings.HasPrefix(lower, "bug") || strings.HasPrefix(lower, "arreglar") || strings.Contains(lowerTicket, "fix"):
		branchType = "fix"
	case strings.HasPrefix(lower, "doc") || strings.Contains(lowerTicket, "doc"):
		branchType = "docs"
	case strings.HasPrefix(lower, "test") || strings.Contains(lowerTicket, "test"):
		branchType = "test"
	case strings.HasPrefix(lower, "refactor") || strings.Contains(lowerTicket, "refactor"):
		branchType = "refactor"
	case strings.HasPrefix(lower, "chore") || strings.Contains(lowerTicket, "chore"):
		branchType = "chore"
	}

	// Determine task slug
	var slugSource string
	if ticket != "" && !strings.EqualFold(ticket, "epic") {
		slugSource = ticket
	} else if rawTask != "" {
		// Use first line or up to 6 words of task
		lines := strings.Split(rawTask, "\n")
		slugSource = lines[0]
	}

	slug := slugify(slugSource)
	if slug == "" {
		slug = "task"
	}

	// Suffix job short hash for guaranteed uniqueness
	suffix := jobShortSuffix(jobID)
	if suffix != "" {
		slug = slug + "-" + suffix
	}

	return branchType, slug
}

func jobShortSuffix(jobID string) string {
	id := strings.TrimSpace(jobID)
	id = strings.TrimPrefix(id, "job-")
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func slugify(s string) string {
	var words []string
	cur := strings.Builder{}

	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(unicode.ToLower(r))
		} else {
			if cur.Len() > 0 {
				words = append(words, cur.String())
				cur.Reset()
			}
		}
	}
	if cur.Len() > 0 {
		words = append(words, cur.String())
	}

	// Limit to max 5 meaningful words
	if len(words) > 5 {
		words = words[:5]
	}
	res := strings.Join(words, "-")
	if len(res) > 40 {
		res = res[:40]
		res = strings.TrimRight(res, "-")
	}
	return res
}

func sanitizeSegment(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "pandorx"
	}
	return res
}
