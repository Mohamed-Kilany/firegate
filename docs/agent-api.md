# FireGate for agents: REST API and MCP

Agents are first-class FireGate users. Two surfaces, same engine,
same files.

## MCP (recommended)

```json
{
  "mcpServers": {
    "firegate": {
      "command": "firegate",
      "args": ["mcp", "--workspace", "/path/to/workspace"]
    }
  }
}
```

Add `--start` to also serve the UI/REST API. Tools:

| Tool | Purpose |
|---|---|
| `workspace_info` | Name, environments, suite count, validation issues |
| `list_suites` | Suites with scenarios |
| `get_suite` | YAML content + parsed model + issues |
| `create_suite` / `update_suite` / `delete_suite` | Suite file CRUD (validated on write) |
| `validate` | Workspace validation with file/line issues |
| `run_gate` | Run the gate (`env`, `tags`, `suite`, `scenario`, `vars`, `seed`, `parallel`); returns summary + failures with expected vs actual |
| `get_failures` | Failures from the last run |
| `get_report` | `json` / `junit` / `html` report for a run |
| `list_environments` | Environments and variables |
| `import` | Postman / OpenAPI / curl → suites |

Resources: `firegate://workspace`, `firegate://suites`, `firegate://last-run`.

Typical agent loop: `create_suite` → `run_gate` → read `failures`
(expected vs actual, masked request/response) → `update_suite` →
`run_gate` to green. This loop is covered by an automated acceptance
test (`internal/mcp`).

## REST API

Start with `firegate ui` (or `firegate mcp --start`). Binds
127.0.0.1 only. Discovery: `~/.firegate/session.json` contains
`{url, token, workspace, pid, startedAt}`.

- Public: `GET /api/health`, `GET /api/openapi.json`
- Authenticated (`Authorization: Bearer <token>`): everything else.
- Errors are structured: `{"error":{"code":"...","message":"..."}}`.

Endpoints: `/api/workspace`, `/api/suites` (+ `/{file}` CRUD),
`/api/file`, `/api/edit` (comment/order-preserving YAML node edit),
`/api/validate`, `/api/run` (sync), `/api/runs` (async + history),
`/api/runs/{id}`, `/api/runs/{id}/report?format=json|junit|html`,
`/api/environments`, `/api/import`, `/api/settings`, `/api/snippet`.
Full contract: `GET /api/openapi.json`.

Secrets from `{{env.*}}` and extracted tokens are masked in every
response. Suite files on disk remain the source of truth; the API
never stores definitions anywhere else.
