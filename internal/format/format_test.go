package format

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeWS(t *testing.T, suite string) string {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "suites"), 0o755)
	os.WriteFile(filepath.Join(dir, "firegate.yaml"), []byte("version: 1\nname: T\nenvironments:\n  local: { baseUrl: http://x }\n"), 0o644)
	if suite != "" {
		os.WriteFile(filepath.Join(dir, "suites", "a.yaml"), []byte(suite), 0o644)
	}
	return dir
}

const goodSuite = `version: 1
name: A
scenarios:
  - name: S
    steps:
      - name: step
        request: { method: GET, url: "{{baseUrl}}/health" }
        expect: { status: 200 }
`

func TestLoadGood(t *testing.T) {
	ws, issues := Load(writeWS(t, goodSuite))
	if HasErrors(issues) {
		t.Fatalf("unexpected errors: %v", issues)
	}
	if len(ws.Suites) != 1 || ws.Suites[0].Scenarios[0].Steps[0].Request.Method != "GET" {
		t.Fatalf("bad parse: %+v", ws.Suites)
	}
}

func TestUnknownKeyFailsWithLine(t *testing.T) {
	_, issues := Load(writeWS(t, "version: 1\nname: A\nbogusKey: 1\nscenarios: []\n"))
	if !HasErrors(issues) {
		t.Fatal("expected error for unknown key")
	}
	found := false
	for _, i := range issues {
		if strings.Contains(i.Message, "bogusKey") {
			found = true
		}
	}
	if !found {
		t.Fatalf("error should name the key: %v", issues)
	}
}

func TestBadMethodAndMissingSchema(t *testing.T) {
	suite := `version: 1
name: A
scenarios:
  - name: S
    steps:
      - name: step
        request: { method: FETCH, url: "{{baseUrl}}/x" }
        expect: { status: 200, schema: schemas/nope.json }
`
	_, issues := Load(writeWS(t, suite))
	joined := ""
	for _, i := range issues {
		joined += i.String() + "\n"
	}
	if !strings.Contains(joined, "FETCH") || !strings.Contains(joined, "nope.json") {
		t.Fatalf("expected method+schema errors, got:\n%s", joined)
	}
}

func TestLiteralSecretWarns(t *testing.T) {
	suite := `version: 1
name: A
scenarios:
  - name: S
    steps:
      - name: step
        request:
          method: GET
          url: "{{baseUrl}}/x"
          headers: { Authorization: "Bearer abc123literal" }
`
	_, issues := Load(writeWS(t, suite))
	found := false
	for _, i := range issues {
		if i.Warning && strings.Contains(i.Message, "literal secret") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected secret warning: %v", issues)
	}
}

func TestEnvPlaceholderNoSecretWarning(t *testing.T) {
	suite := strings.Replace(goodSuite, `url: "{{baseUrl}}/health"`,
		"url: \"{{baseUrl}}/health\"\n          headers: { Authorization: \"Bearer {{env.TOKEN}}\" }", 1)
	_, issues := Load(writeWS(t, suite))
	for _, i := range issues {
		if strings.Contains(i.Message, "literal secret") {
			t.Fatalf("false secret warning: %v", i)
		}
	}
}

func TestInitAndValidate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	if err := Init(dir, "Demo"); err != nil {
		t.Fatal(err)
	}
	if err := Init(dir, "Demo"); err == nil {
		t.Fatal("second init should refuse to overwrite")
	}
	ws, issues := Load(dir)
	if HasErrors(issues) || len(ws.Suites) != 1 {
		t.Fatalf("init workspace should validate: %v", issues)
	}
}

func TestFindWorkspaceRoot(t *testing.T) {
	dir := writeWS(t, goodSuite)
	sub := filepath.Join(dir, "suites")
	root, err := FindWorkspaceRoot(sub)
	if err != nil || root != dir {
		t.Fatalf("root=%q err=%v", root, err)
	}
}
