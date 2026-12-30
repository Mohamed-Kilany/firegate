// Package mcp implements the FireGate MCP wrapper: stdio JSON-RPC,
// agent-shaped tools and resources over the same workspace files and
// engine the CLI and UI use.
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mohamed-Kilany/firegate/internal/engine"
	"github.com/Mohamed-Kilany/firegate/internal/format"
	"github.com/Mohamed-Kilany/firegate/internal/home"
	"github.com/Mohamed-Kilany/firegate/internal/importer"
	"github.com/Mohamed-Kilany/firegate/internal/report"
)

type Server struct {
	Root    string
	Version string
	lastRun *engine.RunResult
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve runs the MCP stdio loop until EOF.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 16<<20)
	enc := json.NewEncoder(out)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		resp := s.handle(req)
		if resp != nil {
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func (s *Server) handle(req rpcRequest) *rpcResponse {
	if len(req.ID) == 0 {
		return nil // notification
	}
	ok := func(result any) *rpcResponse {
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}
	}
	fail := func(code int, msg string) *rpcResponse {
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: msg}}
	}
	switch req.Method {
	case "initialize":
		return ok(map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}, "resources": map[string]any{}},
			"serverInfo":      map[string]any{"name": "firegate", "version": s.Version},
		})
	case "ping":
		return ok(map[string]any{})
	case "tools/list":
		return ok(map[string]any{"tools": toolDefs()})
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return fail(-32602, err.Error())
		}
		text, isErr := s.callTool(params.Name, params.Arguments)
		return ok(map[string]any{
			"content": []any{map[string]any{"type": "text", "text": text}},
			"isError": isErr,
		})
	case "resources/list":
		return ok(map[string]any{"resources": []any{
			map[string]any{"uri": "firegate://workspace", "name": "Workspace", "mimeType": "application/json"},
			map[string]any{"uri": "firegate://suites", "name": "Suites", "mimeType": "application/json"},
			map[string]any{"uri": "firegate://last-run", "name": "Last run", "mimeType": "application/json"},
		}})
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &params)
		text, err := s.readResource(params.URI)
		if err != nil {
			return fail(-32602, err.Error())
		}
		return ok(map[string]any{"contents": []any{
			map[string]any{"uri": params.URI, "mimeType": "application/json", "text": text},
		}})
	default:
		return fail(-32601, "method not found: "+req.Method)
	}
}

func toolDefs() []any {
	str := map[string]any{"type": "string"}
	obj := func(props map[string]any, required ...string) map[string]any {
		m := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			m["required"] = required
		}
		return m
	}
	tool := func(name, desc string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "description": desc, "inputSchema": schema}
	}
	return []any{
		tool("workspace_info", "Workspace name, environments, suites, validation issues", obj(map[string]any{})),
		tool("list_suites", "List suites with scenarios and steps", obj(map[string]any{})),
		tool("get_suite", "Get a suite file's YAML content and parsed model", obj(map[string]any{"file": str}, "file")),
		tool("create_suite", "Create a new suite file from YAML content", obj(map[string]any{"file": str, "content": str}, "file", "content")),
		tool("update_suite", "Replace a suite file's YAML content", obj(map[string]any{"file": str, "content": str}, "file", "content")),
		tool("delete_suite", "Delete a suite file", obj(map[string]any{"file": str}, "file")),
		tool("validate", "Validate the workspace; returns issues with file/line", obj(map[string]any{})),
		tool("run_gate", "Run the verification gate. Args: env, tags[], suite, scenario, vars{}, seed, parallel. Returns summary and failures with expected vs actual.",
			obj(map[string]any{
				"env": str, "suite": str, "scenario": str,
				"tags":     map[string]any{"type": "array", "items": str},
				"vars":     map[string]any{"type": "object"},
				"seed":     map[string]any{"type": "integer"},
				"parallel": map[string]any{"type": "integer"},
			})),
		tool("get_failures", "Failures from the last run in this session (or latest saved run)", obj(map[string]any{})),
		tool("get_report", "Report for a run id: format json|junit|html", obj(map[string]any{"runId": str, "format": str})),
		tool("list_environments", "List environments and their variables", obj(map[string]any{})),
		tool("import", "Import postman|openapi|curl content into suites", obj(map[string]any{"kind": str, "content": str, "name": str}, "kind", "content")),
	}
}

