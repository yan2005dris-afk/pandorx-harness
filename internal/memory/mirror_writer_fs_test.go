package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteMemories(t *testing.T) {
	dir := t.TempDir()
	writer := &MirrorWriterFS{}
	if err := writer.WriteMemories(dir, "# Project memory\n"); err != nil {
		t.Fatalf("WriteMemories: %v", err)
	}
	path := filepath.Join(dir, ".pandorx", "MEMORIES.md")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(content) != "# Project memory\n" {
		t.Fatalf("content = %q", content)
	}
	entries, err := filepath.Glob(filepath.Join(dir, ".pandorx", ".pandorx-mirror-*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary mirror files remain after atomic write: %v", entries)
	}
}

func TestWriteMemoriesRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "human-notes.md")
	if err := os.WriteFile(target, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	memoryDir := filepath.Join(dir, ".pandorx")
	if err := os.MkdirAll(memoryDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(memoryDir, "MEMORIES.md")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := (&MirrorWriterFS{}).WriteMemories(dir, "replace"); err == nil {
		t.Fatal("WriteMemories followed a symlink")
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "keep me" {
		t.Fatalf("symlink target changed: %q", content)
	}
}

func TestWriteAgentsBlockCreatesTheFile(t *testing.T) {
	dir := t.TempDir()
	writer := &MirrorWriterFS{}
	written, err := writer.WriteAgentsBlock(dir, "the profile")
	if err != nil {
		t.Fatalf("WriteAgentsBlock: %v", err)
	}
	if !written {
		t.Fatal("expected the file to be written")
	}
	content, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	text := string(content)
	if !strings.Contains(text, ManagedBlockStart) || !strings.Contains(text, ManagedBlockEnd) {
		t.Fatalf("the file has no managed block:\n%s", text)
	}
	if !strings.Contains(text, "the profile") {
		t.Fatalf("the block does not carry the content:\n%s", text)
	}
}

func TestWriteAgentsBlockReplacesTheManagedBlockAndKeepsTheRest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	original := "# My project\n\nkeep me\n\n" + ManagedBlockStart + "\nold profile\n" + ManagedBlockEnd + "\n\nkeep me too\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	writer := &MirrorWriterFS{}
	written, err := writer.WriteAgentsBlock(dir, "new profile")
	if err != nil {
		t.Fatalf("WriteAgentsBlock: %v", err)
	}
	if !written {
		t.Fatal("expected the file to be written")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	text := string(content)
	if !strings.Contains(text, "new profile") {
		t.Fatalf("the block was not replaced:\n%s", text)
	}
	if strings.Contains(text, "old profile") {
		t.Fatalf("the old content survived:\n%s", text)
	}
	if !strings.Contains(text, "keep me") || !strings.Contains(text, "keep me too") {
		t.Fatalf("the content outside the block was touched:\n%s", text)
	}
}

func TestWriteAgentsBlockRefusesAFileItDoesNotOwn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	original := "# My project\n\nthese instructions are mine\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	writer := &MirrorWriterFS{}
	written, err := writer.WriteAgentsBlock(dir, "the profile")
	if err != nil {
		t.Fatalf("WriteAgentsBlock: %v", err)
	}
	if written {
		t.Fatal("expected the file to be left untouched")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(content) != original {
		t.Fatalf("the file was modified:\n%s", content)
	}
}

func TestWriteMemoriesRequiresADirectory(t *testing.T) {
	writer := &MirrorWriterFS{}
	if err := writer.WriteMemories("", "x"); err == nil {
		t.Fatal("expected an empty directory to be rejected")
	}
	if _, err := writer.WriteAgentsBlock("", "x"); err == nil {
		t.Fatal("expected an empty directory to be rejected")
	}
}
