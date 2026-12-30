// Package format loads and validates FireGate workspaces.
package format

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Mohamed-Kilany/firegate/internal/model"
	"gopkg.in/yaml.v3"
)

type Issue struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
	Warning bool   `json:"warning,omitempty"`
}

func (i Issue) String() string {
	loc := i.File
	if i.Line > 0 {
		loc = fmt.Sprintf("%s:%d", i.File, i.Line)
	}
	kind := "error"
	if i.Warning {
		kind = "warning"
	}
	return fmt.Sprintf("%s: %s: %s", loc, kind, i.Message)
}

var placeholderRe = regexp.MustCompile(`\{\{\s*((?:[^{}]|\{[^{}]*\})+?)\s*\}\}`)

// FindWorkspaceRoot walks up from dir looking for firegate.yaml.
func FindWorkspaceRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, "firegate.yaml")); err == nil {
			return abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", fmt.Errorf("no firegate.yaml found in %s or any parent directory (run `firegate init` to create a workspace)", dir)
		}
		abs = parent
	}
}

// Load reads a workspace and all suites under suites/.
func Load(root string) (*model.Workspace, []Issue) {
	var issues []Issue
	ws := &model.Workspace{Dir: root}
	data, err := os.ReadFile(filepath.Join(root, "firegate.yaml"))
	if err != nil {
		return nil, []Issue{{File: "firegate.yaml", Message: err.Error()}}
	}
	if iss := decodeStrict(data, ws); iss != nil {
		issues = append(issues, Issue{File: "firegate.yaml", Line: iss.line, Message: iss.msg})
	}
	if ws.Version != 1 {
		issues = append(issues, Issue{File: "firegate.yaml", Message: fmt.Sprintf("version must be 1, got %d", ws.Version)})
	}
	if ws.Name == "" {
		issues = append(issues, Issue{File: "firegate.yaml", Message: "name is required"})
	}
	issues = append(issues, scanSecrets("firegate.yaml", data)...)

	suiteFiles, _ := filepath.Glob(filepath.Join(root, "suites", "*.yaml"))
	yml, _ := filepath.Glob(filepath.Join(root, "suites", "*.yml"))
	suiteFiles = append(suiteFiles, yml...)
	sort.Strings(suiteFiles)
	extra := map[string]bool{}
	for k := range ws.Variables {
		extra[k] = true
	}
	for _, env := range ws.Environments {
		for k := range env {
			extra[k] = true
		}
	}
	for _, f := range suiteFiles {
		rel, _ := filepath.Rel(root, f)
		suite, sIss := loadSuiteFile(root, rel, extra)
		issues = append(issues, sIss...)
		if suite != nil {
			ws.Suites = append(ws.Suites, suite)
		}
	}
	if len(suiteFiles) == 0 {
		issues = append(issues, Issue{File: "suites/", Message: "no suite files found (expected suites/*.yaml)", Warning: true})
	}
	return ws, issues
}

// LoadSuiteFile loads one suite file (rel path from workspace root).
func LoadSuiteFile(root, rel string) (*model.Suite, []Issue) {
	return loadSuiteFile(root, rel, nil)
}

func loadSuiteFile(root, rel string, extraKnown map[string]bool) (*model.Suite, []Issue) {
	var issues []Issue
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return nil, []Issue{{File: rel, Message: err.Error()}}
	}
	suite := &model.Suite{File: rel}
	if iss := decodeStrict(data, suite); iss != nil {
		issues = append(issues, Issue{File: rel, Line: iss.line, Message: iss.msg})
		return suite, issues
	}
	issues = append(issues, validateSuite(root, suite, data, extraKnown)...)
	return suite, issues
}

type decodeIssue struct {
	line int
	msg  string
}

func decodeStrict(data []byte, out any) *decodeIssue {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		msg := err.Error()
		line := 0
		// yaml errors look like "yaml: line 12: ..." or TypeError with lines.
		var ln int
		if _, e := fmt.Sscanf(extractLine(msg), "%d", &ln); e == nil {
			line = ln
		}
		msg = strings.TrimPrefix(msg, "yaml: ")
		msg = strings.ReplaceAll(msg, "\n", "; ")
		return &decodeIssue{line: line, msg: msg}
	}
	return nil
}

func extractLine(msg string) string {
	i := strings.Index(msg, "line ")
	if i < 0 {
		return ""
	}
	rest := msg[i+5:]
	end := strings.IndexAny(rest, ": ")
	if end < 0 {
		return rest
	}
	return rest[:end]
}

var validMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true}
var validAuth = map[string]bool{"bearer": true, "apiKey": true, "basic": true, "oauth2ClientCredentials": true}
var validTypes = map[string]bool{"string": true, "integer": true, "number": true, "boolean": true, "object": true, "array": true, "null": true}

