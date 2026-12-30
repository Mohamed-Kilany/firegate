// Package engine executes suites against real APIs.
package engine

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mohamed-Kilany/firegate/internal/assert"
	"github.com/Mohamed-Kilany/firegate/internal/model"
	"github.com/Mohamed-Kilany/firegate/internal/vars"
	"gopkg.in/yaml.v3"
)

type Options struct {
	EnvName     string
	CLIVars     map[string]any
	Tags        []string
	Seed        int64
	Parallel    int
	FailFast    bool
	SuiteFile   string // only this suite file (relative)
	Scenario    string // only scenario with this name
	StepName    string // only step with this name (within scenario)
	OnStep      func(StepResult)
	HTTPTimeout time.Duration
}

type RunResult struct {
	ID         string        `json:"id"`
	Workspace  string        `json:"workspace"`
	Env        string        `json:"env,omitempty"`
	Seed       int64         `json:"seed"`
	StartedAt  time.Time     `json:"startedAt"`
	DurationMs int64         `json:"durationMs"`
	Passed     bool          `json:"passed"`
	Suites     []SuiteResult `json:"suites"`
	Summary    Summary       `json:"summary"`
}

type Summary struct {
	Suites    int `json:"suites"`
	Scenarios int `json:"scenarios"`
	Steps     int `json:"steps"`
	Passed    int `json:"passed"`
	Failed    int `json:"failed"`
	Skipped   int `json:"skipped"`
}

type SuiteResult struct {
	Name      string           `json:"name"`
	File      string           `json:"file"`
	Passed    bool             `json:"passed"`
	Scenarios []ScenarioResult `json:"scenarios"`
}

type ScenarioResult struct {
	Name       string       `json:"name"`
	Tags       []string     `json:"tags,omitempty"`
	Passed     bool         `json:"passed"`
	Skipped    bool         `json:"skipped,omitempty"`
	DurationMs int64        `json:"durationMs"`
	Steps      []StepResult `json:"steps"`
}

type StepResult struct {
	Name       string          `json:"name"`
	Suite      string          `json:"suite,omitempty"`
	Scenario   string          `json:"scenario,omitempty"`
	Passed     bool            `json:"passed"`
	Skipped    bool            `json:"skipped,omitempty"`
	Attempts   int             `json:"attempts,omitempty"`
	DurationMs int64           `json:"durationMs"`
	Request    *RequestEcho    `json:"request,omitempty"`
	Response   *ResponseEcho   `json:"response,omitempty"`
	Assertions []assert.Result `json:"assertions,omitempty"`
	Extracted  map[string]any  `json:"extracted,omitempty"`
	Error      string          `json:"error,omitempty"`
}

type RequestEcho struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

type ResponseEcho struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

type runner struct {
	ws       *model.Workspace
	opts     Options
	dotenv   map[string]string
	oauthMu  sync.Mutex
	sharedMu sync.Mutex
	oauthTok map[string]string
}

