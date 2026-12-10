package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestMemoryRememberHelpAndDirectFlags(t *testing.T) {
	t.Run("memory remember --help documents JSON schema, flags, and PANDORX_HOME", func(t *testing.T) {
		cmd := projectMemoryRecordCommandWithTTY("remember", "Store project memory", func(io.Reader, io.Writer) bool { return false })
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{"--help"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("execute --help: %v", err)
		}
		help := out.String()
		for _, want := range []string{"category", "title", "content", "source_url", "provenance", "--from-json -", "PANDORX_HOME", "--category"} {
			if !strings.Contains(help, want) {
				t.Errorf("memory remember --help missing %q", want)
			}
		}
	})

	t.Run("knowledge remember --help documents JSON schema and example", func(t *testing.T) {
		cmd := knowledgeRememberCommand("remember", "Store shared technical knowledge")
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{"--help"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("execute --help: %v", err)
		}
		help := out.String()
		for _, want := range []string{"category", "title", "content", "source_url", "technology", "--from-json -", "PANDORX_HOME"} {
			if !strings.Contains(help, want) {
				t.Errorf("knowledge remember --help missing %q", want)
			}
		}
	})

	t.Run("memory remember works with direct flags without stdin JSON", func(t *testing.T) {
		t.Setenv("PANDORX_HOME", t.TempDir())
		ws := t.TempDir()

		cmd := projectMemoryRecordCommandWithTTY("remember", "Store project memory", func(io.Reader, io.Writer) bool { return false })
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{
			"--workspace", ws,
			"--category", "decision",
			"--title", "Use pure-Go SQLite",
			"--content", "Build with CGO_ENABLED=0",
			"--source-url", "AGENTS.md",
		})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("execute with direct flags: %v", err)
		}
		if !strings.Contains(out.String(), `"stored": true`) || !strings.Contains(out.String(), `"use-pure-go-sqlite"`) {
			t.Fatalf("expected stored record in JSON output, got: %s", out.String())
		}
	})

	t.Run("memory remember rejects mixing --from-json and direct flags", func(t *testing.T) {
		cmd := projectMemoryRecordCommandWithTTY("remember", "Store project memory", func(io.Reader, io.Writer) bool { return false })
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{"--from-json", "in.json", "--category", "decision"})
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "cannot combine --from-json") {
			t.Fatalf("expected conflict error, got: %v", err)
		}
	})
}

func TestWrapStorageAccessError(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantHint bool
	}{
		{name: "permission denied", err: errors.New("open /home/u/.pandorx/projects/p/pandorx.db: permission denied"), wantHint: true},
		{name: "read-only fs", err: errors.New("mkdir /home/u/.pandorx: read-only file system"), wantHint: true},
		{name: "sqlite unable to open", err: errors.New("sqlite: unable to open database file"), wantHint: true},
		{name: "unrelated error", err: errors.New("invalid JSON payload"), wantHint: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := wrapStorageAccessError("/home/u/.pandorx/projects/p/pandorx.db", tc.err)
			hasHint := strings.Contains(got.Error(), "PANDORX_HOME")
			if hasHint != tc.wantHint {
				t.Fatalf("wantHint=%v, got=%q", tc.wantHint, got.Error())
			}
		})
	}
}
