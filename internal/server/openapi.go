package server

import "net/http"

func (s *Server) openapi(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "FireGate local API",
			"version":     s.Version,
			"description": "Local API of the FireGate binary. Auth: Authorization: Bearer <token> (token in ~/.firegate/session.json). Binds 127.0.0.1 only.",
		},
		"servers": []any{map[string]any{"url": "/"}},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearer": map[string]any{"type": "http", "scheme": "bearer"},
			},
		},
		"security": []any{map[string]any{"bearer": []any{}}},
		"paths": map[string]any{
			"/api/health":       op("GET", "Health check (no auth)"),
			"/api/openapi.json": op("GET", "This OpenAPI document (no auth)"),
			"/api/workspace":    op("GET", "Workspace summary: environments, variables, suites tree, validation issues"),
			"/api/suites": map[string]any{
				"get":  opBody("List suites (limit/offset pagination)"),
				"post": opBody("Create a suite file {name}"),
			},
			"/api/suites/{file}": map[string]any{
				"get":    opBody("Get suite file content + parsed model + issues"),
				"put":    opBody("Replace suite file content {content}"),
				"delete": opBody("Delete suite file"),
			},
			"/api/file": map[string]any{
				"get": opBody("Read a workspace file ?path="),
				"put": opBody("Write a workspace file {path, content}"),
			},
			"/api/edit":     op("POST", "Comment/order-preserving YAML node edit {file, path, value|append|delete}"),
			"/api/validate": op("POST", "Validate the workspace"),
			"/api/run":      op("POST", "Run the gate synchronously {env,tags,suite,scenario,step,vars,seed,parallel}"),
			"/api/runs": map[string]any{
				"get":  opBody("List run history ids (limit/offset)"),
				"post": opBody("Start an async run, returns {id}; poll GET /api/runs/{id}"),
			},
			"/api/runs/{id}":        op("GET", "Get a run result (or {status:running})"),
			"/api/runs/{id}/report": op("GET", "Run report ?format=json|junit|html"),
			"/api/environments": map[string]any{
				"get": opBody("List environments and workspace variables"),
				"put": opBody("Create/update an environment {name, variables}"),
			},
			"/api/import": op("POST", "Import {kind: postman|openapi|curl, content, name} into suites"),
			"/api/settings": map[string]any{
				"get": opBody("UI settings from ~/.firegate/settings.json"),
				"put": opBody("Save UI settings"),
			},
			"/api/snippet": op("POST", "Render a request as curl/httpie/fetch/go/csharp code"),
		},
	})
}

func op(method, summary string) map[string]any {
	return map[string]any{lower(method): opBody(summary)}
}

func opBody(summary string) map[string]any {
	return map[string]any{
		"summary": summary,
		"responses": map[string]any{
			"200": map[string]any{"description": "OK"},
			"400": map[string]any{"description": "Structured error {error:{code,message}}"},
			"401": map[string]any{"description": "Missing or bad token"},
			"404": map[string]any{"description": "Not found"},
		},
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
