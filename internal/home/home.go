// Package home manages the per-machine ~/.firegate directory.
package home

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Dir returns ~/.firegate (or $FIREGATE_HOME), creating it if needed.
func Dir() (string, error) {
	if d := os.Getenv("FIREGATE_HOME"); d != "" {
		return d, os.MkdirAll(d, 0o700)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(home, ".firegate")
	return d, os.MkdirAll(d, 0o700)
}

type Session struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	Workspace string    `json:"workspace"`
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"startedAt"`
}

func NewToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func WriteSession(s Session) error {
	d, err := Dir()
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(filepath.Join(d, "session.json"), data, 0o600)
}

func ReadSession() (*Session, error) {
	d, err := Dir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(d, "session.json"))
	if err != nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func ClearSession() {
	if d, err := Dir(); err == nil {
		_ = os.Remove(filepath.Join(d, "session.json"))
	}
}

// SaveRun stores a run report JSON in ~/.firegate/runs/.
func SaveRun(id string, data []byte) error {
	d, err := Dir()
	if err != nil {
		return err
	}
	runs := filepath.Join(d, "runs")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(runs, id+".json"), data, 0o600)
}

func ListRuns() ([]string, error) {
	d, err := Dir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(d, "runs"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			ids = append(ids, e.Name()[:len(e.Name())-5])
		}
	}
	return ids, nil
}

func LoadRun(id string) ([]byte, error) {
	d, err := Dir()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(d, "runs", filepath.Base(id)+".json"))
}