// ValidateSuite checks one parsed suite. data is the raw file for line scans.
func ValidateSuite(root string, s *model.Suite, data []byte) []Issue {
	return validateSuite(root, s, data, nil)
}

func validateSuite(root string, s *model.Suite, data []byte, extraKnown map[string]bool) []Issue {
	var issues []Issue
	add := func(msg string) { issues = append(issues, Issue{File: s.File, Message: msg}) }
	if s.Version != 1 {
		add(fmt.Sprintf("version must be 1, got %d", s.Version))
	}
	if s.Name == "" {
		add("suite name is required")
	}
	issues = append(issues, scanSecrets(s.File, data)...)

	known := map[string]bool{}
	for k := range extraKnown {
		known[k] = true
	}
	for k := range s.Variables {
		known[k] = true
	}
	// setup extracts are available to scenarios
	for _, sc := range s.Setup {
		for _, st := range sc.Steps {
			for k := range st.Extract {
				known[k] = true
			}
		}
	}

	seenScenario := map[string]bool{}
	all := append(append(append([]model.Scenario{}, s.Setup...), s.Scenarios...), s.Teardown...)
	for _, sc := range all {
		if sc.Name == "" {
			add("scenario name is required")
		}
		if seenScenario[sc.Name] && sc.Name != "" {
			// data-driven / setup may repeat names intentionally only across sections; warn
			issues = append(issues, Issue{File: s.File, Message: fmt.Sprintf("duplicate scenario name %q", sc.Name), Warning: true})
		}
		seenScenario[sc.Name] = true
		if len(sc.Steps) == 0 {
			add(fmt.Sprintf("scenario %q has no steps", sc.Name))
		}
		if sc.Data != nil && sc.Data.File != "" {
			if _, err := os.Stat(filepath.Join(root, sc.Data.File)); err != nil {
				add(fmt.Sprintf("scenario %q: data file %q not found", sc.Name, sc.Data.File))
			}
		}
		scKnown := map[string]bool{}
		for k := range known {
			scKnown[k] = true
		}
		for k := range sc.Variables {
			scKnown[k] = true
		}
		if sc.Data != nil && sc.Data.File != "" {
			for _, col := range dataColumns(root, sc.Data.File) {
				scKnown[col] = true
			}
		}
		for _, row := range dataRowsInline(sc) {
			for k := range row {
				scKnown[k] = true
			}
		}
		for _, st := range sc.Steps {
			issues = append(issues, validateStep(root, s.File, sc.Name, st, scKnown)...)
			for k := range st.Extract {
				scKnown[k] = true
			}
		}
	}
	return issues
}

func dataRowsInline(sc model.Scenario) []map[string]any {
	if sc.Data == nil {
		return nil
	}
	return sc.Data.Rows
}

func validateStep(root, file, scenario string, st model.Step, known map[string]bool) []Issue {
	var issues []Issue
	add := func(msg string) {
		issues = append(issues, Issue{File: file, Message: fmt.Sprintf("scenario %q step %q: %s", scenario, st.Name, msg)})
	}
	if st.Name == "" {
		add("step name is required")
	}
	m := strings.ToUpper(st.Request.Method)
	if !validMethods[m] {
		add(fmt.Sprintf("invalid or missing request method %q", st.Request.Method))
	}
	if st.Request.URL == "" {
		add("request url is required")
	}
	bodies := 0
	if st.Request.Body != nil {
		bodies++
	}
	if st.Request.BodyForm != nil {
		bodies++
	}
	if st.Request.BodyMultipart != nil {
		bodies++
	}
	if st.Request.BodyRaw != nil {
		bodies++
	}
	if st.Request.BodyFile != "" {
		bodies++
		if _, err := os.Stat(filepath.Join(root, st.Request.BodyFile)); err != nil {
			add(fmt.Sprintf("bodyFile %q not found", st.Request.BodyFile))
		}
	}
	if bodies > 1 {
		add("only one body kind per step (body/bodyForm/bodyMultipart/bodyRaw/bodyFile)")
	}
	if st.Request.BodyMultipart != nil {
		for field, p := range st.Request.BodyMultipart.Files {
			// paths may contain placeholders; only check literal paths
			if !strings.Contains(p, "{{") {
				if _, err := os.Stat(filepath.Join(root, p)); err != nil {
					add(fmt.Sprintf("multipart file %q (field %q) not found", p, field))
				}
			}
		}
	}
	if st.Request.Auth != nil && !validAuth[st.Request.Auth.Type] {
		add(fmt.Sprintf("unknown auth type %q (bearer|apiKey|basic|oauth2ClientCredentials)", st.Request.Auth.Type))
	}
	if st.Expect != nil {
		if st.Expect.Schema != "" {
			if _, err := os.Stat(filepath.Join(root, st.Expect.Schema)); err != nil {
				add(fmt.Sprintf("schema file %q not found", st.Expect.Schema))
			}
		}
		for _, a := range st.Expect.JSON {
			issues = append(issues, validateAssert(file, scenario, st.Name, a)...)
		}
	}
	if st.Retry != nil && st.Retry.Attempts < 1 {
		add("retry.attempts must be >= 1")
	}
	if st.Poll != nil && (st.Poll.TimeoutMs <= 0 || st.Poll.IntervalMs <= 0) {
		add("poll.timeoutMs and poll.intervalMs must be > 0")
	}
	if st.Paginate != nil && (st.Paginate.NextPath == "" || st.Paginate.ItemsPath == "") {
		add("paginate requires nextPath and itemsPath")
	}
	for name, path := range st.Extract {
		if name == "" || path == "" {
			add("extract entries need a name and a path")
		}
	}
	// Placeholder warnings: names not defined in any visible scope may
	// still come from workspace/environment/CLI vars, so warn, not error.
	for _, name := range placeholdersInStep(st) {
		base := strings.SplitN(name, ".", 2)[0]
		base = strings.SplitN(base, ":", 2)[0]
		if known[name] || known[base] || isBuiltin(name) {
			continue
		}
		issues = append(issues, Issue{File: file, Warning: true,
			Message: fmt.Sprintf("scenario %q step %q: variable {{%s}} is not defined in suite/scenario/data/extract scope (must come from workspace, environment, or --var)", scenario, st.Name, name)})
	}
	return issues
}

