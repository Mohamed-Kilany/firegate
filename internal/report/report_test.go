package report

import (
	"strings"
	"testing"

	"github.com/Mohamed-Kilany/firegate/internal/assert"
	"github.com/Mohamed-Kilany/firegate/internal/engine"
)

func sample() *engine.RunResult {
	return &engine.RunResult{
		Workspace: "Demo", Env: "local", Seed: 42, Passed: false,
		Summary: engine.Summary{Suites: 1, Scenarios: 1, Steps: 2, Passed: 1, Failed: 1},
		Suites: []engine.SuiteResult{{
			Name: "S", File: "suites/s.yaml", Passed: false,
			Scenarios: []engine.ScenarioResult{{
				Name: "sc", Passed: false,
				Steps: []engine.StepResult{
					{Name: "ok", Passed: true},
					{Name: "bad", Passed: false, Assertions: []assert.Result{
						{Description: "status", Passed: false, Expected: "200", Actual: "500"},
					}},
				},
			}},
		}},
	}
}

func TestJUnit(t *testing.T) {
	data, err := JUnit(sample())
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, want := range []string{`tests="2"`, `failures="1"`, "expected 200, actual 500"} {
		if !strings.Contains(s, want) {
			t.Errorf("junit missing %q:\n%s", want, s)
		}
	}
}

func TestHTMLAndJSON(t *testing.T) {
	if !strings.Contains(string(HTML(sample())), "FAILED") {
		t.Fatal("html should show FAILED")
	}
	data, err := JSON(sample())
	if err != nil || !strings.Contains(string(data), `"seed": 42`) {
		t.Fatalf("json: %v %s", err, data)
	}
}

func TestConsole(t *testing.T) {
	var b strings.Builder
	Console(&b, sample())
	if !strings.Contains(b.String(), "Gate FAILED: 1 passed, 1 failed") {
		t.Fatalf("console:\n%s", b.String())
	}
}