// Run executes the workspace (or filtered subset) and returns the result.
func Run(ws *model.Workspace, opts Options) (*RunResult, error) {
	if opts.Parallel < 1 {
		opts.Parallel = 1
	}
	r := &runner{ws: ws, opts: opts, dotenv: vars.LoadDotEnv(filepath.Join(ws.Dir, ".env")), oauthTok: map[string]string{}}
	envVars, err := r.envVars()
	if err != nil {
		return nil, err
	}
	start := time.Now()
	result := &RunResult{
		ID:        start.UTC().Format("20060102-150405") + "-" + strconv.FormatInt(start.UnixNano()%100000, 10),
		Workspace: ws.Name,
		Env:       opts.EnvName,
		StartedAt: start,
		Passed:    true,
	}
	baseScope := vars.New(opts.Seed, r.dotenv)
	result.Seed = baseScope.Seed()
	// precedence layers, highest first: CLI, (extracted/scenario/suite pushed later), env, workspace
	baseScope.Push(ws.Variables, vars.PrioWorkspace)
	baseScope.Push(envVars, vars.PrioEnv)
	baseScope.Push(opts.CLIVars, vars.PrioCLI)

	var suites []*model.Suite
	for _, s := range ws.Suites {
		if opts.SuiteFile != "" && s.File != opts.SuiteFile {
			continue
		}
		if len(opts.Tags) > 0 && !suiteHasAnyTag(s, opts.Tags) {
			continue
		}
		suites = append(suites, s)
	}

	type suiteOutcome struct {
		idx int
		res SuiteResult
	}
	outcomes := make([]SuiteResult, len(suites))
	if opts.Parallel > 1 && len(suites) > 1 {
		sem := make(chan struct{}, opts.Parallel)
		var wg sync.WaitGroup
		for i, s := range suites {
			wg.Add(1)
			go func(i int, s *model.Suite) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				outcomes[i] = r.runSuite(s, baseScope.Clone())
			}(i, s)
		}
		wg.Wait()
	} else {
		for i, s := range suites {
			outcomes[i] = r.runSuite(s, baseScope.Clone())
			if opts.FailFast && !outcomes[i].Passed {
				outcomes = outcomes[:i+1]
				break
			}
		}
	}
	result.Suites = outcomes
	for _, s := range outcomes {
		result.Summary.Suites++
		if !s.Passed {
			result.Passed = false
		}
		for _, sc := range s.Scenarios {
			result.Summary.Scenarios++
			for _, st := range sc.Steps {
				result.Summary.Steps++
				switch {
				case st.Skipped:
					result.Summary.Skipped++
				case st.Passed:
					result.Summary.Passed++
				default:
					result.Summary.Failed++
				}
			}
		}
	}
	result.DurationMs = time.Since(start).Milliseconds()
	return result, nil
}

func (r *runner) envVars() (map[string]any, error) {
	if r.opts.EnvName == "" {
		if len(r.ws.Environments) == 1 {
			for name, env := range r.ws.Environments {
				r.opts.EnvName = name
				return env, nil
			}
		}
		if len(r.ws.Environments) > 0 {
			// default to "local" if present
			if env, ok := r.ws.Environments["local"]; ok {
				r.opts.EnvName = "local"
				return env, nil
			}
			names := make([]string, 0, len(r.ws.Environments))
			for n := range r.ws.Environments {
				names = append(names, n)
			}
			sort.Strings(names)
			return nil, fmt.Errorf("multiple environments defined (%s); choose one with --env", strings.Join(names, ", "))
		}
		return map[string]any{}, nil
	}
	env, ok := r.ws.Environments[r.opts.EnvName]
	if !ok {
		names := make([]string, 0, len(r.ws.Environments))
		for n := range r.ws.Environments {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("environment %q not defined (available: %s)", r.opts.EnvName, strings.Join(names, ", "))
	}
	return env, nil
}

func suiteHasAnyTag(s *model.Suite, tags []string) bool {
	for _, t := range s.Tags {
		for _, want := range tags {
			if t == want {
				return true
			}
		}
	}
	for _, sc := range s.Scenarios {
		for _, t := range sc.Tags {
			for _, want := range tags {
				if t == want {
					return true
				}
			}
		}
	}
	return false
}

func scenarioSelected(suite *model.Suite, sc model.Scenario, opts Options) bool {
	if opts.Scenario != "" && sc.Name != opts.Scenario {
		return false
	}
	if len(opts.Tags) == 0 {
		return true
	}
	for _, t := range append(append([]string{}, suite.Tags...), sc.Tags...) {
		for _, want := range opts.Tags {
			if t == want {
				return true
			}
		}
	}
	return false
}

func (r *runner) runSuite(suite *model.Suite, scope *vars.Scope) SuiteResult {
	res := SuiteResult{Name: suite.Name, File: suite.File, Passed: true}
	scope.Push(suite.Variables, vars.PrioSuite)
	shared := map[string]any{} // setup extracts shared with scenarios
	scope.Push(shared, vars.PrioExtracted)

	runPhase := func(scenarios []model.Scenario, isSetup bool) bool {
		var instances []scenarioInstance
		for _, sc := range scenarios {
			if !isSetup && !scenarioSelected(suite, sc, r.opts) {
				continue
			}
			instances = append(instances, r.expandData(sc)...)
		}
		results := make([]ScenarioResult, len(instances))
		if !isSetup && r.opts.Parallel > 1 && len(instances) > 1 {
			sem := make(chan struct{}, r.opts.Parallel)
			var wg sync.WaitGroup
			for i, inst := range instances {
				wg.Add(1)
				go func(i int, inst scenarioInstance) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					results[i] = r.runScenario(suite, inst.scenario, scope, inst.row, shared)
				}(i, inst)
			}
			wg.Wait()
		} else {
			for i, inst := range instances {
				results[i] = r.runScenario(suite, inst.scenario, scope, inst.row, shared)
				if r.opts.FailFast && !results[i].Passed && !results[i].Skipped {
					results = results[:i+1]
					break
				}
			}
		}
		ok := true
		for _, sr := range results {
			res.Scenarios = append(res.Scenarios, sr)
			if !sr.Passed && !sr.Skipped {
				ok = false
				res.Passed = false
			}
		}
		return ok
	}
	setupOK := runPhase(suite.Setup, true)
	if setupOK {
		runPhase(suite.Scenarios, false)
	} else {
		res.Passed = false
	}
	runPhase(suite.Teardown, true)
	return res
}