func validateAssert(file, scenario, step string, a model.JSONAssert) []Issue {
	var issues []Issue
	add := func(msg string) {
		issues = append(issues, Issue{File: file, Message: fmt.Sprintf("scenario %q step %q assertion %q: %s", scenario, step, a.Path, msg)})
	}
	if a.Path == "" {
		add("path is required")
	}
	if a.Type != "" && !validTypes[a.Type] {
		add(fmt.Sprintf("unknown type %q", a.Type))
	}
	if a.Matches != "" {
		if _, err := regexp.Compile(a.Matches); err != nil {
			add(fmt.Sprintf("invalid regex: %v", err))
		}
	}
	if a.Each != nil {
		issues = append(issues, validateAssert(file, scenario, step, *a.Each)...)
	}
	return issues
}

func isBuiltin(name string) bool {
	for _, p := range []string{"env.", "random.", "now", "timestamp", "uuid", "baseUrl"} {
		if name == p || strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func placeholdersInStep(st model.Step) []string {
	var out []string
	seen := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case string:
			for _, m := range placeholderRe.FindAllStringSubmatch(t, -1) {
				n := strings.TrimSpace(m[1])
				if !seen[n] {
					seen[n] = true
					out = append(out, n)
				}
			}
		case map[string]any:
			for _, x := range t {
				walk(x)
			}
		case []any:
			for _, x := range t {
				walk(x)
			}
		}
	}
	walk(st.Request.URL)
	for _, v := range st.Request.Headers {
		walk(v)
	}
	walk(st.Request.Query)
	walk(st.Request.Body)
	walk(st.Request.BodyForm)
	if st.Request.BodyRaw != nil {
		walk(*st.Request.BodyRaw)
	}
	sort.Strings(out)
	return out
}

var secretLineRe = regexp.MustCompile(`(?i)(authorization|x-api-key|api[-_]?key|password|client[-_]?secret|secret)\s*:\s*(.+)$`)

// scanSecrets warns on literal secret-looking values (not placeholders).
func scanSecrets(file string, data []byte) []Issue {
	var issues []Issue
	for i, line := range strings.Split(string(data), "\n") {
		m := secretLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		val := strings.Trim(strings.TrimSpace(m[2]), `"'},`)
		if val == "" || strings.Contains(val, "{{") || strings.HasPrefix(val, "{") {
			continue
		}
		// "Bearer {{token}}" handled above; literal bearer token:
		issues = append(issues, Issue{File: file, Line: i + 1, Warning: true,
			Message: fmt.Sprintf("possible literal secret in %q — use {{env.NAME}} instead of committing secrets", m[1])})
	}
	return issues
}

func dataColumns(root, file string) []string {
	data, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		return nil
	}
	if strings.HasSuffix(file, ".csv") {
		first := strings.SplitN(string(data), "\n", 2)[0]
		parts := strings.Split(strings.TrimSpace(first), ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts
	}
	return nil
}

// HasErrors reports whether any issue is an error (not warning).
func HasErrors(issues []Issue) bool {
	for _, i := range issues {
		if !i.Warning {
			return true
		}
	}
	return false
}
