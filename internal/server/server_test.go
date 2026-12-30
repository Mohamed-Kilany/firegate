package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohamed-Kilany/firegate/internal/format"
	"github.com/Mohamed-Kilany/firegate/internal/stubapi"
)

func testServer(t *testing.T) (*httptest.Server, string, string) {
	t.Helper()
	t.Setenv("FIREGATE_HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "ws")
	if err := format.Init(dir, "Demo"); err != nil {
		t.Fatal(err)
	}
	srv := New(dir, "test")
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, srv.Token, dir
}

func call(t *testing.T, ts *httptest.Server, token, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, ts.URL+path, reader)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return resp.StatusCode, out
}

func TestHealthAndAuth(t *testing.T) {
	ts, token, _ := testServer(t)
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("health: %v %v", resp, err)
	}
	status, _ := call(t, ts, "wrong", "GET", "/api/workspace", nil)
	if status != 401 {
		t.Fatalf("bad token should 401, got %d", status)
	}
	status, ws := call(t, ts, token, "GET", "/api/workspace", nil)
	if status != 200 || ws["name"] != "Demo verification" {
		t.Fatalf("workspace: %d %+v", status, ws)
	}
	// UI assets served
	resp, err = http.Get(ts.URL + "/")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("ui: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "FireGate") {
		t.Fatal("UI html missing")
	}
}

func TestSuiteCRUDAndEditPreservesComments(t *testing.T) {
	ts, token, dir := testServer(t)
	status, created := call(t, ts, token, "POST", "/api/suites", map[string]any{"name": "Orders"})
	if status != 201 {
		t.Fatalf("create: %d %+v", status, created)
	}
	file := created["file"].(string)
	// add a comment, then node-edit the URL
	full := filepath.Join(dir, file)
	data, _ := os.ReadFile(full)
	os.WriteFile(full, append([]byte("# my comment\n"), data...), 0o644)
	status, edited := call(t, ts, token, "POST", "/api/edit", map[string]any{
		"file":  file,
		"path":  []any{"scenarios", 0, "steps", 0, "request", "url"},
		"value": "{{baseUrl}}/orders",
	})
	if status != 200 {
		t.Fatalf("edit: %d %+v", status, edited)
	}
	content := edited["content"].(string)
	if !strings.Contains(content, "# my comment") || !strings.Contains(content, "/orders") {
		t.Fatalf("comment/order not preserved:\n%s", content)
	}
	status, _ = call(t, ts, token, "DELETE", "/api/suites/"+file, nil)
	if status != 200 {
		t.Fatalf("delete: %d", status)
	}
}

func TestRunViaAPI(t *testing.T) {
	ts, token, dir := testServer(t)
	stub := httptest.NewServer(stubapi.New().Handler())
	defer stub.Close()
	// point local env at stub
	status, _ := call(t, ts, token, "PUT", "/api/environments", map[string]any{
		"name": "local", "variables": map[string]any{"baseUrl": stub.URL},
	})
	if status != 200 {
		t.Fatalf("env put: %d", status)
	}
	_ = dir
	status, result := call(t, ts, token, "POST", "/api/run", map[string]any{"env": "local"})
	if status != 200 || result["passed"] != true {
		t.Fatalf("run: %d %+v", status, result)
	}
	runID := result["id"].(string)
	status, fetched := call(t, ts, token, "GET", "/api/runs/"+runID, nil)
	if status != 200 || fetched["id"] != runID {
		t.Fatalf("get run: %d %+v", status, fetched)
	}
	// async run
	status, async := call(t, ts, token, "POST", "/api/runs", map[string]any{"env": "local"})
	if status != 202 {
		t.Fatalf("async: %d %+v", status, async)
	}
}

func TestOpenAPIAndSnippet(t *testing.T) {
	ts, token, _ := testServer(t)
	resp, err := http.Get(ts.URL + "/api/openapi.json")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("openapi: %v", err)
	}
	data, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(data), "/api/run") {
		t.Fatal("openapi missing paths")
	}
	status, snip := call(t, ts, token, "POST", "/api/snippet", map[string]any{
		"language": "curl", "method": "POST", "url": "https://x/y",
		"headers": map[string]string{"A": "b"}, "body": `{"a":1}`,
	})
	if status != 200 || !strings.Contains(snip["code"].(string), "curl -X POST") {
		t.Fatalf("snippet: %d %+v", status, snip)
	}
}

func TestPathEscapeRejected(t *testing.T) {
	ts, token, _ := testServer(t)
	status, _ := call(t, ts, token, "GET", "/api/file?path=../secret.txt", nil)
	if status == 200 {
		t.Fatal("path escape should be rejected")
	}
}

func TestOpenWorkspaceSwitchesAndRemembers(t *testing.T) {
	ts, token, _ := testServer(t)
	other := filepath.Join(t.TempDir(), "other")
	if err := format.Init(other, "Other"); err != nil {
		t.Fatal(err)
	}
	status, out := call(t, ts, token, "POST", "/api/workspace/open", map[string]any{"path": other})
	if status != 200 || out["dir"] != other {
		t.Fatalf("open: %d %v", status, out)
	}
	status, out = call(t, ts, token, "GET", "/api/workspace", nil)
	if status != 200 || out["dir"] != other {
		t.Fatalf("workspace after open: %d %v", status, out)
	}
	status, _ = call(t, ts, token, "POST", "/api/workspace/open", map[string]any{"path": t.TempDir()})
	if status != 400 {
		t.Fatalf("non-workspace should 400, got %d", status)
	}
}

func TestAssetsHideHiddenElements(t *testing.T) {
	// Regression: display:flex on #yamlPane/#consolePane used to override
	// the hidden attribute, leaving an empty YAML void on screen.
	css, err := assets.ReadFile("assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), "[hidden]{display:none!important}") {
		t.Fatal("app.css must force [hidden] to display:none")
	}
}
