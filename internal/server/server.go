// Package server serves the embedded UI and the local REST API.
// Binds 127.0.0.1 only; token auth; session.json discovery in ~/.firegate.
package server

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mohamed-Kilany/firegate/internal/engine"
	"github.com/Mohamed-Kilany/firegate/internal/format"
	"github.com/Mohamed-Kilany/firegate/internal/home"
	"github.com/Mohamed-Kilany/firegate/internal/importer"
	"github.com/Mohamed-Kilany/firegate/internal/model"
	"github.com/Mohamed-Kilany/firegate/internal/report"
)

//go:embed assets
var assets embed.FS

type Server struct {
	Root    string
	Token   string
	Version string
	rootMu  sync.RWMutex
	mu      sync.Mutex
	runs    map[string]*engine.RunResult
	running map[string]bool
}

func New(root, version string) *Server {
	return &Server{Root: root, Token: home.NewToken(), Version: version,
		runs: map[string]*engine.RunResult{}, running: map[string]bool{}}
}

func (s *Server) root() string {
	s.rootMu.RLock()
	defer s.rootMu.RUnlock()
	return s.Root
}

func (s *Server) setRoot(root string) {
	s.rootMu.Lock()
	s.Root = root
	s.rootMu.Unlock()
}

// Start listens on 127.0.0.1:port (0 = random) and serves until ctx ends via listener close.
func (s *Server) Start(port int) (url string, ln net.Listener, err error) {
	ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return "", nil, err
	}
	url = fmt.Sprintf("http://%s/?token=%s", ln.Addr().String(), s.Token)
	_ = home.WriteSession(home.Session{
		URL: "http://" + ln.Addr().String(), Token: s.Token,
		Workspace: s.root(), PID: os.Getpid(), StartedAt: time.Now(),
	})
	go func() { _ = http.Serve(ln, s.Handler()) }()
	return url, ln, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.health)
	mux.HandleFunc("/api/openapi.json", s.openapi)
	mux.Handle("/api/", s.auth(http.HandlerFunc(s.api)))
	sub, _ := fs.Sub(assets, "assets")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	return mux
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" {
			tok = r.URL.Query().Get("token")
		}
		if tok != s.Token {
			writeErr(w, 401, "unauthorized", "missing or bad token (see ~/.firegate/session.json)")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": msg}})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"status": "ok", "tool": "firegate", "version": s.Version, "workspace": s.root()})
}

func (s *Server) load() (*model.Workspace, []format.Issue) {
	return format.Load(s.root())
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api")
	switch {
	case path == "/workspace" && r.Method == "GET":
		s.getWorkspace(w, r)
	case path == "/workspace/open" && r.Method == "POST":
		s.openWorkspace(w, r)
	case path == "/suites" && r.Method == "GET":
		s.listSuites(w, r)
	case path == "/suites" && r.Method == "POST":
		s.createSuite(w, r)
	case strings.HasPrefix(path, "/suites/") && r.Method == "GET":
		s.getSuite(w, r, strings.TrimPrefix(path, "/suites/"))
	case strings.HasPrefix(path, "/suites/") && r.Method == "PUT":
		s.putSuite(w, r, strings.TrimPrefix(path, "/suites/"))
	case strings.HasPrefix(path, "/suites/") && r.Method == "DELETE":
		s.deleteSuite(w, r, strings.TrimPrefix(path, "/suites/"))
	case path == "/file" && r.Method == "GET":
		s.getFile(w, r)
	case path == "/file" && r.Method == "PUT":
		s.putFile(w, r)
	case path == "/edit" && r.Method == "POST":
		s.editYAML(w, r)
	case path == "/validate" && r.Method == "POST":
		s.validate(w, r)
	case path == "/run" && r.Method == "POST":
		s.run(w, r, false)
	case path == "/runs" && r.Method == "POST":
		s.run(w, r, true)
	case path == "/runs" && r.Method == "GET":
		s.listRuns(w, r)
	case strings.HasPrefix(path, "/runs/") && r.Method == "GET":
		s.getRun(w, r, strings.TrimPrefix(path, "/runs/"))
	case path == "/environments" && r.Method == "GET":
		s.getEnvironments(w, r)
	case path == "/environments" && r.Method == "PUT":
		s.putEnvironment(w, r)
	case path == "/import" && r.Method == "POST":
		s.importContent(w, r)
	case path == "/settings" && r.Method == "GET":
		s.getSettings(w, r)
	case path == "/settings" && r.Method == "PUT":
		s.putSettings(w, r)
	case path == "/snippet" && r.Method == "POST":
		s.snippet(w, r)
	default:
		writeErr(w, 404, "not_found", "no such endpoint: "+r.Method+" "+r.URL.Path)
	}
}