type scenarioInstance struct {
	scenario model.Scenario
	row      map[string]any
}

func (r *runner) expandData(sc model.Scenario) []scenarioInstance {
	if sc.Data == nil {
		return []scenarioInstance{{scenario: sc}}
	}
	rows := sc.Data.Rows
	if sc.Data.File != "" {
		loaded, err := LoadDataFile(filepath.Join(r.ws.Dir, sc.Data.File))
		if err != nil {
			return []scenarioInstance{{scenario: sc, row: map[string]any{"__dataError": err.Error()}}}
		}
		rows = loaded
	}
	if len(rows) == 0 {
		return []scenarioInstance{{scenario: sc}}
	}
	var out []scenarioInstance
	for _, row := range rows {
		out = append(out, scenarioInstance{scenario: sc, row: row})
	}
	return out
}

// LoadDataFile reads CSV, JSON (array of objects), or YAML rows.
func LoadDataFile(path string) ([]map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.HasSuffix(path, ".csv"):
		recs, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
		if err != nil {
			return nil, err
		}
		if len(recs) < 1 {
			return nil, fmt.Errorf("empty csv %s", path)
		}
		var rows []map[string]any
		for _, rec := range recs[1:] {
			row := map[string]any{}
			for i, h := range recs[0] {
				if i < len(rec) {
					row[strings.TrimSpace(h)] = rec[i]
				}
			}
			rows = append(rows, row)
		}
		return rows, nil
	case strings.HasSuffix(path, ".json"):
		var rows []map[string]any
		if err := json.Unmarshal(data, &rows); err != nil {
			return nil, err
		}
		return rows, nil
	default:
		var rows []map[string]any
		if err := yaml.Unmarshal(data, &rows); err != nil {
			return nil, err
		}
		return rows, nil
	}
}

