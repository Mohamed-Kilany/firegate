# Decision Log

Each decision: what, why, alternatives rejected, date, status.
Status values: decided (Kilany), proposed (Mohsen, awaiting approval).

## D1. Replace, do not harden, the prototype — decided 2026-12-30
The C#/Reqnroll FireGate proved the use case but lacks assertions,
environments, reporting, and correct flow semantics, and carries bugs
(state leakage, string-only extraction, fragile schema paths). A new tool
serving the same purpose is cheaper than repairing it.

## D2. Standalone OS binary, nothing to install — decided 2026-12-30
Testers must not need an SDK, runtime, or project setup. Same principle
Kilany set for CDPInterceptor: prerequisites scare testers away.

## D3. No Cucumber/Gherkin at all — decided 2026-12-30
Feature-file syntax is explicitly unwanted. Definitions are declarative
data, not prose steps.

## D4. Go, not Rust — decided 2026-12-30 (M0 approval), Kilany leaning yes 2026-12-30
No SSH/CDP/device protocol or memory-critical path exists here. Go gives
stdlib HTTP, embedded assets, trivial cross-compilation, easy
concurrency, faster iteration. Rust's strengths are not needed.

## D5. Files are the source of truth; UI edits files — decided 2026-12-30 (M0 approval)
Postman's failure as a gate is definitions trapped in a cloud/database.
YAML files in git are reviewable, diffable, CI-runnable. The embedded UI
is an editor/runner over those files; it owns no hidden state.

## D6. YAML definition format, versioned — decided 2026-12-30 (M0 approval)
Readable, commentable, familiar to testers from CI files. `version: 1`
in every file. JSON rejected as primary format (no comments, noisy);
custom DSL rejected (learning curve, tooling burden); TOML rejected
(awkward for nested step lists).

## D7. Declarative only, no scripting/plugins in v1 — decided 2026-12-30 (M0 approval)
No JavaScript/Python snippets in suites. If a check cannot be expressed
declaratively, the tool grows a declarative feature. Keeps suites safe,
reviewable, and truly no-code. Revisit only with real demand.

## D8. Each request starts clean — decided 2026-12-30 (M0 approval)
No header/body/parameter leakage between steps. Shared values are
declared explicitly as suite/scenario defaults. Direct fix for the
prototype's worst flow bug.

## D9. Secrets from environment, masked everywhere — decided 2026-12-30 (M0 approval)
`{{env.NAME}}` references; values from OS env or gitignored `.env`.
Masked in console, UI, and all reports. The prototype committed an API
key in a feature file; the new tool makes that impossible by design
(validator warns on literal Authorization/api-key values).

## D10. JSON Schema draft 2020-12 for contracts — decided 2026-12-30 (M0 approval)
Current standard; strictness is the schema author's choice
(`additionalProperties: false` etc.), tool reports violations precisely.

## D11. JSONPath subset for assertions/extraction — decided 2026-12-30 (M0 approval)
`$.data.items[0].id`, wildcards `[*]`, filters only if needed later.
Full JSONPath dialects differ; a documented subset avoids surprises.

## D12. Exit codes and reports are first-class — decided 2026-12-30 (M0 approval)
0 pass / 1 verification failed / 2 config-usage error. Console, JUnit
XML (CI), HTML (humans), JSON (tooling) from one result model.

## D13. UI: compact enterprise, Postman-familiar, localhost only — decided 2026-12-30 (M0 approval)
Charles/Jira density per Kilany's established taste: icon rail with
hover text, hairline borders, no slogans/subtitles/gradients, light+dark.
Binds 127.0.0.1, per-session token, never exposed on the network.

## D14. UI edits preserve YAML comments and order — decided 2026-12-30 (M0 approval)
Node-level YAML editing. Blind re-serialisation would destroy the
git-review value of the files and user trust in the UI.

## D15. Deterministic runs on request — decided 2026-12-30 (M0 approval)
`--seed` makes random generators reproducible; every report records the
seed and generated values so failures can be replayed exactly.

## D16. Importers after the core gate works — decided 2026-12-30 (M0 approval)
Postman collection and OpenAPI import are adoption features, not core.
They land in M8, after engine/UI/reporting prove themselves.

## D17. Name stays FireGate; machine home is ~/.firegate — decided 2026-12-30
Binary `firegate` (firegate.exe on Windows). Per-machine state lives in
`<USERPROFILE>/.firegate` on Windows, `~/.firegate` elsewhere: settings,
run history, reports, UI session/token discovery (`session.json`),
imported collections cache, logs. Workspace definition files stay in the
user's project folder (git); `.firegate` holds only machine-local state,
never the source of truth for suites.

## D18. UI must be impressive and feature-full, Postman-class — decided 2026-12-30
Not a minimal viewer. Target parity with what testers actually use in
Postman, adapted to the gate: collections tree, multi-tab requests,
history, environments, variables, auth types, cookies manager, console,
code-snippet export (curl etc.), import/export, search, command palette,
keyboard shortcuts, themes, settings (proxy, certificates, timeouts).
Still compact enterprise density, still files as source of truth.

## D19. Clear local API + MCP wrapper for agents — decided 2026-12-30
Same pattern proven in CDPInterceptor: the binary serves a documented
local REST API (health, OpenAPI, workspace/suite CRUD, validate, run,
results, reports; structured errors; token via session.json in
~/.firegate) and an MCP wrapper in the same binary (`firegate mcp`,
stdio) exposing agent-shaped tools and resources, with the registration
snippet in the README. Agents are first-class users, like humans.
