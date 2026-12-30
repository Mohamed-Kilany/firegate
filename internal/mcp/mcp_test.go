package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohamed-Kilany/firegate/internal/format"
	"github.com/Mohamed-Kilany/firegate/internal/stubapi"
)

// TestAgentE2E is the M7b acceptance: an agent, via MCP only, creates a
// suite, runs the gate, reads a deliberate failure, fixes the suite,
// and re-runs to green.
func TestAgentE2E(t *testing.T) {
	t.Setenv("FIREGATE_HOME", t.TempDir())
	stub := httptest.NewServer(stubapi.New().Handler())
	defer stub.Close()
	dir := filepath.Join(t.TempDir(), "ws")
	if err := format.Init(dir, "AgentDemo"); err != nil {
		t.Fatal(err)
	}
	// point local env at the stub
	fg := filepath.Join(dir, "firegate.yaml")
	data, _ := os.ReadFile(fg)
	os.WriteFile(fg, []byte(strings.Replace(string(data),
		"http://localhost:8080", stub.URL, 1)), 0o644)

	srv := &Server{Root: dir, Version: "test"}
	inR, inW := pipe()
	outR, outW := pipe()
	go func() { _ = srv.Serve(inR, outW) }()
	client := &mcpClient{t: t, w: inW, r: bufio.NewReader(outR)}

	client.call("initialize", map[string]any{})
	tools := client.call("tools/list", map[string]any{})
	if !strings.Contains(fmt.Sprintf("%v", tools), "run_gate") {
		t.Fatalf("tools missing run_gate: %v", tools)
	}

	badSuite := `version: 1
name: Agent suite
scenarios:
  - name: Health check
    steps:
      - name: GET health
        request: { method: GET, url: "{{baseUrl}}/health" }
        expect:
          status: 201
          json:
            - { path: $.status, equals: down }
`
	res := client.tool("create_suite", map[string]any{
		"file": "suites/agent.yaml", "content": badSuite,
	})
	if !strings.Contains(res, `"valid": true`) {
		t.Fatalf("create_suite: %s", res)
	}

	res = client.tool("run_gate", map[string]any{"env": "local", "suite": "suites/agent.yaml"})
	if !strings.Contains(res, `"passed": false`) {
		t.Fatalf("gate should fail deliberately: %s", res)
	}
	failures := client.tool("get_failures", map[string]any{})
	if !strings.Contains(failures, "expected") || !strings.Contains(failures, "201") {
		t.Fatalf("failures should carry expected vs actual: %s", failures)
	}

	goodSuite := strings.Replace(strings.Replace(badSuite, "status: 201", "status: 200", 1),
		"equals: down", "equals: ok", 1)
	res = client.tool("update_suite", map[string]any{
		"file": "suites/agent.yaml", "content": goodSuite,
	})
	if !strings.Contains(res, `"valid": true`) {
		t.Fatalf("update_suite: %s", res)
	}
	res = client.tool("run_gate", map[string]any{"env": "local", "suite": "suites/agent.yaml"})
	if !strings.Contains(res, `"passed": true`) {
		t.Fatalf("gate should pass after fix: %s", res)
	}
	report := client.tool("get_report", map[string]any{"format": "junit"})
	if !strings.Contains(report, "testsuites") {
		t.Fatalf("junit report: %s", report)
	}
}

type pipeEnd struct {
	ch  chan []byte
	buf []byte
}

func pipe() (*pipeEnd, *pipeEnd) {
	ch := make(chan []byte, 64)
	return &pipeEnd{ch: ch}, &pipeEnd{ch: ch}
}

func (p *pipeEnd) Write(b []byte) (int, error) {
	cp := append([]byte{}, b...)
	p.ch <- cp
	return len(b), nil
}

func (p *pipeEnd) Read(b []byte) (int, error) {
	for len(p.buf) == 0 {
		chunk, ok := <-p.ch
		if !ok {
			return 0, fmt.Errorf("closed")
		}
		p.buf = chunk
	}
	n := copy(b, p.buf)
	p.buf = p.buf[n:]
	return n, nil
}

type mcpClient struct {
	t  *testing.T
	w  *pipeEnd
	r  *bufio.Reader
	id int
}

func (c *mcpClient) call(method string, params map[string]any) map[string]any {
	c.t.Helper()
	c.id++
	req, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": c.id, "method": method, "params": params,
	})
	if _, err := c.w.Write(append(req, '\n')); err != nil {
		c.t.Fatal(err)
	}
	line, err := c.r.ReadString('\n')
	if err != nil {
		c.t.Fatal(err)
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		c.t.Fatalf("bad rpc response %q: %v", line, err)
	}
	if resp["error"] != nil {
		c.t.Fatalf("rpc error: %v", resp["error"])
	}
	result, _ := resp["result"].(map[string]any)
	return result
}

func (c *mcpClient) tool(name string, args map[string]any) string {
	c.t.Helper()
	result := c.call("tools/call", map[string]any{"name": name, "arguments": args})
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		c.t.Fatalf("tool %s: empty content %v", name, result)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	if result["isError"] == true {
		c.t.Fatalf("tool %s error: %s", name, text)
	}
	return text
}