func (r *runner) runScenario(suite *model.Suite, sc model.Scenario, parent *vars.Scope, row map[string]any, shared map[string]any) ScenarioResult {
	start := time.Now()
	scope := parent.Clone()
	extracted := map[string]any{}
	scope.Push(extracted, vars.PrioExtracted)
	if row != nil {
		scope.Push(row, vars.PrioScenario)
	}
	scope.Push(sc.Variables, vars.PrioScenario)

	name := sc.Name
	if v, err := scope.ResolveString(name); err == nil {
		name = vars.Stringify(v)
	}
	res := ScenarioResult{Name: name, Tags: sc.Tags, Passed: true}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	failed := false
	for _, step := range sc.Steps {
		if r.opts.StepName != "" && step.Name != r.opts.StepName && !step.Cleanup {
			continue
		}
		if step.Skip || (failed && !step.Cleanup && !sc.ContinueOnFailure) {
			sr := StepResult{Name: step.Name, Suite: suite.Name, Scenario: name, Skipped: true}
			res.Steps = append(res.Steps, sr)
			continue
		}
		sr := r.runStep(suite, name, step, scope, client, extracted, shared)
		res.Steps = append(res.Steps, sr)
		if r.opts.OnStep != nil {
			r.opts.OnStep(sr)
		}
		if !sr.Passed {
			failed = true
			res.Passed = false
		}
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res
}

func (r *runner) runStep(suite *model.Suite, scenarioName string, step model.Step, scope *vars.Scope, client *http.Client, extracted, shared map[string]any) StepResult {
	start := time.Now()
	sr := StepResult{Name: step.Name, Suite: suite.Name, Scenario: scenarioName}
	if v, err := scope.ResolveString(step.Name); err == nil {
		sr.Name = vars.Stringify(v)
	}
	retry := step.Retry
	if retry == nil && suite.Defaults != nil {
		retry = suite.Defaults.Retry
	}
	maxAttempts := 1
	if retry != nil && retry.Attempts > 1 {
		maxAttempts = retry.Attempts
	}
	pollDeadline := time.Time{}
	if step.Poll != nil {
		pollDeadline = start.Add(time.Duration(step.Poll.TimeoutMs) * time.Millisecond)
	}

	for attempt := 1; ; attempt++ {
		sr.Attempts = attempt
		resp, reqEcho, err := r.execute(suite, step, scope, client)
		sr.Request = reqEcho
		if err != nil {
			sr.Passed = false
			sr.Error = scope.Mask(err.Error())
			if attempt < maxAttempts && retryOnError(retry) {
				time.Sleep(retryDelay(retry))
				continue
			}
			if step.Poll != nil && time.Now().Before(pollDeadline) {
				time.Sleep(time.Duration(step.Poll.IntervalMs) * time.Millisecond)
				continue
			}
			break
		}
		sr.Response = &ResponseEcho{
			Status:  resp.Status,
			Headers: flattenHeaders(resp.Header),
			Body:    scope.Mask(truncate(string(resp.Body), 20000)),
		}
		sr.Assertions = assert.Check(step.Expect, resp, scope, r.ws.Dir)
		for i := range sr.Assertions {
			sr.Assertions[i].Expected = scope.Mask(sr.Assertions[i].Expected)
			sr.Assertions[i].Actual = scope.Mask(sr.Assertions[i].Actual)
		}
		sr.Passed = true
		for _, a := range sr.Assertions {
			if !a.Passed {
				sr.Passed = false
			}
		}
		if sr.Passed {
			// extraction only on pass
			if len(step.Extract) > 0 {
				sr.Extracted = map[string]any{}
				for name, path := range step.Extract {
					v, err := extractValue(resp, path)
					if err != nil {
						sr.Passed = false
						sr.Error = scope.Mask(fmt.Sprintf("extract %s: %v", name, err))
						break
					}
					extracted[name] = v
					r.sharedMu.Lock()
					shared[name] = v
					r.sharedMu.Unlock()
					sr.Extracted[name] = v
					if strings.Contains(strings.ToLower(name), "token") || strings.Contains(strings.ToLower(name), "secret") {
						if s, ok := v.(string); ok {
							scope.AddSecret(s)
						}
					}
				}
			}
			break
		}
		// failed assertions: retry / poll?
		if attempt < maxAttempts && retry != nil && statusIn(resp.Status, retry.OnStatus) {
			time.Sleep(retryDelay(retry))
			continue
		}
		if step.Poll != nil && time.Now().Before(pollDeadline) {
			time.Sleep(time.Duration(step.Poll.IntervalMs) * time.Millisecond)
			continue
		}
		break
	}
	sr.DurationMs = time.Since(start).Milliseconds()
	return sr
}

func retryOnError(retry *model.Retry) bool { return retry != nil }
func retryDelay(retry *model.Retry) time.Duration {
	if retry == nil || retry.DelayMs <= 0 {
		return 200 * time.Millisecond
	}
	return time.Duration(retry.DelayMs) * time.Millisecond
}
func statusIn(status int, list []int) bool {
	if len(list) == 0 {
		return status >= 500
	}
	for _, s := range list {
		if s == status {
			return true
		}
	}
	return false
}

func extractValue(resp *assert.Response, path string) (any, error) {
	if strings.HasPrefix(path, "header:") {
		v := resp.Header.Get(strings.TrimPrefix(path, "header:"))
		if v == "" {
			return nil, fmt.Errorf("header %q not present", path)
		}
		return v, nil
	}
	matches, err := assert.Query(resp.JSON, path)
	if err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("path %s not found in response", path)
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return matches, nil
}

// execute builds and sends the request (handling pagination).
func (r *runner) execute(suite *model.Suite, step model.Step, scope *vars.Scope, client *http.Client) (*assert.Response, *RequestEcho, error) {
	if step.Paginate == nil {
		return r.executeOnce(suite, step, scope, client, "")
	}
	// pagination walk
	maxPages := step.Paginate.MaxPages
	if maxPages <= 0 {
		maxPages = 100
	}
	var allItems []any
	var lastResp *assert.Response
	var lastEcho *RequestEcho
	nextURL := ""
	for page := 0; page < maxPages; page++ {
		resp, echo, err := r.executeOnce(suite, step, scope, client, nextURL)
		if err != nil {
			return resp, echo, err
		}
		lastResp, lastEcho = resp, echo
		items, err := assert.Query(resp.JSON, step.Paginate.ItemsPath)
		if err != nil {
			return resp, echo, fmt.Errorf("paginate itemsPath: %w", err)
		}
		if len(items) == 1 {
			if arr, ok := items[0].([]any); ok {
				allItems = append(allItems, arr...)
			}
		}
		next, _ := assert.Query(resp.JSON, step.Paginate.NextPath)
		if len(next) == 0 || next[0] == nil || vars.Stringify(next[0]) == "" {
			break
		}
		nextURL = vars.Stringify(next[0])
		// relative next links resolve against the request URL
		if strings.HasPrefix(nextURL, "/") {
			if u, err := url.Parse(echo.URL); err == nil {
				nextURL = u.Scheme + "://" + u.Host + nextURL
			}
		}
	}
	if lastResp != nil && lastResp.JSON != nil {
		_ = assert.SetPath(lastResp.JSON, step.Paginate.ItemsPath, allItems)
		if data, err := json.Marshal(lastResp.JSON); err == nil {
			lastResp.Body = data
		}
	}
	return lastResp, lastEcho, nil
}

func (r *runner) executeOnce(suite *model.Suite, step model.Step, scope *vars.Scope, client *http.Client, overrideURL string) (*assert.Response, *RequestEcho, error) {
	req := step.Request
	urlStr := overrideURL
	if urlStr == "" {
		v, err := scope.ResolveString(req.URL)
		if err != nil {
			return nil, nil, err
		}
		urlStr = vars.Stringify(v)
	}
	// query params (only on first page; overrideURL already carries them)
	if overrideURL == "" && len(req.Query) > 0 {
		u, err := url.Parse(urlStr)
		if err != nil {
			return nil, nil, fmt.Errorf("bad url %q: %w", scope.Mask(urlStr), err)
		}
		q := u.Query()
		keys := sortedKeys(req.Query)
		for _, k := range keys {
			v, err := scope.ResolveValue(req.Query[k])
			if err != nil {
				return nil, nil, err
			}
			q.Set(k, vars.Stringify(v))
		}
		u.RawQuery = q.Encode()
		urlStr = u.String()
	}

	bodyBytes, contentType, err := r.buildBody(req, scope)
	if err != nil {
		return nil, nil, err
	}

	timeout := r.opts.HTTPTimeout
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	} else if r.ws.Defaults.TimeoutMs > 0 {
		timeout = time.Duration(r.ws.Defaults.TimeoutMs) * time.Millisecond
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	httpReq, err := http.NewRequest(strings.ToUpper(req.Method), urlStr, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, nil, err
	}
	// headers: workspace defaults, then suite defaults, then step (clean per request)
	headers := map[string]string{}
	for k, v := range r.ws.Defaults.Headers {
		headers[k] = v
	}
	if suite.Defaults != nil {
		for k, v := range suite.Defaults.Headers {
			headers[k] = v
		}
	}
	for k, v := range req.Headers {
		headers[k] = v
	}
	for k, v := range headers {
		rv, err := scope.ResolveString(v)
		if err != nil {
			return nil, nil, err
		}
		httpReq.Header.Set(k, vars.Stringify(rv))
	}
	if contentType != "" && httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", contentType)
	}
	auth := req.Auth
	if auth == nil && suite.Defaults != nil {
		auth = suite.Defaults.Auth
	}
	if auth != nil {
		if err := r.applyAuth(auth, httpReq, scope); err != nil {
			return nil, nil, err
		}
	}

	echo := &RequestEcho{
		Method:  httpReq.Method,
		URL:     scope.Mask(urlStr),
		Headers: maskHeaders(flattenHeaders(httpReq.Header), scope),
		Body:    scope.Mask(truncate(string(bodyBytes), 5000)),
	}

	c := *client
	c.Timeout = timeout
	if req.FollowRedirects != nil && !*req.FollowRedirects {
		c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	start := time.Now()
	httpResp, err := c.Do(httpReq)
	if err != nil {
		return nil, echo, fmt.Errorf("%s %s: %w", httpReq.Method, scope.Mask(urlStr), err)
	}
	defer httpResp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(httpResp.Body, 32<<20))
	if err != nil {
		return nil, echo, err
	}
	resp := &assert.Response{
		Status:   httpResp.StatusCode,
		Header:   httpResp.Header,
		Cookies:  httpResp.Cookies(),
		Body:     body,
		Duration: time.Since(start),
	}
	var parsed any
	if json.Unmarshal(body, &parsed) == nil {
		resp.JSON = parsed
	}
	return resp, echo, nil
}

