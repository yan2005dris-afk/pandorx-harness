package inspect

import (
	"sort"
	"strings"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// DetectTechnologies maps the dependencies the inspector already parsed into
// clean technology identifiers (basenames) so the doc cache can sync them.
//
// The source of truth is the inspector's own token vocabulary (depRules):
// a token like "go.etcd.io/bbolt" becomes "bbolt" and "github.com/spf13/cobra"
// becomes "cobra". Tokens are matched on the same path-segment boundaries the
// inspector uses, so "socket.io" never reads as "io".
//
// The input is the list of raw dependency names the reader extracted from
// manifests (go.mod, package.json, etc.) — not human evidence strings — and
// the output is sorted and deduplicated for determinism.
func DetectTechnologies(deps []string) []string {
	byToken := map[string]string{}
	for _, rule := range inspectionTokens() {
		byToken[rule.token] = cleanToken(rule.token)
	}

	seen := map[string]bool{}
	var out []string
	for _, dep := range deps {
		dep = strings.TrimSpace(dep)
		if dep == "" || seen[dep] {
			continue
		}
		if depMatchesAny(dep, tokensOf(byToken)) {
			clean := cleanToken(dep)
			if clean != "" && !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
			continue
		}
		// Fall back to the clean token even when the vocabulary does not
		// know the dependency: an unknown library is still a library.
		clean := cleanToken(dep)
		if clean != "" && !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	sort.Strings(out)
	return out
}

// TechnologiesFromDecisions analyzes Title, Content, Justification, Guardrails, Evidence
// of each project.Decision using KnownTechnologiesIn and DetectTechnologies, returning
// a sorted and deduplicated list of clean technology identifiers (e.g. sqlite, cobra,
// bubbletea). Decisions may be nil or empty; in that case the function returns nil.
func TechnologiesFromDecisions(decisions []*project.Decision) []string {
	if decisions == nil || len(decisions) == 0 {
		return nil
	}

	var allTexts []string
	for _, d := range decisions {
		allTexts = append(allTexts, d.Title, d.Content, d.Justification)
		allTexts = append(allTexts, d.Guardrails...)
		allTexts = append(allTexts, d.Evidence...)
	}

	// Extract technologies from each text using KnownTechnologiesIn
	var deps []string
	for _, t := range allTexts {
		extracted := KnownTechnologiesIn(t)
		deps = append(deps, extracted...)
	}

	// Also try DetectTechnologies on any raw module paths found in Evidence
	// (e.g., "go.mod: go.etcd.io/bbolt v1.5.0" → extract "go.etcd.io/bbolt").
	var rawDeps []string
	for _, d := range decisions {
		for _, e := range d.Evidence {
			if idx := strings.Index(e, ":"); idx >= 0 {
				fields := strings.Fields(e[idx+1:])
				if len(fields) > 0 && (strings.Contains(fields[0], "/") || strings.Contains(fields[0], ".")) {
					rawDeps = append(rawDeps, fields[0])
				}
			}
		}
	}
	if len(rawDeps) > 0 {
		rawExtracted := DetectTechnologies(rawDeps)
		deps = append(deps, rawExtracted...)
	}

	// Deduplicate and sort. Also clean any version suffixes that may have
	// been captured (e.g. "cobra v1.1.0" → "cobra").
	seen := map[string]bool{}
	var out []string
	for _, d := range deps {
		d = strings.TrimSpace(d)
		// Strip trailing version suffixes like " v1.1.0" or " v1.14.0"
		d = stripVersionSuffix(d)
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// stripVersionSuffix removes a trailing " v<version>" from a technology name,
// if present. This handles cases where KnownTechnologiesIn or
// DetectTechnologies captured the version along with the token.
func stripVersionSuffix(s string) string {
	// Look for " v" followed by digits and dots (a version pattern)
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ' ' && i+1 < len(s) && s[i+1] == 'v' {
			// Check that what follows is a version pattern (digits and dots)
			j := i + 2
			hasDigit := false
			for ; j < len(s); j++ {
				if s[j] >= '0' && s[j] <= '9' {
					hasDigit = true
				} else if s[j] != '.' {
					break
				}
			}
			if hasDigit && j > i+2 {
				return s[:i]
			}
		}
	}
	return s
}

// inspectionTokens returns the dependency token vocabulary. It mirrors the
// inspector's depRules without importing the adapter (the adapter depends on
// inspect, not the other way around): the same tokens drive both decisions.
func inspectionTokens() []struct{ token string } {
	// Tokens extracted from the FS adapter vocabulary. Duplicates of the
	// last segment are collapsed by cleanToken.
	tokens := []string{
		"go.etcd.io/bbolt", "bbolt", "go.etcd.io/etcd",
		"sqlite", "go-sqlite3", "gorm.io", "sqlx", "pgx", "lib/pq", "database/sql",
		"sqlalchemy", "prisma", "typeorm", "diesel", "tokio-postgres",
		"mongo-driver", "mongodb", "mongoose", "pymongo",
		"redis", "ioredis", "memcached", "minio-go", "aws-sdk-go", "boto3",
		"golang-jwt", "jwt-go", "jsonwebtoken", "bcrypt", "argon2", "passport", "next-auth",
		"golang.org/x/oauth2", "oauth2", "openid", "keycloak", "casbin", "authzed",
		"gorilla/websocket", "nhooyr.io/websocket", "websocket", "socket.io",
		"kafka", "rabbitmq", "amqp", "nats", "sidekiq", "celery",
		"spf13/cobra", "urfave/cli", "cobra", "click", "commander", "typer",
		"gin-gonic/gin", "labstack/echo", "gofiber/fiber", "express", "fastify",
		"@nestjs/core", "actix-web", "axum", "fastapi", "flask", "django", "spring-boot",
		"react", "vue", "svelte", "solid-js", "preact", "@angular/core",
		"wailsapp/wails", "electron", "tauri",
		"pandas", "scikit-learn", "tensorflow", "torch", "polars", "dask",
		"go.opentelemetry.io/otel", "opentelemetry", "getsentry/sentry-go", "sentry",
		"datadog", "sirupsen/logrus", "uber-go/zap", "rs/zerolog", "charmbracelet/log",
		"@playwright/test", "playwright-go", "playwright", "cypress", "puppeteer", "testcafe",

		// Expanded vocabulary — technologies that may be declared in manifests
		// but not matched by depRules (bubbletea, bubbles, lipgloss, yaml.v3, etc.).
		// Includes both full module paths and bare basenames so that KnownTechnologiesIn
		// can match them when mentioned by name in decision Title/Content/Evidence.
		"github.com/charmbracelet/bubbletea",
		"github.com/charmbracelet/bubbles",
		"github.com/charmbracelet/lipgloss",
		"bubbletea",
		"bubbles",
		"lipgloss",
		"gopkg.in/yaml.v3",
		"modelcontextprotocol/go-sdk",
		"opencode",
	}
	out := make([]struct{ token string }, 0, len(tokens))
	for _, token := range tokens {
		out = append(out, struct{ token string }{token: token})
	}
	return out
}

func tokensOf(byToken map[string]string) []string {
	tokens := make([]string, 0, len(byToken))
	for token := range byToken {
		tokens = append(tokens, token)
	}
	return tokens
}

// cleanToken returns the basename of a module path: "go.etcd.io/bbolt" →
// "bbolt", "github.com/spf13/cobra" → "cobra", "@nestjs/core" → "core".
func cleanToken(dep string) string {
	dep = strings.TrimSpace(dep)
	if i := strings.LastIndex(dep, "/"); i >= 0 {
		dep = dep[i+1:]
	}
	return strings.TrimSpace(dep)
}

// depMatchesAny mirrors depMatches from the FS adapter: the token is matched
// on path-segment boundaries only.
func depMatchesAny(name string, tokens []string) bool {
	for _, token := range tokens {
		if name == token {
			return true
		}
		if strings.HasPrefix(name, token+"/") {
			return true
		}
		if strings.Contains(name, "/"+token+"/") {
			return true
		}
		if strings.HasSuffix(name, "/"+token) {
			return true
		}
	}
	return false
}

// TechnologiesFromInspection derives the technology identifiers from an
// Inspection: it takes the raw dependency tokens out of each signal's
// evidence ("go.mod: <module> <version") and cleans them. It also includes
// raw dependency names from inspection.Dependencies. It is the pure,
// deterministic bridge inspect → doccache.
func TechnologiesFromInspection(inspection *project.Inspection) []string {
	if inspection == nil {
		return nil
	}
	var deps []string
	for _, signal := range inspection.Signals {
		if idx := strings.Index(signal.Evidence, ":"); idx >= 0 {
			fields := strings.Fields(signal.Evidence[idx+1:])
			if len(fields) > 0 {
				deps = append(deps, fields[0])
			}
		}
	}
	// Include raw dependencies from the Dependencies field (new).
	deps = append(deps, inspection.Dependencies...)
	return DetectTechnologies(deps)
}

// KnownTechnologiesIn returns the known technology names mentioned in free
// text (a Planner query, a task title), sorted and deduplicated.
//
// Unlike DetectTechnologies it never falls back to a bare basename: only a
// token of the dependency vocabulary counts, matched on segment boundaries
// so "preact" never reads as "react" and "next-auth" never reads as "next".
// This is what lets the tiered retriever notice an uncached library in a
// question and go fetch its documentation.
func KnownTechnologiesIn(text string) []string {
	lower := strings.ToLower(text)
	if strings.TrimSpace(lower) == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, rule := range inspectionTokens() {
		if !containsToken(lower, rule.token) {
			continue
		}
		clean := cleanToken(rule.token)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	sort.Strings(out)
	return out
}

// containsToken reports whether token appears in lowerText on segment
// boundaries: the characters around the match must not be part of a token.
func containsToken(lowerText, token string) bool {
	token = strings.ToLower(token)
	from := 0
	for {
		idx := strings.Index(lowerText[from:], token)
		if idx < 0 {
			return false
		}
		start := from + idx
		end := start + len(token)
		beforeOK := start == 0 || !isTokenChar(lowerText[start-1])
		afterOK := end >= len(lowerText) || !isTokenChar(lowerText[end])
		if beforeOK && afterOK {
			return true
		}
		from = start + 1
	}
}

// isTokenChar reports whether b can be part of a dependency token.
func isTokenChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') ||
		b == '.' || b == '/' || b == '_' || b == '-' || b == '@'
}
