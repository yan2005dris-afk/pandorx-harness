package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func runNativeOverflow(t *testing.T, args ...string) (map[string]any, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := newNativeOverflowCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		return nil, err
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	return got, nil
}

func TestNativeOverflowCommand(t *testing.T) {
	ws := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(ws); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	if got, err := runNativeOverflow(t, "status"); err != nil || got["allowed"] != false {
		t.Fatalf("initial status = %v, %v", got, err)
	}
	if _, err := runNativeOverflow(t, "allow"); err == nil {
		t.Fatal("allow without --reason must fail")
	}
	if got, err := runNativeOverflow(t, "allow", "--reason", "5 externas ocupadas"); err != nil || got["allowed"] != true {
		t.Fatalf("allow = %v, %v", got, err)
	}
	if got, _ := runNativeOverflow(t, "status"); got["allowed"] != true || got["reason"] != "5 externas ocupadas" {
		t.Fatalf("status after allow = %v", got)
	}
	if got, err := runNativeOverflow(t, "revoke", "--reason", "ya no"); err != nil || got["allowed"] != false {
		t.Fatalf("revoke = %v, %v", got, err)
	}
}
