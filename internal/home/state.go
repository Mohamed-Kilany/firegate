package home

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// State is the small persisted UI state in ~/.firegate/state.json.
// It lets a bare `firegate` (double-clicked exe) reopen the workspace
// the user last worked in.
type State struct {
	LastWorkspace string `json:"lastWorkspace,omitempty"`
}

func statePath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "state.json"), nil
}

// LoadState reads state.json; a missing or corrupt file yields empty state.
func LoadState() State {
	p, err := statePath()
	if err != nil {
		return State{}
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return State{}
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}
	}
	return s
}

// RememberWorkspace records root as the latest known workspace.
func RememberWorkspace(root string) error {
	if root == "" {
		return nil
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	s := LoadState()
	s.LastWorkspace = abs
	p, err := statePath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

// LastWorkspace returns the remembered workspace if it still looks like
// one (directory containing firegate.yaml), else "".
func LastWorkspace() string {
	root := LoadState().LastWorkspace
	if root == "" || !IsWorkspace(root) {
		return ""
	}
	return root
}

// IsWorkspace reports whether dir contains a firegate.yaml.
func IsWorkspace(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "firegate.yaml"))
	return err == nil && !info.IsDir()
}
