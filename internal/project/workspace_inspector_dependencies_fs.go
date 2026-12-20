package project

import (
	"encoding/json"
	"sort"
	"strings"
)

// This file is the other half of workspace_inspector.go: it holds the
// dependency vocabulary of the inspector and the readers that extract a
// dependency list from a manifest. The reader walks the workspace and
// reports what it found; the vocabulary decides what a found dependency
// means.

// depRule maps a dependency to the signal its presence proves.
//
// The token is matched on path segment boundaries, never as a free
// substring: "next-auth" must not read as "next", and "socket.io" must not
// read as "io". The token is the name the dependency proves, and the signal
// is the fact the workspace now holds.
type depRule struct {
	token  string
	signal string
}

// depRules is the dependency vocabulary of the inspector.
var depRules = []depRule{
	// Persistence.
	{token: "go.etcd.io/bbolt", signal: "persistence.embedded"},
	{token: "bbolt", signal: "persistence.embedded"},
	{token: "go.etcd.io/etcd", signal: "persistence.embedded"},
	{token: "sqlite", signal: "persistence.relational"},
	{token: "go-sqlite3", signal: "persistence.relational"},
	{token: "gorm.io", signal: "persistence.relational"},
	{token: "sqlx", signal: "persistence.relational"},
	{token: "pgx", signal: "persistence.relational"},
	{token: "lib/pq", signal: "persistence.relational"},
	{token: "database/sql", signal: "persistence.relational"},
	{token: "sqlalchemy", signal: "persistence.relational"},
	{token: "prisma", signal: "persistence.relational"},
	{token: "typeorm", signal: "persistence.relational"},
	{token: "diesel", signal: "persistence.relational"},
	{token: "tokio-postgres", signal: "persistence.relational"},
	{token: "mongo-driver", signal: "persistence.document"},
	{token: "mongodb", signal: "persistence.document"},
	{token: "mongoose", signal: "persistence.document"},
	{token: "pymongo", signal: "persersistence.document"},
	{token: "redis", signal: "persistence.cache"},
	{token: "ioredis", signal: "persistence.cache"},
	{token: "memcached", signal: "persistence.cache"},
	{token: "minio-go", signal: "persistence.object"},
	{token: "aws-sdk-go", signal: "persistence.object"},
	{token: "boto3", signal: "persistence.object"},

	// Authentication and authorization.
	{token: "golang-jwt", signal: "auth.session"},
	{token: "jwt-go", signal: "auth.session"},
	{token: "jsonwebtoken", signal: "auth.session"},
	{token: "bcrypt", signal: "auth.session"},
	{token: "argon2", signal: "auth.session"},
	{token: "passport", signal: "auth.session"},
	{token: "next-auth", signal: "auth.session"},
	{token: "golang.org/x/oauth2", signal: "auth.oauth2"},
	{token: "oauth2", signal: "auth.oauth2"},
	{token: "openid", signal: "auth.oauth2"},
	{token: "keycloak", signal: "auth.oauth2"},
	{token: "casbin", signal: "auth.rbac"},
	{token: "authzed", signal: "auth.rbac"},

	// Concurrency.
	{token: "gorilla/websocket", signal: "concurrency.realtime"},
	{token: "nhooyr.io/websocket", signal: "concurrency.realtime"},
	{token: "websocket", signal: "concurrency.realtime"},
	{token: "socket.io", signal: "concurrency.realtime"},
	{token: "kafka", signal: "concurrency.queue"},
	{token: "rabbitmq", signal: "concurrency.queue"},
	{token: "amqp", signal: "concurrency.queue"},
	{token: "nats", signal: "concurrency.queue"},
	{token: "sidekiq", signal: "concurrency.queue"},
	{token: "celery", signal: "concurrency.queue"},

	// Entry points.
	{token: "spf13/cobra", signal: "entrypoint.cli"},
	{token: "urfave/cli", signal: "entrypoint.cli"},
	{token: "cobra", signal: "entrypoint.cli"},
	{token: "click", signal: "entrypoint.cli"},
	{token: "commander", signal: "entrypoint.cli"},
	{token: "typer", signal: "entrypoint.cli"},
	{token: "gin-gonic/gin", signal: "entrypoint.backend"},
	{token: "labstack/echo", signal: "entrypoint.backend"},
	{token: "gofiber/fiber", signal: "entrypoint.backend"},
	{token: "express", signal: "entrypoint.backend"},
	{token: "fastify", signal: "entrypoint.backend"},
	{token: "@nestjs/core", signal: "entrypoint.backend"},
	{token: "actix-web", signal: "entrypoint.backend"},
	{token: "axum", signal: "entrypoint.backend"},
	{token: "fastapi", signal: "entrypoint.backend"},
	{token: "flask", signal: "entrypoint.backend"},
	{token: "django", signal: "entrypoint.backend"},
	{token: "spring-boot", signal: "entrypoint.backend"},
	{token: "react", signal: "entrypoint.frontend"},
	{token: "vue", signal: "entrypoint.frontend"},
	{token: "svelte", signal: "entrypoint.frontend"},
	{token: "solid-js", signal: "entrypoint.frontend"},
	{token: "preact", signal: "entrypoint.frontend"},
	{token: "@angular/core", signal: "entrypoint.frontend"},
	{token: "wailsapp/wails", signal: "entrypoint.desktop"},
	{token: "electron", signal: "entrypoint.desktop"},
	{token: "tauri", signal: "entrypoint.desktop"},

	// Data and machine learning.
	{token: "pandas", signal: "entrypoint.data"},
	{token: "scikit-learn", signal: "entrypoint.data"},
	{token: "tensorflow", signal: "entrypoint.data"},
	{token: "torch", signal: "entrypoint.data"},
	{token: "polars", signal: "entrypoint.data"},
	{token: "dask", signal: "entrypoint.data"},

	// Observability.
	{token: "go.opentelemetry.io/otel", signal: "observability.otel"},
	{token: "opentelemetry", signal: "observability.otel"},
	{token: "getsentry/sentry-go", signal: "observability.tracking"},
	{token: "sentry", signal: "observability.tracking"},
	{token: "datadog", signal: "observability.tracking"},
	{token: "sirupsen/logrus", signal: "observability.logging"},
	{token: "uber-go/zap", signal: "observability.logging"},
	{token: "rs/zerolog", signal: "observability.logging"},
	{token: "charmbracelet/log", signal: "observability.logging"},

	// End to end testing.
	{token: "@playwright/test", signal: "test.e2e"},
	{token: "playwright-go", signal: "test.e2e"},
	{token: "playwright", signal: "test.e2e"},
	{token: "cypress", signal: "test.e2e"},
	{token: "puppeteer", signal: "test.e2e"},
	{token: "testcafe", signal: "test.e2e"},
}

