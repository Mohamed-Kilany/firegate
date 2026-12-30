package engine

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohamed-Kilany/firegate/internal/format"
	"github.com/Mohamed-Kilany/firegate/internal/stubapi"
)

func runExamples(t *testing.T, opts Options) *RunResult {
	t.Helper()
	srv := httptest.NewServer(stubapi.New().Handler())
	t.Cleanup(srv.Close)
	ws, issues := format.Load(filepath.Join("..", "..", "examples"))
	if format.HasErrors(issues) {
		t.Fatalf("examples invalid: %v", issues)
	}
	t.Setenv("TEST_EMAIL", "a@b.com")
	t.Setenv("TEST_PASSWORD", "hunter2secret")
	t.Setenv("CLIENT_ID", "cid")
	t.Setenv("CLIENT_SECRET", "clientsecret123")
	if opts.CLIVars == nil {
		opts.CLIVars = map[string]any{}
	}
	opts.CLIVars["baseUrl"] = srv.URL
	if opts.EnvName == "" {
		opts.EnvName = "local"
	}
	res, err := Run(ws, opts)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestExamplesAllPass(t *testing.T) {
	res := runExamples(t, Options{Seed: 42})
	if !res.Passed {
		for _, s := range res.Suites {
			for _, sc := range s.Scenarios {
				for _, st := range sc.Steps {
					if !st.Passed && !st.Skipped {
						t.Errorf("FAIL %s/%s/%s err=%q assertions=%+v", s.Name, sc.Name, st.Name, st.Error, st.Assertions)
					}
				}
			}
		}
		t.Fatalf("gate should pass: %+v", res.Summary)
	}
	if res.Summary.Suites != 11 || res.Summary.Failed != 0 {
		t.Fatalf("summary: %+v", res.Summary)
	}
}

func TestExamplesParallelAndTags(t *testing.T) {
	res := runExamples(t, Options{Seed: 7, Parallel: 4, Tags: []string{"smoke", "contract"}})
	if !res.Passed || res.Summary.Suites != 2 {
		t.Fatalf("tags/parallel: passed=%v summary=%+v", res.Passed, res.Summary)
	}
}

func TestSecretsMaskedInResult(t *testing.T) {
	res := runExamples(t, Options{Seed: 1, SuiteFile: "suites/03-auth-login.yaml"})
	for _, s := range res.Suites {
		for _, sc := range s.Scenarios {
			for _, st := range sc.Steps {
				blob := ""
				if st.Request != nil {
					blob += st.Request.Body + st.Request.URL
					for _, v := range st.Request.Headers {
						blob += v
					}
				}
				if strings.Contains(blob, "hunter2secret") || strings.Contains(blob, "stub-token-123") {
					t.Fatalf("secret leaked in step %s: %s", st.Name, blob)
				}
			}
		}
	}
}

func TestContractBreakFails(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "suites"), 0o755)
	os.MkdirAll(filepath.Join(dir, "schemas"), 0o755)
	os.WriteFile(filepath.Join(dir, "firegate.yaml"), []byte("version: 1\nname: T\nenvironments:\n  local: { baseUrl: http://x }\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "suites", "a.yaml"), []byte(`
version: 1
name: A
scenarios:
  - name: S
    steps:
      - name: wrong status and field
        request: { method: GET, url: "{{baseUrl}}/health" }
        expect:
          status: 201
          json:
            - { path: $.status, equals: down }
`), 0o644)
	ws, issues := format.Load(dir)
	if format.HasErrors(issues) {
		t.Fatal(issues)
	}
	srv := httptest.NewServer(stubapi.New().Handler())
	defer srv.Close()
	res, err := Run(ws, Options{EnvName: "local", CLIVars: map[string]any{"baseUrl": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed || res.Summary.Failed != 1 {
		t.Fatalf("expected failure: %+v", res.Summary)
	}
	st := res.Suites[0].Scenarios[0].Steps[0]
	failed := 0
	for _, a := range st.Assertions {
		if !a.Passed {
			failed++
			if a.Expected == "" || a.Actual == "" {
				t.Errorf("assertion lacks expected/actual: %+v", a)
			}
		}
	}
	if failed != 2 {
		t.Fatalf("expected 2 failed assertions, got %d (%+v)", failed, st.Assertions)
	}
}

func TestUnknownVariableIsError(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "suites"), 0o755)
	os.WriteFile(filepath.Join(dir, "firegate.yaml"), []byte("version: 1\nname: T\nenvironments:\n  local: { baseUrl: http://x }\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "suites", "a.yaml"), []byte(`
version: 1
name: A
scenarios:
  - name: S
    steps:
      - name: step
        request: { method: GET, url: "{{baseUrl}}/{{nope}}" }
`), 0o644)
	ws, _ := format.Load(dir)
	res, err := Run(ws, Options{EnvName: "local"})
	if err != nil {
		t.Fatal(err)
	}
	st := res.Suites[0].Scenarios[0].Steps[0]
	if st.Passed || !strings.Contains(st.Error, "unknown variable") {
		t.Fatalf("expected unknown variable error: %+v", st)
	}
}