func (s *Server) getWorkspace(w http.ResponseWriter, r *http.Request) {
	ws, issues := s.load()
	writeJSON(w, 200, map[string]any{
		"name": ws.Name, "dir": ws.Dir, "defaults": ws.Defaults,
		"environments": envNames(ws), "variables": ws.Variables,
		"suites": suiteSummaries(ws), "issues": issues,
	})
}

func envNames(ws *model.Workspace) []string {
	names := make([]string, 0, len(ws.Environments))
	for n := range ws.Environments {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// openWorkspace switches the served workspace (UI "Open folder…") and
// remembers it as the latest known workspace for the next launch.
func (s *Server) openWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Path) == "" {
		writeErr(w, 400, "bad_request", "path is required")
		return
	}
	root, err := format.FindWorkspaceRoot(strings.TrimSpace(body.Path))
	if err != nil {
		writeErr(w, 400, "not_a_workspace", err.Error())
		return
	}
	s.setRoot(root)
	_ = home.RememberWorkspace(root)
	if sess, err := home.ReadSession(); err == nil {
		sess.Workspace = root
		_ = home.WriteSession(*sess)
	}
	s.getWorkspace(w, r)
}

func suiteSummaries(ws *model.Workspace) []map[string]any {
	var out []map[string]any
	for _, suite := range ws.Suites {
		scenarios := []map[string]any{}
		add := func(list []model.Scenario, phase string) {
			for _, sc := range list {
				steps := []map[string]any{}
				for _, st := range sc.Steps {
					steps = append(steps, map[string]any{
						"name": st.Name, "method": st.Request.Method, "url": st.Request.URL,
						"cleanup": st.Cleanup, "skip": st.Skip,
					})
				}
				scenarios = append(scenarios, map[string]any{
					"name": sc.Name, "tags": sc.Tags, "phase": phase, "steps": steps,
				})
			}
		}
		add(suite.Setup, "setup")
		add(suite.Scenarios, "scenario")
		add(suite.Teardown, "teardown")
		out = append(out, map[string]any{
			"name": suite.Name, "file": suite.File, "tags": suite.Tags, "scenarios": scenarios,
		})
	}
	return out
}

func (s *Server) listSuites(w http.ResponseWriter, r *http.Request) {
	ws, _ := s.load()
	limit, offset := pagination(r)
	all := suiteSummaries(ws)
	writeJSON(w, 200, map[string]any{"suites": page(all, limit, offset), "total": len(all)})
}

func pagination(r *http.Request) (limit, offset int) {
	limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	return
}

func page[T any](all []T, limit, offset int) []T {
	if offset >= len(all) {
		return []T{}
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end]
}

// safePath resolves a workspace-relative path, rejecting escapes.
func (s *Server) safePath(rel string) (string, error) {
	clean := filepath.Clean("/" + rel)
	full := filepath.Join(s.root(), clean)
	if !strings.HasPrefix(full, filepath.Clean(s.root())+string(os.PathSeparator)) && full != filepath.Clean(s.root()) {
		return "", fmt.Errorf("path escapes workspace: %s", rel)
	}
	return full, nil
}

var suiteNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]*$`)

func (s *Server) createSuite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !suiteNameRe.MatchString(body.Name) {
		writeErr(w, 400, "bad_request", "name is required (letters, digits, space, - and _)")
		return
	}
	file := "suites/" + slugify(body.Name) + ".yaml"
	full, _ := s.safePath(file)
	if _, err := os.Stat(full); err == nil {
		writeErr(w, 409, "exists", "suite file already exists: "+file)
		return
	}
	content := fmt.Sprintf(`version: 1