func (r *runner) buildBody(req model.Request, scope *vars.Scope) ([]byte, string, error) {
	switch {
	case req.Body != nil:
		v, err := scope.ResolveValue(req.Body)
		if err != nil {
			return nil, "", err
		}
		data, err := json.Marshal(v)
		return data, "application/json", err
	case req.BodyForm != nil:
		form := url.Values{}
		for k, raw := range req.BodyForm {
			v, err := scope.ResolveValue(raw)
			if err != nil {
				return nil, "", err
			}
			form.Set(k, vars.Stringify(v))
		}
		return []byte(form.Encode()), "application/x-www-form-urlencoded", nil
	case req.BodyMultipart != nil:
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, raw := range req.BodyMultipart.Fields {
			v, err := scope.ResolveValue(raw)
			if err != nil {
				return nil, "", err
			}
			_ = w.WriteField(k, vars.Stringify(v))
		}
		for field, path := range req.BodyMultipart.Files {
			pv, err := scope.ResolveString(path)
			if err != nil {
				return nil, "", err
			}
			p := vars.Stringify(pv)
			data, err := os.ReadFile(filepath.Join(r.ws.Dir, p))
			if err != nil {
				return nil, "", fmt.Errorf("multipart file %q: %w", p, err)
			}
			fw, err := w.CreateFormFile(field, filepath.Base(p))
			if err != nil {
				return nil, "", err
			}
			_, _ = fw.Write(data)
		}
		_ = w.Close()
		return buf.Bytes(), w.FormDataContentType(), nil
	case req.BodyRaw != nil:
		v, err := scope.ResolveString(*req.BodyRaw)
		if err != nil {
			return nil, "", err
		}
		return []byte(vars.Stringify(v)), "text/plain", nil
	case req.BodyFile != "":
		data, err := os.ReadFile(filepath.Join(r.ws.Dir, req.BodyFile))
		if err != nil {
			return nil, "", err
		}
		// resolve placeholders in text files
		if v, err := scope.ResolveString(string(data)); err == nil {
			return []byte(vars.Stringify(v)), "application/json", nil
		}
		return data, "application/octet-stream", nil
	}
	return nil, "", nil
}

