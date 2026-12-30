package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Mohamed-Kilany/firegate/internal/home"
)

func makeWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "firegate.yaml"), []byte("version: 1\nname: T\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDefaultWorkspacePrefersLastKnown(t *testing.T) {
	t.Setenv("FIREGATE_HOME", t.TempDir())
	last := makeWorkspace(t)
	cwd := makeWorkspace(t)
	t.Chdir(cwd)
	if err := home.RememberWorkspace(last); err != nil {
		t.Fatal(err)
	}
	got, err := defaultWorkspace()
	if err != nil || got != last {
		t.Fatalf("got %q, %v; want last known %q", got, err, last)
	}
}

func TestDefaultWorkspaceFallsBackToCwd(t *testing.T) {
	t.Setenv("FIREGATE_HOME", t.TempDir())
	cwd := makeWorkspace(t)
	sub := filepath.Join(cwd, "suites")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	got, err := defaultWorkspace()
	if err != nil || got != cwd {
		t.Fatalf("got %q, %v; want cwd workspace %q", got, err, cwd)
	}
}

func TestDefaultWorkspaceCreatesStarter(t *testing.T) {
	fgHome := t.TempDir()
	t.Setenv("FIREGATE_HOME", fgHome)
	t.Chdir(t.TempDir()) // not a workspace
	got, err := defaultWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(fgHome, "workspace")
	if got != want || !home.IsWorkspace(got) {
		t.Fatalf("got %q; want starter workspace %q", got, want)
	}
	// Second call reuses it instead of re-initialising.
	got2, err := defaultWorkspace()
	if err != nil || got2 != want {
		t.Fatalf("second call got %q, %v", got2, err)
	}
}

func TestDefaultWorkspaceIgnoresStaleLast(t *testing.T) {
	t.Setenv("FIREGATE_HOME", t.TempDir())
	stale := makeWorkspace(t)
	if err := home.RememberWorkspace(stale); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(stale, "firegate.yaml")); err != nil {
		t.Fatal(err)
	}
	cwd := makeWorkspace(t)
	t.Chdir(cwd)
	got, err := defaultWorkspace()
	if err != nil || got != cwd {
		t.Fatalf("got %q, %v; want cwd %q", got, err, cwd)
	}
}