name: %s
scenarios:
  - name: New scenario
    steps:
      - name: GET health
        request: { method: GET, url: "{{baseUrl}}/health" }
        expect: { status: 200 }
`, body.Name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		writeErr(w, 500, "io", err.Error())
		return
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		writeErr(w, 500, "io", err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{"file": file, "name": body.Name})
}

func slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func (s *Server) getSuite(w http.ResponseWriter, r *http.Request, file string) {
	full, err := s.safePath(file)
	if err != nil {
		writeErr(w, 400, "bad_path", err.Error())
		return
	}
	data, err := os.ReadFile(full)
	if err != nil {
		writeErr(w, 404, "not_found", "suite not found: "+file)
		return
	}
	suite, issues := format.LoadSuiteFile(s.root(), file)
	writeJSON(w, 200, map[string]any{"file": file, "content": string(data), "suite": suite, "issues": issues})
}

func (s *Server) putSuite(w http.ResponseWriter, r *http.Request, file string) {
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "bad_request", err.Error())
		return
	}
	if err := s.writeWorkspaceFile(file, body.Content); err != nil {
		writeErr(w, 400, "bad_path", err.Error())
		return
	}
	_, issues := format.LoadSuiteFile(s.root(), file)
	writeJSON(w, 200, map[string]any{"file": file, "issues": issues, "valid": !format.HasErrors(issues)})
}

func (s *Server) deleteSuite(w http.ResponseWriter, r *http.Request, file string) {
	full, err := s.safePath(file)
	if err != nil || !strings.HasPrefix(file, "suites/") {
		writeErr(w, 400, "bad_path", "only suites/ files can be deleted")
		return
	}
	if err := os.Remove(full); err != nil {
		writeErr(w, 404, "not_found", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": file})
}

func (s *Server) writeWorkspaceFile(rel, content string) error {
	full, err := s.safePath(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, []byte(content), 0o644)
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	full, err := s.safePath(rel)
	if err != nil {
		writeErr(w, 400, "bad_path", err.Error())
		return
	}
	data, err := os.ReadFile(full)
	if err != nil {
		writeErr(w, 404, "not_found", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"path": rel, "content": string(data)})
}

func (s *Server) putFile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "bad_request", err.Error())
		return
	}
	if err := s.writeWorkspaceFile(body.Path, body.Content); err != nil {
		writeErr(w, 400, "bad_path", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"path": body.Path})
}

// editYAML applies a comment/order-preserving node edit.
// Body: {file, path: [...], value} or {file, path, append: value} or {file, path, delete: true}
func (s *Server) editYAML(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File   string `json:"file"`
		Path   []any  `json:"path"`
		Value  any    `json:"value"`
		Append any    `json:"append"`
		Delete bool   `json:"delete"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "bad_request", err.Error())
		return
	}
	// JSON numbers arrive as float64; path indexes must be ints
	for i, seg := range body.Path {
		if f, ok := seg.(float64); ok {
			body.Path[i] = int(f)
		}
	}
	full, err := s.safePath(body.File)
	if err != nil {
		writeErr(w, 400, "bad_path", err.Error())
		return
	}
	data, err := os.ReadFile(full)
	if err != nil {
		writeErr(w, 404, "not_found", err.Error())
		return
	}
	var out []byte
	switch {
	case body.Delete:
		out, err = format.DeleteYAMLPath(data, body.Path)
	case body.Append != nil:
		out, err = format.AppendYAMLList(data, body.Path, body.Append)
	default:
		out, err = format.SetYAMLPath(data, body.Path, body.Value)
	}
	if err != nil {
		writeErr(w, 400, "edit_failed", err.Error())
		return
	}
	if err := os.WriteFile(full, out, 0o644); err != nil {
		writeErr(w, 500, "io", err.Error())
		return
	}
	_, issues := format.LoadSuiteFile(s.root(), body.File)
	writeJSON(w, 200, map[string]any{"file": body.File, "content": string(out), "issues": issues})
}

func (s *Server) validate(w http.ResponseWriter, r *http.Request) {
	ws, issues := s.load()
	writeJSON(w, 200, map[string]any{
		"valid": !format.HasErrors(issues), "issues": issues, "suites": len(ws.Suites),
	})
}

