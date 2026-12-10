package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheDelegationCommandsAuthorizeAndRefuse(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := t.TempDir()
	t.Chdir(work)

	out, err := executeCapability(t, "delegation", "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out, `"allowed": false`) {
		t.Errorf("the delegation is authorized without any decision: %s", out)
	}

	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the machine trusts it"); err != nil {
		t.Fatalf("allow: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".pandorx", "delegation.json")); err != nil {
		t.Fatalf("the machine policy was not written: %v", err)
	}

	out, err = executeCapability(t, "delegation", "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out, `"allowed": true`) {
		t.Errorf("the machine decision did not authorize the delegation: %s", out)
	}
	if !strings.Contains(out, `"scope": "global"`) {
		t.Errorf("the decision does not name the machine scope: %s", out)
	}

	// A refusal of the project wins over the allowance of the machine.
	if _, err := executeCapability(t, "delegation", "deny", "--reason", "not in this project"); err != nil {
		t.Fatalf("deny: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, ".pandorx", "delegation.json")); err != nil {
		t.Fatalf("the project policy was not written: %v", err)
	}

	out, err = executeCapability(t, "delegation", "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out, `"allowed": false`) {
		t.Errorf("the refusal of the project did not deny the delegation: %s", out)
	}
	if !strings.Contains(out, `"scope": "project"`) {
		t.Errorf("the decision does not name the project scope: %s", out)
	}
	if !strings.Contains(out, "not in this project") {
		t.Errorf("the decision does not carry the reason: %s", out)
	}
}
