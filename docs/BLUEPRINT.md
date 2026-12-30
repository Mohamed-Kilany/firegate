# FireGate Successor — Blueprint

Status: M0 approved by Kilany 2026-12-30. All 19 decisions decided. Answers: new public repo, Apache-2.0, sole author Kilany, bench = any open free APIs. Build in progress by milestone.
Date: 2026-12-30. Owner: Mohamed Kilany. Prototype being replaced: `Mohamed-Kilany/FireGate` (private, C#/Reqnroll).

## 1. Purpose

A simple verification gate for API contracts and flows. A tester who writes
no code defines everything declaratively, runs one command (or clicks Run in
the embedded UI), and gets a trustworthy pass/fail with readable evidence.
If the contract or the flow breaks, the gate fails loudly and shows
expected vs actual. If it passes, the API can be trusted.

Non-goals: not a general Postman replacement, not a load tester, not a
mock server, not a scripting platform, no Cucumber/Gherkin, no cloud
account, no telemetry.

## 2. Product shape

One standalone binary per OS (Windows, macOS, Linux; amd64 + arm64).
Nothing to install: no SDK, no runtime, no Node, no database.

Two front doors, one engine:

- CLI gate: `firegate run [path] --env staging --report junit,html`
  Exit code 0 = gate passed, 1 = verification failed, 2 = usage/config error.
- Embedded web UI: `firegate ui` serves a Postman-like interface on
  localhost only. The UI edits the same files the CLI runs. Nothing lives
  only in the UI or in a database.

## 3. Source of truth: files

A workspace is a plain folder, friendly to git review:

```
my-api-tests/
  firegate.yaml          # workspace config + environments
  suites/
    users.yaml           # one suite = ordered scenarios
    auth.yaml
    orders.yaml
  schemas/
    user.json            # JSON Schema contracts
    error.json
  data/
    users.csv            # data-driven rows (csv/json/yaml)
  .firegate/             # local run history/reports (gitignored)
```

Rules:
- YAML is the definition format. JSON Schema files stay JSON.
- Every file carries `version: 1` so the format can evolve safely.
- The UI must preserve comments and key order when editing YAML
  (node-level editing, never blind re-serialisation).
- Secrets never live in these files. They come from environment variables
  or a local, gitignored `.env` file, referenced as `{{env.API_KEY}}`,
  and are masked in logs, UI, and reports.

## 4. Definition model

Hierarchy: Workspace → Suite → Scenario → Step (one HTTP request).

A step declares: request (method, url, headers, query, body), expectations
(status, schema, field/header/value assertions, duration budget), extraction
(values saved for later steps), and flow controls (retry/poll, skip
condition, cleanup). See FORMAT.md for the full specification and
`examples/` for a file per use case.

Variables: `{{name}}` placeholders resolved everywhere (url, headers,
query, body, assertions). Precedence, highest first: CLI `--var`,
extracted values, scenario variables, suite variables, environment
variables, workspace variables, generated values (`{{random.email}}`,
`{{now}}`, `{{uuid}}`). Unknown variables are a hard error with file/line,
never silently left as literal text.

Each request starts clean. Headers/body/parameters never leak from one
step to the next unless declared at suite/scenario level as defaults.
This fixes the prototype's biggest flow bug by design.

## 5. Verification power (what "gate" means)

- Status code (exact, list, or range).
- JSON Schema contract validation (draft 2020-12), strict mode available
  (`additionalProperties` enforced when the schema says so).
- Field assertions by JSONPath: equals, not-equals, contains, matches
  (regex), type, exists, absent, greater/less than, count, each-item rules.
- Header assertions, cookie assertions, body-contains, duration budget.
- Negative testing: error shape, error code, and message assertions.
- Every failure reports: step, request sent (secrets masked), response
  received, and each failed assertion as expected vs actual.

## 6. Flow power

- Extraction with real types (string/number/bool/object/list), chaining
  across steps (create → fetch → update → delete).
- Auth patterns without code: bearer token from a login step, API key
  header, basic auth, OAuth2 client-credentials helper.
- Polling until a condition holds (async jobs), with timeout and interval.
- Retry on transient status/network errors, declared per step or suite.
- Setup/teardown scenarios, cleanup steps that run even on failure.
- Data-driven scenarios from CSV/JSON/YAML rows.
- Pagination walk: follow `next` links collecting items until exhausted.
- File upload (multipart), form bodies, raw bodies, GraphQL-over-HTTP
  as a plain JSON body (no special engine needed in v1).
- Parallel suites/scenarios with isolated variable scopes; steps inside a
  scenario always run in order.

## 7. Engine architecture (Go)

Why Go: HTTP/JSON/files/local server are its home ground; trivial
cross-compilation; embedded UI assets via `embed`; easy concurrency;
fast iteration. No SSH/CDP/device complexity exists here to justify Rust.

Packages (planned, not yet created):
- `cmd/firegate` — CLI entry, subcommands run/ui/validate/init/import.
- `internal/format` — YAML model, loading, validation with file/line errors.
- `internal/vars` — variable scopes, placeholder resolution, generators.
- `internal/engine` — scenario/step execution, retry/poll, parallelism.
- `internal/httpc` — HTTP client, auth helpers, masking, timing.
- `internal/assert` — schema + field/header/duration assertions, diffs.
- `internal/report` — console, JUnit XML, HTML, JSON reporters.
- `internal/ui` — localhost server + embedded front-end, file editing API.
- `internal/importer` — Postman collection and OpenAPI import (later).

Dependencies kept minimal and boring: a YAML library with node support,
a JSON Schema validator, a JSONPath implementation. Everything else
standard library. No plugin system in v1; declarative only, no scripting.
That constraint is the product: if a check cannot be expressed
declaratively, it is a feature request for the tool, not code in the suite.

## 8. UI design

See UI.md. Summary: compact, enterprise, tool-like (Charles/Jira density,
not a marketing page, no slogans, no wasted space). Postman-familiar
layout: left tree (workspace/suites/scenarios/steps), centre request
builder with tabs (Params, Headers, Body, Assertions, Extract, Flow),
right/bottom response viewer with assertion results and diffs,
environment switcher and Run controls in a slim top bar. Light and dark.
Every edit writes the YAML file; a "view file" toggle shows the exact
YAML being produced so users learn the format by using the UI.

## 9. Use cases covered by example files

In `examples/` (each is a runnable definition once the engine exists):
1. Smoke/health check. 2. CRUD flow with extraction and cleanup.
3. Login + bearer token reuse. 4. OAuth2 client credentials.
5. Contract/schema strict validation. 6. Negative/error contract.
7. Pagination walk. 8. Async job polling. 9. Data-driven rows.
10. File upload + form. 11. Environments + secrets. 12. Retry/flaky.
13. Parallel suites + tags. 14. CI gate invocation and reports.
Later: Postman/OpenAPI import, WebSocket/SSE, client certificates,
proxy support, snapshot comparison.

## 10. Milestones

See TASKS.md for the full task list with acceptance criteria.
M0 Blueprint approval → M1 Format + validator → M2 Engine + CLI →
M3 Assertions + schema → M4 Variables/auth/data → M5 Reports + CI →
M6 Embedded UI (run/view) → M7 UI editor → M8 Importers →
M9 Hardening + cross-platform release → M10 Docs + examples polish.

## 11. Open questions for Kilany

1. Name: keep FireGate, or new name for the new tool?
2. Repository: new repo, or replace contents of the private FireGate repo?
   Public/open-source like CDPInterceptor, or private?
3. Licence if public (Apache-2.0 as with CDPInterceptor?).
4. Commit authorship convention (sole author Kilany, as CDPInterceptor?).
5. First real API to verify against during development (bench target).

## 12. Addendum 2026-12-30 (Kilany's decisions)

- Name: **FireGate**, binary `firegate`.
- Machine home: `<USERPROFILE>/.firegate` (Windows), `~/.firegate`
  (macOS/Linux) for settings, history, reports, logs, `session.json`.
- UI ambition raised: impressive, feature-full, Postman-class (see UI.md
  parity checklist), within compact enterprise density.
- Agent surface is a requirement, not an extra: documented local REST
  API with OpenAPI + `firegate mcp` MCP wrapper in the same binary,
  following the CDPInterceptor pattern (session.json token discovery).
- New milestone M7b — Agent API + MCP (after UI editor, before
  importers): API endpoints, OpenAPI, MCP tools/resources, README
  registration snippet, agent E2E test (an agent creates a suite,
  runs the gate, reads failures, fixes the suite — all via MCP).