// goImports returns the import paths declared by a Go source file.
//
// It reads the import declarations and nothing else. A quoted string that
// happens to look like an import path is not an import: the token table of
// this very file names a dozen import paths, and reading the file as text
// would report every one of them as a dependency of the project.
func goImports(content string) []string {
	out := []string{}
	inBlock := false
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if inBlock {
			if trimmed == ")" {
				inBlock = false
				continue
			}
			if path, ok := quotedPath(trimmed); ok {
				out = append(out, path)
			}
			continue
		}
		if strings.HasPrefix(trimmed, "import (") {
			inBlock = true
			continue
		}
		if strings.HasPrefix(trimmed, "import ") {
			if path, ok := quotedPath(strings.TrimSpace(strings.TrimPrefix(trimmed, "import "))); ok {
				out = append(out, path)
			}
		}
	}
	return out
}

// quotedPath returns the path of the first quoted string of a line.
func quotedPath(line string) (string, bool) {
	start := strings.Index(line, "\"")
	if start < 0 {
		return "", false
	}
	end := strings.Index(line[start+1:], "\"")
	if end < 0 {
		return "", false
	}
	return line[start+1 : start+1+end], true
}

// depMatches reports whether a dependency name carries the token on a path
// segment boundary.
func depMatches(name, token string) bool {
	if name == token {
		return true
	}
	if strings.HasPrefix(name, token+"/") {
		return true
	}
	if strings.Contains(name, "/"+token+"/") {
		return true
	}
	return strings.HasSuffix(name, "/"+token)
}