func (s *Server) callTool(name string, args map[string]any) (string, bool) {
	if args == nil {
		args = map[string]any{}
	}
	strArg := func(k string) string {
		v, _ := args[k].(string)
		return v
	}
	jsonOut := func(v any) (string, bool) {
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err.Error(), true
		}
		return string(data), false
	}

	switch name {
	case "workspace_info":
		ws, issues := format.Load(s.Root)
		envs := []string{}
		for n := range ws.Environments {
			envs = append(envs, n)
		}
		return jsonOut(map[string]any{
			"name": ws.Name, "dir": ws.Dir, "environments": envs,
			"suites": len(ws.Suites), "issues": issues,
		})
	case "list_suites":
		ws, _ := format.Load(s.Root)
		var out []map[string]any
		for _, suite := range ws.Suites {
			var scenarios []string
			for _, sc := range suite.Scenarios {
				scenarios = append(scenarios, sc.Name)
			}
			out = append(out, map[string]any{
				"name": suite.Name, "file": suite.File, "tags": suite.Tags, "scenarios": scenarios,
			})
		}
		return jsonOut(out)
	case "get_suite":
		file := strArg("file")
		data, err := os.ReadFile(filepath.Join(s.Root, file))
		if err != nil {
			return err.Error(), true
		}
		suite, issues := format.LoadSuiteFile(s.Root, file)
		return jsonOut(map[string]any{"file": file, "content": string(data), "suite": suite, "issues": issues})
	case "create_suite", "update_suite":
		file, content := strArg("file"), strArg("content")
		if !strings.HasPrefix(file, "suites/") || content == "" {
			return "file must be under suites/ and content is required", true
		}
		full := filepath.Join(s.Root, file)
		if name == "create_suite" {
			if _, err := os.Stat(full); err == nil {
				return "suite already exists: " + file, true
			}
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err.Error(), true
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err.Error(), true
		}
		_, issues := format.LoadSuiteFile(s.Root, file)
		return jsonOut(map[string]any{"file": file, "valid": !format.HasErrors(issues), "issues": issues})
	case "delete_suite":
		file := strArg("file")
		if !strings.HasPrefix(file, "suites/") {
			return "only suites/ files can be deleted", true
		}
		if err := os.Remove(filepath.Join(s.Root, file)); err != nil {
			return err.Error(), true
		}
		return "deleted " + file, false
	case "validate":
		ws, issues := format.Load(s.Root)
		return jsonOut(map[string]any{"valid": !format.HasErrors(issues), "suites": len(ws.Suites), "issues": issues})
	case "run_gate":
		return s.runGate(args)
	case "get_failures":
		result := s.lastRun
		if result == nil {
			ids, _ := home.ListRuns()
			if len(ids) == 0 {
				return "no runs yet; call run_gate first", true
			}
			data, err := home.LoadRun(ids[len(ids)-1])
			if err != nil {
				return err.Error(), true
			}
			var parsed engine.RunResult
			if err := json.Unmarshal(data, &parsed); err != nil {
				return err.Error(), true
			}
			result = &parsed
		}
		return jsonOut(failuresOf(result))
	case "get_report":
		runID := strArg("runId")
		formatName := strArg("format")
		if formatName == "" {
			formatName = "json"
		}
		var result *engine.RunResult
		if runID == "" || (s.lastRun != nil && s.lastRun.ID == runID) {
			result = s.lastRun
		}
		if result == nil {
			data, err := home.LoadRun(runID)
			if err != nil {
				return err.Error(), true
			}
			var parsed engine.RunResult
			if err := json.Unmarshal(data, &parsed); err != nil {
				return err.Error(), true
			}
			result = &parsed
		}
		if result == nil {
			return "no run available", true
		}
		switch formatName {
		case "junit":
			data, err := report.JUnit(result)
			if err != nil {
				return err.Error(), true
			}
			return string(data), false
		case "html":
			return string(report.HTML(result)), false
		default:
			data, err := report.JSON(result)
			if err != nil {
				return err.Error(), true
			}
			return string(data), false
		}
	case "list_environments":
		ws, _ := format.Load(s.Root)
		return jsonOut(map[string]any{"environments": ws.Environments, "variables": ws.Variables})
	case "import":
		result, err := importer.Import(strArg("kind"), []byte(strArg("content")), strArg("name"))
		if err != nil {
			return err.Error(), true
		}
		for _, f := range result.Files {
			full := filepath.Join(s.Root, f.Path)
			_ = os.MkdirAll(filepath.Dir(full), 0o755)
			if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
				return err.Error(), true
			}
		}
		return jsonOut(result)
	default:
		return "unknown tool: " + name, true
	}
}

