package vars

import (
	"strings"
	"testing"
)

func TestPrecedence(t *testing.T) {
	s := New(1, nil)
	s.Push(map[string]any{"x": "workspace"}, PrioWorkspace)
	s.Push(map[string]any{"x": "env"}, PrioEnv)
	s.Push(map[string]any{"x": "suite"}, PrioSuite)
	s.Push(map[string]any{"x": "scenario"}, PrioScenario)
	s.Push(map[string]any{"x": "extracted"}, PrioExtracted)
	v, _ := s.ResolveString("{{x}}")
	if v != "extracted" {
		t.Fatalf("got %v", v)
	}
	s.Push(map[string]any{"x": "cli"}, PrioCLI)
	v, _ = s.ResolveString("{{x}}")
	if v != "cli" {
		t.Fatalf("CLI should win, got %v", v)
	}
}

func TestTypedWholePlaceholder(t *testing.T) {
	s := New(1, nil)
	s.Push(map[string]any{"id": 42}, PrioScenario)
	v, err := s.ResolveString("{{id}}")
	if err != nil || v != 42 {
		t.Fatalf("typed: %v %v", v, err)
	}
	v, _ = s.ResolveString("/users/{{id}}")
	if v != "/users/42" {
		t.Fatalf("embedded: %v", v)
	}
}

func TestGeneratorsSeededAndMemoized(t *testing.T) {
	a := New(99, nil)
	b := New(99, nil)
	va, _ := a.ResolveString("{{random.email}}")
	vb, _ := b.ResolveString("{{random.email}}")
	if va != vb {
		t.Fatalf("seeded generators differ: %v vs %v", va, vb)
	}
	va2, _ := a.ResolveString("{{random.email}}")
	if va != va2 {
		t.Fatal("generator should be memoized per scope")
	}
	r, err := a.ResolveString("{{random.regex:[a-z]{3}-[0-9]{2}}}")
	if err != nil || len(r.(string)) != 6 {
		t.Fatalf("regex gen: %v %v", r, err)
	}
}

func TestEnvSecretMasking(t *testing.T) {
	t.Setenv("FG_TEST_SECRET", "supersecretvalue")
	s := New(1, nil)
	v, err := s.ResolveString("Bearer {{env.FG_TEST_SECRET}}")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(v.(string), "supersecretvalue") {
		t.Fatal("env not resolved")
	}
	if strings.Contains(s.Mask(v.(string)), "supersecretvalue") {
		t.Fatal("mask failed")
	}
	if _, err := s.ResolveString("{{env.FG_MISSING_XYZ}}"); err == nil {
		t.Fatal("missing env should error")
	}
}

func TestUnknownVariable(t *testing.T) {
	s := New(1, nil)
	if _, err := s.ResolveString("{{nope}}"); err == nil {
		t.Fatal("expected error")
	}
}
