package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestPropertiesCmd_PassesAndOutputsStructuredJSON(t *testing.T) {
	cmd := newRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{
		"test", "properties", "../../internal/testutil/pbt/...",
		"--iterations=25",
		"--seed=424242",
		"--json",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected pandorx test properties to succeed, got: %v\noutput: %s", err, buf.String())
	}

	var res TestResult
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatalf("expected valid JSON output, got error: %v\nraw: %s", err, buf.String())
	}

	if res.Status != "PASS" {
		t.Errorf("expected Status PASS, got %q", res.Status)
	}
	if res.Iterations != 25 {
		t.Errorf("expected Iterations 25, got %d", res.Iterations)
	}
	if res.Seed != 424242 {
		t.Errorf("expected Seed 424242, got %d", res.Seed)
	}
}

func TestPropertiesCmd_FiltersNonRapidPackagesGracefully(t *testing.T) {
	cmd := newRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	// internal/shared/... has tests that do not import pgregory.net/rapid (most
	// packages) next to ones that do (e.g. shared/platform/distill), plus we
	// pass a pattern: only the rapid packages must be selected.
	cmd.SetArgs([]string{
		"test", "properties", "../../internal/shared/...",
		"--iterations=10",
		"--seed=99",
		"--json",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected pandorx test properties on wildcard pattern to succeed without flag error, got: %v\noutput: %s", err, buf.String())
	}

	var res TestResult
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatalf("expected valid JSON output, got: %v\nraw: %s", err, buf.String())
	}
	if res.Status != "PASS" {
		t.Errorf("expected Status PASS, got %q (%s)", res.Status, res.Output)
	}
	if !strings.Contains(strings.Join(res.Packages, ","), "internal/shared/platform/distill") {
		t.Errorf("expected Packages to include internal/shared/platform/distill, got %v", res.Packages)
	}
}
