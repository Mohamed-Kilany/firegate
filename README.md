# FireGate

**API contract and flow verification gate. No code. No Gherkin.**

A tester defines everything declaratively in YAML files — requests,
expectations, contracts, extraction, flows — and FireGate verifies them
against a real API. One standalone binary per OS. Nothing to install:
no SDK, no runtime, no database, no account.

Three front doors, one engine:

- **CLI / CI gate** — `firegate run --env staging` with exit codes and
  JUnit/HTML/JSON reports.
- **Embedded UI** — `firegate ui` serves an APIDog-style interface on
  localhost (collection tree, request tabs, response below the request)
  that edits the same YAML files (comments and order preserved).
- **Agents** — a documented local REST API with OpenAPI, plus an MCP
  wrapper (`firegate mcp`) so AI agents can create suites, run the gate,
  read failures, and fix them.

Files are the source of truth. Suites live in your repo, diffable and
reviewable. Secrets come from the environment (`{{env.API_KEY}}`) and are
masked in every log, UI view, and report.

## Quick start

```bash
firegate init my-api-tests
cd my-api-tests
firegate validate
firegate run --env local
firegate ui
```

Or just double-click `firegate.exe` (equivalently, run bare `firegate`):
it opens the UI in your browser on the latest known workspace — the one
you last opened with `ui`/`run`/`validate`, remembered in
`~/.firegate/state.json`. If there is none, it uses the current folder
when that is inside a workspace, and otherwise creates a starter
workspace in `~/.firegate/workspace`. Use **Open** in the UI's tree pane
to switch to another workspace folder; FireGate remembers that too.

A suite is plain YAML:

```yaml
version: 1
name: Users
scenarios:
  - name: Create and fetch user
    steps:
      - name: Create user
        request:
          method: POST
          url: "{{baseUrl}}/users"
          headers: { Authorization: "Bearer {{env.API_TOKEN}}" }
          body: { name: "{{random.name}}", email: "{{random.email}}" }
        expect:
          status: 201
          schema: schemas/user.json
          json:
            - { path: $.name, equals: "{{random.name}}" }
        extract: { userId: $.id }
      - name: Fetch created user
        request: { method: GET, url: "{{baseUrl}}/users/{{userId}}" }
        expect:
          status: 200
          json:
            - { path: $.id, equals: "{{userId}}" }
```

## What it verifies

Status (exact/list/range), JSON Schema contracts (draft 2020-12),
field assertions by JSONPath (equals, contains, matches, type, count,
each, greater/less, exists/absent), headers, cookies, body, duration
budgets. Flows: typed extraction and chaining, auth helpers (bearer,
API key, basic, OAuth2 client credentials), polling, retry, pagination
walks, data-driven rows (CSV/JSON/YAML), file upload, setup/teardown,
cleanup steps, parallel suites/scenarios, tags, seeded random data.

Each request starts clean — headers and body never leak between steps
unless declared as defaults.

## CLI

```
firegate run [path] [--env NAME] [--tags a,b] [--var k=v] [--seed N]
                    [--parallel N] [--report console,junit,html,json]
                    [--report-dir DIR] [--fail-fast]
firegate validate [path]
firegate init [dir] [--name NAME]
firegate              open the UI on the latest known workspace
firegate ui [path] [--port N] [--no-open]
firegate mcp [--start] [--workspace DIR]
firegate import postman|openapi|curl <file> [--out DIR]
firegate version
```

Exit codes: `0` gate passed, `1` verification failed, `2` usage/config error.

## Agents (MCP)

Register FireGate with any MCP client:

```json
{
  "mcpServers": {
    "firegate": {
      "command": "firegate",
      "args": ["mcp", "--workspace", "/path/to/my-api-tests"]
    }
  }
}
```

Tools: `workspace_info`, `list_suites`, `get_suite`, `create_suite`,
`update_suite`, `delete_suite`, `validate`, `run_gate`, `get_failures`,
`get_report`, `list_environments`, `import`.
Resources: `firegate://workspace`, `firegate://suites`, `firegate://last-run`.

The same capabilities are available over the local REST API when the UI
server is running (`firegate ui` or `firegate mcp --start`): health and
OpenAPI are public on localhost; everything else needs the bearer token
in `~/.firegate/session.json`. See [docs/agent-api.md](docs/agent-api.md).

## Machine home

Per-machine state (settings, latest known workspace, run history, reports, logs, session token)
lives in `<USERPROFILE>\.firegate` on Windows, `~/.firegate` elsewhere.
Suite definitions never live there — they stay in your project.

## Docs

- [User guide](docs/user-guide.md)
- [Format reference](docs/FORMAT.md)
- [CI usage](docs/ci.md)
- [Agent API + MCP](docs/agent-api.md)
- [Blueprint and decisions](docs/BLUEPRINT.md) · [Decision log](docs/DECISIONS.md)
- [Example workspace](examples/) — one runnable file per use case.
  Demo it offline: `firegate stub` serves a local demo API, then
  `firegate run examples --env local --var baseUrl=http://127.0.0.1:8080`
  with `TEST_EMAIL`, `TEST_PASSWORD`, `CLIENT_ID`, `CLIENT_SECRET` set.

## Build from source

```bash
go build -o firegate ./cmd/firegate
go test ./...
./scripts/build-release.sh v0.2.0   # Windows/macOS/Linux, amd64+arm64, checksums
```

## Licence

Apache-2.0. Author: Mohamed Kilany.
