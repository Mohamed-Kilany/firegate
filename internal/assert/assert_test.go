package assert

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Mohamed-Kilany/firegate/internal/model"
	"github.com/Mohamed-Kilany/firegate/internal/vars"
)

func TestJSONPath(t *testing.T) {
	root := map[string]any{"data": map[string]any{"items": []any{
		map[string]any{"id": float64(1)}, map[string]any{"id": float64(2)},
	}}}
	got, err := Query(root, "$.data.items[*].id")
	if err != nil || len(got) != 2 {
		t.Fatalf("wildcard: %v %v", got, err)
	}
	got, _ = Query(root, "$.data.items|count")
	if len(got) != 1 || got[0] != 2 {
		t.Fatalf("count: %v", got)
	}
	got, _ = Query(root, "$.missing.deep")
	if len(got) != 0 {
		t.Fatalf("absent should be empty: %v", got)
	}
	if _, err := Query(root, "data.items"); err == nil {
		t.Fatal("path without $ should error")
	}
}

func TestCheckOperators(t *testing.T) {
	scope := vars.New(1, nil)
	resp := &Response{
		Status:   200,
		Header:   http.Header{"Content-Type": []string{"application/json"}},
		Body:     []byte(`{"id":5,"name":"Alice","tags":["a","b"],"score":9.5}`),
		JSON:     map[string]any{"id": float64(5), "name": "Alice", "tags": []any{"a", "b"}, "score": 9.5},
		Duration: 50 * time.Millisecond,
	}
	exp := &model.Expect{
		Status:        "2xx",
		MaxDurationMs: 1000,
		Headers:       []model.HeaderAssert{{Name: "Content-Type", Contains: "json"}},
		JSON: []model.JSONAssert{
			{Path: "$.id", Equals: 5},
			{Path: "$.name", Matches: "^Al"},
			{Path: "$.tags", Count: intPtr(2)},
			{Path: "$.tags", Contains: "b"},
			{Path: "$.score", GreaterThan: 9},
			{Path: "$.missing", Absent: true},
			{Path: "$.id", Type: "integer"},
		},
	}
	for _, r := range Check(exp, resp, scope, ".") {
		if !r.Passed {
			t.Errorf("should pass: %+v", r)
		}
	}
	exp.JSON[0].Equals = 6
	failed := 0
	for _, r := range Check(exp, resp, scope, ".") {
		if !r.Passed {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("expected exactly 1 failure, got %d", failed)
	}
}

func intPtr(n int) *int { return &n }

func TestSchemaStrict(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "schemas"), 0o755)
	os.WriteFile(filepath.Join(dir, "schemas", "u.json"), []byte(`{
		"$schema":"https://json-schema.org/draft/2020-12/schema",
		"type":"object","additionalProperties":false,"required":["id","email"],
		"properties":{"id":{"type":"integer"},"email":{"type":"string","format":"email"}}}`), 0o644)
	scope := vars.New(1, nil)
	good := &Response{Status: 200, JSON: map[string]any{"id": float64(1), "email": "a@b.com"}}
	for _, r := range Check(&model.Expect{Schema: "schemas/u.json"}, good, scope, dir) {
		if !r.Passed {
			t.Fatalf("good payload failed: %+v", r)
		}
	}
	bad := &Response{Status: 200, JSON: map[string]any{"id": "x", "email": "nope", "extra": true}}
	results := Check(&model.Expect{Schema: "schemas/u.json"}, bad, scope, dir)
	if len(results) < 2 {
		t.Fatalf("expected multiple violations, got %+v", results)
	}
	for _, r := range results {
		if r.Passed {
			t.Fatalf("bad payload passed: %+v", r)
		}
	}
}