func (r *runner) applyAuth(auth *model.Auth, req *http.Request, scope *vars.Scope) error {
	resolve := func(s string) (string, error) {
		v, err := scope.ResolveString(s)
		if err != nil {
			return "", err
		}
		return vars.Stringify(v), nil
	}
	switch auth.Type {
	case "bearer":
		tok, err := resolve(auth.Token)
		if err != nil {
			return err
		}
		scope.AddSecret(tok)
		req.Header.Set("Authorization", "Bearer "+tok)
	case "apiKey":
		val, err := resolve(auth.Value)
		if err != nil {
			return err
		}
		scope.AddSecret(val)
		header := auth.Header
		if header == "" {
			header = "X-Api-Key"
		}
		req.Header.Set(header, val)
	case "basic":
		user, err := resolve(auth.Username)
		if err != nil {
			return err
		}
		pass, err := resolve(auth.Password)
		if err != nil {
			return err
		}
		scope.AddSecret(pass)
		req.SetBasicAuth(user, pass)
	case "oauth2ClientCredentials":
		tok, err := r.oauthToken(auth, scope, resolve)
		if err != nil {
			return err
		}
		scope.AddSecret(tok)
		req.Header.Set("Authorization", "Bearer "+tok)
	default:
		return fmt.Errorf("unknown auth type %q", auth.Type)
	}
	return nil
}