// goDep is a dependency of a go.mod file.
type goDep struct {
	name    string
	version string
}

// parseGoModDeps extracts the requirements of a go.mod file.
//
// An indirect requirement is skipped. It is a transitive dependency of
// something else, and it says nothing about what the project itself does:
// gorilla/websocket in the require block of a project that never opens a
// socket proves nothing about its concurrency.
func parseGoModDeps(content string) []goDep {
	out := []goDep{}
	inBlock := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.Contains(line, "// indirect") {
			continue
		}
		if strings.HasPrefix(line, "require (") {
			inBlock = true
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
			if fields := strings.Fields(line); len(fields) >= 1 {
				out = append(out, goDep{name: fields[0], version: dependencyVersion(fields)})
			}
			continue
		}
		if strings.HasPrefix(line, "require ") {
			if fields := strings.Fields(strings.TrimPrefix(line, "require ")); len(fields) >= 1 {
				out = append(out, goDep{name: fields[0], version: dependencyVersion(fields)})
			}
		}
	}
	return out
}

// dependencyVersion returns the version of a requirement, when the line
// carries one.
func dependencyVersion(fields []string) string {
	if len(fields) < 2 {
		return ""
	}
	if strings.HasPrefix(fields[1], "v") {
		return fields[1]
	}
	return ""
}

// parsePackageJSON extracts the dependencies of a package.json file,
// whether it declares a binary or a library entry point, and the scripts
// section (keyed by script name).
func parsePackageJSON(content []byte) (deps []string, hasBin, hasMain bool, scripts map[string]string) {
	var doc struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		Bin             json.RawMessage   `json:"bin"`
		Main            string            `json:"main"`
		Exports         json.RawMessage   `json:"exports"`
		Scripts         map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(content, &doc); err != nil {
		return nil, false, false, nil
	}
	names := []string{}
	for name := range doc.Dependencies {
		names = append(names, name)
	}
	for name := range doc.DevDependencies {
		names = append(names, name)
	}
	sort.Strings(names)
	hasBin = len(doc.Bin) > 0 && string(doc.Bin) != "null"
	hasMain = doc.Main != "" || len(doc.Exports) > 0
	return names, hasBin, hasMain, doc.Scripts
}

// parseCargoDeps extracts the dependencies of a Cargo.toml file.
func parseCargoDeps(content string) []string {
	out := []string{}
	inBlock := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inBlock = strings.HasPrefix(line, "[dependencies]") ||
				strings.HasPrefix(line, "[dev-dependencies]") ||
				strings.HasPrefix(line, "[build-dependencies]")
			continue
		}
		if !inBlock {
			continue
		}
		if index := strings.Index(line, "="); index > 0 {
			out = append(out, strings.TrimSpace(line[:index]))
		}
	}
	return out
}

// parseRequirements extracts the dependencies of a requirements.txt file.
func parseRequirements(content string) []string {
	out := []string{}
	separators := []string{"==", ">=", "<=", "~=", ">", "<", "[", ";", "@"}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		name := line
		cut := len(name)
		for _, sep := range separators {
			if index := strings.Index(name, sep); index > 0 && index < cut {
				cut = index
			}
		}
		out = append(out, strings.TrimSpace(name[:cut]))
	}
	return out
}
