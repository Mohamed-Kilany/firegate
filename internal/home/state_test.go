package home

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRememberAndLastWorkspace(t *testing.T) {
	t.Setenv("FIREGATE_HOME", t.TempDir())
	if got := LastWorkspace(); got != "" {
		t.Fatalf("empty state: got %q", got)
	}
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "firegate.yaml"), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RememberWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	if got := LastWorkspace(); got != ws {
		t.Fatalf("got %q want %q", got, ws)
	}
	// Workspace deleted since: no longer offered.
	if err := os.Remove(filepath.Join(ws, "firegate.yaml")); err != nil {
		t.Fatal(err)
	}
	if got := LastWorkspace(); got != "" {
		t.Fatalf("stale workspace: got %q", got)
	}
}

func TestLoadStateCorrupt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FIREGATE_HOME", dir)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LastWorkspace(); got != "" {
		t.Fatalf("corrupt state: got %q", got)
	}
}
