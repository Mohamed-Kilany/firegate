# Milestones and Tasks

Rule: no code before M0 approval. Each milestone ends with evidence
(tests + a runnable demo against a local stub API), not claims.

## M0 — Blueprint approval
- [x] Kilany reviews BLUEPRINT / DECISIONS / FORMAT / UI / examples
- [x] Decide open questions: name, repo, public/private, licence,
      authorship convention, bench API
- [x] Freeze format v1 scope for MVP (mark later features explicitly)
Acceptance: written approval; decisions log updated to "decided".

## M1 — Format and validator
- [x] Go module scaffold, CLI skeleton (run/ui/validate/init, --help)
- [x] YAML model for workspace/suite/scenario/step with node positions
- [x] Validator: unknown keys, placeholders, missing files, literal
      secrets, duplicate names — all with file/line errors
- [x] `firegate init` scaffolds a working example workspace
- [x] Unit tests: valid/invalid fixtures for every rule
Acceptance: `firegate validate` on examples/ passes; broken fixtures
fail with precise messages.

## M2 — Engine and CLI gate
- [x] HTTP execution: methods, headers, query, JSON/form/multipart/raw
      bodies, redirects, timeouts, timing
- [x] Step/scenario/suite execution order, failure semantics, cleanup
- [x] Console reporter: per-step result, expected vs actual, masked
      request/response evidence
- [x] Exit codes 0/1/2
Acceptance: examples 01/02/06/10 run against stub API; deliberate
contract break fails the gate with readable diff.

## M3 — Assertions and contracts
- [x] JSON Schema 2020-12 validation with precise violation paths
- [x] JSONPath subset + all assertion operators incl. each/count
- [x] Header/cookie/duration/body assertions
Acceptance: examples 05/06 pass; mutated payloads fail per-assertion.

## M4 — Variables, auth, data, flow
- [x] Variable scopes + precedence, generators with --seed
- [x] Typed extraction and chaining
- [x] Auth helpers: bearer, apiKey, basic, OAuth2 client credentials
- [x] Environments + secret masking everywhere
- [x] Data-driven rows (CSV/JSON/YAML), pagination walk
- [x] Retry and polling
Acceptance: examples 02/03/04/07/08/09/11 pass against stub API.

## M5 — Reports and CI
- [x] JUnit XML, HTML, JSON reporters from one result model
- [x] Tags selection, parallel suites/scenarios, --var overrides
- [x] CI recipes (GitHub Actions example), gate usage docs
Acceptance: failing suite produces correct JUnit + exit 1 in CI demo.

## M6 — Embedded UI: view and run
- [x] Localhost server, session token, embedded assets
- [x] Workspace tree, step viewer, response/assertion viewer
- [x] Run step/scenario/suite/all, environment switcher, live progress
- [x] Runs history + report export
Acceptance: full example workspace browsable and runnable from UI;
results identical to CLI.

## M7 — Embedded UI: editor
- [x] Request builder tabs, assertions/extract row builders, auth picker
- [ ] Variable autocomplete, validation inline, View-YAML toggle
- [x] Comment/order-preserving YAML writes; external edit live reload
Acceptance: create a new scenario entirely in UI; file diff is clean
and reviewable; CLI runs it unchanged.

## M8 — Importers (adoption)
- [x] Postman collection import → suites
- [x] OpenAPI import → contract suites (one scenario per operation)
Acceptance: imported suites validate and run; import report lists
anything skipped and why.

## M9 — Hardening and release
- [x] Cross-platform builds (Win/macOS/Linux, amd64/arm64), checksums
- [ ] Error-message audit, secret-leak audit, large-suite performance
- [ ] Release workflow, versioning, changelog
Acceptance: clean-machine test per OS: download, init, run, green.

## M10 — Docs and examples polish
- [x] User guide, format reference, cookbook per use case
- [x] Migration note from old FireGate feature files
Acceptance: a tester with no prior knowledge goes from download to a
passing gate on their own API using docs only.

## M7b — Agent API and MCP wrapper (added 2026-12-30)
- [x] Local REST API: health, OpenAPI, workspaces, suites/scenarios
      CRUD, validate, run (sync + async with polling), results,
      reports, environments; structured errors; pagination
- [x] Token auth + session.json discovery in ~/.firegate
- [x] `firegate mcp` stdio wrapper: tools (list/get/create/update
      suite, validate, run gate, get failures, get report) and
      resources (workspace, suites, last run); optional --start
- [x] README MCP registration snippet + docs/agent-api.md
Acceptance: an AI agent, via MCP only, creates a suite, runs the gate,
reads a deliberate failure, fixes the suite, and re-runs to green.

## Build notes (2026-12-30, Mohsen)
- M7: variable autocomplete and external-edit live reload not yet done
  (manual refresh button exists); validation issues show in the tree pane.
- M9: release workflow intentionally not created (repo/workflow steps are
  Kilany's); clean-machine test done on Linux only so far.
- Examples: 02-crud-flow gained a login setup and 10-upload-form a
  scenario variable so the whole workspace runs green standalone;
  data/upload.txt added as a plain-text payload (was referenced but
  missing; text so the public example workspace clones with no binary files).
