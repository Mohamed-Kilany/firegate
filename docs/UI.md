# Embedded UI Design (proposed)

Served by the binary itself (`firegate ui`), localhost only, session
token in the launch URL. No account, no cloud, no telemetry.
Design language: compact enterprise tool — Charles/Jira density,
hairline borders, 3px radius, restrained blue accent, lozenge badges,
light default + dark, no gradients/glow/slogans/subtitles. Icon rail
with hover text, per Kilany's established preference.

## Layout

```
┌──┬────────────────┬──────────────────────────────────┬──────────────┐
│▦ │ Workspace tree │ Step editor                      │ Response     │
│▶ │  suites        │  [POST ▾] {{baseUrl}}/users [Run]│  201 · 143ms │
│⚙ │   scenarios    │  Tabs: Params Headers Body       │  Assertions  │
│  │    steps       │        Assertions Extract Flow   │   ✓ status   │
│  │                │  ...                             │   ✓ schema   │
│  │                │                                  │   ✗ $.name   │
├──┴────────────────┴──────────────────────────────────┴──────────────┤
│ Env: staging ▾   Run suite   Run all   ● 12 passed  ✗ 1 failed   │
└───────────────────────────────────────────────────────────────────┘
```

- Left: workspace tree (suites → scenarios → steps) with pass/fail
  lozenges from the last run, search, tags filter, new/duplicate/delete.
- Centre: step editor. Method + URL bar, Run step. Tabs for Params,
  Headers, Body (JSON/form/multipart/raw with syntax highlighting),
  Assertions (row builder: path, operator, value; schema picker),
  Extract (name ← path rows), Flow (retry/poll/cleanup toggles).
  Auth helper picker. Variable autocomplete `{{...}}` showing scope
  and current value (secrets masked). "View YAML" toggle shows the
  exact file content this editor produces.
- Right: response viewer — status, duration, headers, pretty JSON with
  assertion results inline; failed assertions show expected vs actual
  diff; request actually sent (secrets masked); extracted values.
- Bottom bar: environment switcher, run suite/all, live progress,
  summary counts, report export (JUnit/HTML/JSON).
- Runs view: history of local runs, compare two runs, replay with seed.
- Environments view: edit firegate.yaml environments/variables;
  secret references shown masked, values never displayed.

## Behaviour rules

- Every edit saves to the YAML file immediately (comments/order kept);
  external file edits are picked up live (file watching) — UI and text
  editor can be used side by side.
- Validation errors appear inline with file/line before any run.
- Running from the UI uses the identical engine as the CLI; results
  are identical. The UI is never required for the gate.
- Keyboard-first: run step/scenario/suite, jump to step, toggle YAML.
- First-run experience: `firegate init` scaffolds a workspace with a
  working example suite; the UI opens on it, one click from a green run.

## Postman-parity checklist (Kilany, 2026-12-30)

Collections/suites tree with drag-reorder, duplicate, rename, delete;
multiple open request tabs; request history with replay; environments
and variable scopes editor; auth types (bearer, api key, basic, OAuth2
flows, digest later); cookies manager; console/log panel; code snippet
export (curl, HTTPie, fetch, Go, C#); import (Postman/OpenAPI/curl) and
export; global search + command palette; favourites; settings (proxy,
client certificates, TLS verification, timeouts, themes, font size);
keyboard shortcuts throughout; response visualisation (JSON tree, raw,
headers, cookies, timing breakdown, size); assertion results with
diffs; run dashboard with trends from local history in ~/.firegate.
Explicitly not copied from Postman: cloud sync/accounts, scripting
(declarative only), monitors/flows canvas, team workspaces.