func (s *Server) runGate(args map[string]any) (string, bool) {
	ws, issues := format.Load(s.Root)
	if format.HasErrors(issues) {
		var msgs []string
		for _, i := range issues {
			if !i.Warning {
				msgs = append(msgs, i.String())
			}
		}
		return "workspace invalid: " + strings.Join(msgs, "; "), true
	}
	opts := engine.Options{}
	opts.EnvName, _ = args["env"].(string)
	opts.SuiteFile, _ = args["suite"].(string)
	opts.Scenario, _ = args["scenario"].(string)
	if tags, ok := args["tags"].([]any); ok {
		for _, t := range tags {
			if s, ok := t.(string); ok {
				opts.Tags = append(opts.Tags, s)
			}
		}
	}
	if varsMap, ok := args["vars"].(map[string]any); ok {
		opts.CLIVars = varsMap
	}
	if seed, ok := args["seed"].(float64); ok {
		opts.Seed = int64(seed)
	}
	if p, ok := args["parallel"].(float64); ok {
		opts.Parallel = int(p)
	}
	result, err := engine.Run(ws, opts)
	if err != nil {
		return err.Error(), true
	}
	s.lastRun = result
	if data, err := report.JSON(result); err == nil {
		_ = home.SaveRun(result.ID, data)
	}
	out := map[string]any{
		"runId": result.ID, "passed": result.Passed, "summary": result.Summary,
		"seed": result.Seed, "failures": failuresOf(result),
	}
	data, _ := json.MarshalIndent(out, "", "  ")
	return string(data), !result.Passed && false // gate failure is a result, not a tool error
}

func failuresOf(result *engine.RunResult) []map[string]any {
	var out []map[string]any
	for _, suite := range result.Suites {
		for _, sc := range suite.Scenarios {
			for _, st := range sc.Steps {
				if st.Passed || st.Skipped {
					continue
				}
				var assertions []map[string]any
				for _, a := range st.Assertions {
					if !a.Passed {
						assertions = append(assertions, map[string]any{
							"description": a.Description, "expected": a.Expected, "actual": a.Actual,
						})
					}
				}
				out = append(out, map[string]any{
					"suite": suite.Name, "file": suite.File, "scenario": sc.Name,
					"step": st.Name, "error": st.Error, "assertions": assertions,
					"request": st.Request, "responseStatus": statusOf(st),
				})
			}
		}
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out
}

func statusOf(st engine.StepResult) int {
	if st.Response == nil {
		return 0
	}
	return st.Response.Status
}

func (s *Server) readResource(uri string) (string, error) {
	switch uri {
	case "firegate://workspace":
		text, _ := s.callTool("workspace_info", nil)
		return text, nil
	case "firegate://suites":
		text, _ := s.callTool("list_suites", nil)
		return text, nil
	case "firegate://last-run":
		if s.lastRun == nil {
			return `{"status":"no run yet in this session"}`, nil
		}
		data, err := report.JSON(s.lastRun)
		return string(data), err
	default:
		return "", fmt.Errorf("unknown resource %s", uri)
	}
}