func (r *runner) oauthToken(auth *model.Auth, scope *vars.Scope, resolve func(string) (string, error)) (string, error) {
	tokenURL, err := resolve(auth.TokenURL)
	if err != nil {
		return "", err
	}
	clientID, err := resolve(auth.ClientID)
	if err != nil {
		return "", err
	}
	secret, err := resolve(auth.ClientSecret)
	if err != nil {
		return "", err
	}
	scope.AddSecret(secret)
	key := tokenURL + "|" + clientID + "|" + auth.Scope
	r.oauthMu.Lock()
	if tok, ok := r.oauthTok[key]; ok {
		r.oauthMu.Unlock()
		return tok, nil
	}
	r.oauthMu.Unlock()

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", clientID)
	form.Set("client_secret", secret)
	if auth.Scope != "" {
		form.Set("scope", auth.Scope)
	}
	resp, err := http.PostForm(tokenURL, form)
	if err != nil {
		return "", fmt.Errorf("oauth2 token request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("oauth2 token request failed: status %d: %s", resp.StatusCode, scope.Mask(truncate(string(body), 300)))
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("oauth2 token response not JSON: %w", err)
	}
	tok, _ := parsed["access_token"].(string)
	if tok == "" {
		return "", fmt.Errorf("oauth2 token response has no access_token")
	}
	r.oauthMu.Lock()
	r.oauthTok[key] = tok
	r.oauthMu.Unlock()
	return tok, nil
}

func flattenHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for k, vs := range h {
		out[k] = strings.Join(vs, ", ")
	}
	return out
}

func maskHeaders(h map[string]string, scope *vars.Scope) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		lk := strings.ToLower(k)
		if lk == "authorization" || strings.Contains(lk, "api-key") || strings.Contains(lk, "apikey") || lk == "cookie" {
			out[k] = "***"
		} else {
			out[k] = scope.Mask(v)
		}
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