type runRequest struct {
	Env      string         `json:"env"`
	Tags     []string       `json:"tags"`
	Suite    string         `json:"suite"`
	Scenario string         `json:"scenario"`
	Step     string         `json:"step"`
	Vars     map[string]any `json:"vars"`
	Seed     int64          `json:"seed"`
	Parallel int            `json:"parallel"`
}

func (s *Server) doRun(req runRequest) (*engine.RunResult, error) {
	ws, issues := s.load()
	if format.HasErrors(issues) {
		var msgs []string
		for _, i := range issues {
			if !i.Warning {
				msgs = append(msgs, i.String())
			}
		}
		return nil, fmt.Errorf("workspace invalid: %s", strings.Join(msgs, "; "))
	}
	result, err := engine.Run(ws, engine.Options{
		EnvName: req.Env, Tags: req.Tags, SuiteFile: req.Suite,
		Scenario: req.Scenario, StepName: req.Step, CLIVars: req.Vars,
		Seed: req.Seed, Parallel: req.Parallel,
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.runs[result.ID] = result
	s.mu.Unlock()
	if data, err := report.JSON(result); err == nil {
		_ = home.SaveRun(result.ID, data)
	}
	return result, nil
}

func (s *Server) run(w http.ResponseWriter, r *http.Request, async bool) {
	var req runRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if !async {
		result, err := s.doRun(req)
		if err != nil {
			writeErr(w, 400, "run_failed", err.Error())
			return
		}
		writeJSON(w, 200, result)
		return
	}
	id := fmt.Sprintf("async-%d", time.Now().UnixNano())
	s.mu.Lock()
	s.running[id] = true
	s.mu.Unlock()
	go func() {
		result, err := s.doRun(req)
		s.mu.Lock()
		delete(s.running, id)
		if err == nil {
			s.runs[id] = result
		}
		s.mu.Unlock()
	}()
	writeJSON(w, 202, map[string]any{"id": id, "status": "running"})
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	ids, _ := home.ListRuns()
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	limit, offset := pagination(r)
	writeJSON(w, 200, map[string]any{"runs": page(ids, limit, offset), "total": len(ids)})
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request, id string) {
	if strings.HasSuffix(id, "/report") {
		s.getRunReport(w, r, strings.TrimSuffix(id, "/report"))
		return
	}
	s.mu.Lock()
	running := s.running[id]
	result := s.runs[id]
	s.mu.Unlock()
	if running {
		writeJSON(w, 200, map[string]any{"id": id, "status": "running"})
		return
	}
	if result != nil {
		writeJSON(w, 200, result)
		return
	}
	data, err := home.LoadRun(id)
	if err != nil {
		writeErr(w, 404, "not_found", "run not found: "+id)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func (s *Server) getRunReport(w http.ResponseWriter, r *http.Request, id string) {
	s.mu.Lock()
	result := s.runs[id]
	s.mu.Unlock()
	if result == nil {
		data, err := home.LoadRun(id)
		if err != nil {
			writeErr(w, 404, "not_found", "run not found: "+id)
			return
		}
		var parsed engine.RunResult
		if err := json.Unmarshal(data, &parsed); err != nil {
			writeErr(w, 500, "parse", err.Error())
			return
		}
		result = &parsed
	}
	switch r.URL.Query().Get("format") {
	case "junit":
		data, _ := report.JUnit(result)
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write(data)
	case "html":
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(report.HTML(result))
	default:
		data, _ := report.JSON(result)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
}

func (s *Server) getEnvironments(w http.ResponseWriter, r *http.Request) {
	ws, _ := s.load()
	writeJSON(w, 200, map[string]any{"environments": ws.Environments, "variables": ws.Variables})
}

func (s *Server) putEnvironment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string         `json:"name"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		writeErr(w, 400, "bad_request", "name and variables required")
		return
	}
	full := filepath.Join(s.root(), "firegate.yaml")
	data, err := os.ReadFile(full)
	if err != nil {
		writeErr(w, 500, "io", err.Error())
		return
	}
	out, err := format.SetYAMLPath(data, []any{"environments", body.Name}, body.Variables)
	if err != nil {
		writeErr(w, 400, "edit_failed", err.Error())
		return
	}
	if err := os.WriteFile(full, out, 0o644); err != nil {
		writeErr(w, 500, "io", err.Error())
		return
	}
	s.getEnvironments(w, r)
}

func (s *Server) importContent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind    string `json:"kind"` // postman|openapi|curl
		Content string `json:"content"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "bad_request", err.Error())
		return
	}
	result, err := importer.Import(body.Kind, []byte(body.Content), body.Name)
	if err != nil {
		writeErr(w, 400, "import_failed", err.Error())
		return
	}
	for _, f := range result.Files {
		if err := s.writeWorkspaceFile(f.Path, f.Content); err != nil {
			writeErr(w, 500, "io", err.Error())
			return
		}
	}
	writeJSON(w, 201, result)
}

func settingsPath() string {
	d, _ := home.Dir()
	return filepath.Join(d, "settings.json")
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile(settingsPath())
	if err != nil {
		writeJSON(w, 200, map[string]any{"theme": "light", "fontSize": 13})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, 400, "bad_request", err.Error())
		return
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		writeErr(w, 400, "bad_request", "settings must be a JSON object")
		return
	}
	if err := os.WriteFile(settingsPath(), data, 0o600); err != nil {
		writeErr(w, 500, "io", err.Error())
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) snippet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Language string            `json:"language"` // curl|httpie|fetch|go|csharp
		Method   string            `json:"method"`
		URL      string            `json:"url"`
		Headers  map[string]string `json:"headers"`
		Body     string            `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "bad_request", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"language": body.Language, "code": Snippet(body.Language, body.Method, body.URL, body.Headers, body.Body)})
}

// Snippet renders a request as code in the requested language.
func Snippet(lang, method, url string, headers map[string]string, body string) string {
	if method == "" {
		method = "GET"
	}
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	switch lang {
	case "httpie":
		var b strings.Builder
		fmt.Fprintf(&b, "http %s %s", method, url)
		for _, k := range keys {
			fmt.Fprintf(&b, " %s:%q", k, headers[k])
		}
		if body != "" {
			fmt.Fprintf(&b, " <<< %q", body)
		}
		return b.String()
	case "fetch":
		var b strings.Builder
		fmt.Fprintf(&b, "const res = await fetch(%q, {\n  method: %q,\n  headers: {", url, method)
		for _, k := range keys {
			fmt.Fprintf(&b, "\n    %q: %q,", k, headers[k])
		}
		b.WriteString("\n  },")
		if body != "" {
			fmt.Fprintf(&b, "\n  body: %q,", body)
		}
		b.WriteString("\n});\nconsole.log(res.status, await res.text());")
		return b.String()
	case "go":
		var b strings.Builder
		b.WriteString("req, _ := http.NewRequest(" + strconv.Quote(method) + ", " + strconv.Quote(url) + ", ")
		if body != "" {
			b.WriteString("strings.NewReader(" + strconv.Quote(body) + "))\n")
		} else {
			b.WriteString("nil)\n")
		}
		for _, k := range keys {
			fmt.Fprintf(&b, "req.Header.Set(%q, %q)\n", k, headers[k])
		}
		b.WriteString("resp, err := http.DefaultClient.Do(req)")
		return b.String()
	case "csharp":
		var b strings.Builder
		fmt.Fprintf(&b, "var req = new HttpRequestMessage(HttpMethod.%s, %q);\n",
			strings.Title(strings.ToLower(method)), url)
		for _, k := range keys {
			fmt.Fprintf(&b, "req.Headers.TryAddWithoutValidation(%q, %q);\n", k, headers[k])
		}
		if body != "" {
			fmt.Fprintf(&b, "req.Content = new StringContent(%q, Encoding.UTF8, \"application/json\");\n", body)
		}
		b.WriteString("var resp = await new HttpClient().SendAsync(req);")
		return b.String()
	default: // curl
		var b strings.Builder
		fmt.Fprintf(&b, "curl -X %s %q", method, url)
		for _, k := range keys {
			fmt.Fprintf(&b, " \\\n  -H %q", k+": "+headers[k])
		}
		if body != "" {
			fmt.Fprintf(&b, " \\\n  -d %q", body)
		}
		return b.String()
	}
}
