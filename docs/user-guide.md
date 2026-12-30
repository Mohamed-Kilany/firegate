# FireGate user guide

## 1. Create a workspace

```bash
firegate init my-api-tests
cd my-api-tests
```

You get `firegate.yaml` (environments), `suites/smoke.yaml`,
`schemas/`, `data/`. Edit the environments to point at your API.

## 2. Write a suite (or use the UI)

`firegate ui` opens the embedded interface: tree on the left, request
builder in the centre, response and assertion results on the right.
Every edit writes the YAML file. Prefer text? Edit the YAML directly;
the UI picks up external changes on reload. Both produce the same files.

Core ideas:

- **Scenario** = ordered steps. **Step** = one request + expectations.
- **Variables**: `{{baseUrl}}` from the environment, `{{env.API_KEY}}`
  from the OS environment/.env (masked everywhere), `{{random.email}}`
  generated (seeded with `--seed`), extracted values from earlier steps.
- **Expectations**: status, JSON Schema contract, field assertions,
  headers, duration. Failures always show expected vs actual.
- **Extract** saves typed values (`userId: $.id`) for later steps.
- Each request starts clean. Shared headers/auth go in suite `defaults`.

See [FORMAT.md](FORMAT.md) for the full reference and
[../examples](../examples) for one runnable file per use case:
smoke, CRUD flow, login/token, OAuth2, strict contract, negative/error,
pagination, async polling, data-driven, upload/form, retry.

## 3. Run the gate

```bash
firegate validate                       # check definitions first
firegate run --env staging              # whole gate
firegate run suites/users.yaml --env local
firegate run --tags smoke,contract --parallel 4
firegate run --env staging --report console,junit,html --report-dir reports
```

Exit codes: 0 passed, 1 verification failed, 2 config/usage error.
That is all CI needs — see [ci.md](ci.md).

## 4. Import what you already have

```bash
firegate import postman collection.json
firegate import openapi openapi.yaml
firegate import curl request.txt
```

Imported suites land in `suites/` as ordinary YAML you own and edit.
The import report lists anything skipped and why.

## 5. Coming from the old FireGate (SpecFlow/C#)

The prototype's feature files map directly: base URL/endpoint/headers/
body tables become the step's `request`, status/schema steps become
`expect`, extraction tables become `extract`, `{placeholder}` becomes
`{{placeholder}}`, random regex values become `{{random.regex:...}}`.
No step-definition code, no .NET project, and assertions the prototype
lacked (field values, headers, duration) are built in.

## Troubleshooting

- `unknown variable {{x}}` — define it in the environment, suite or
  scenario variables, extract it in an earlier step, or pass `--var x=...`.
- `environment variable X is not set` — export it or add it to `.env`
  (gitignored). Never commit secrets into suite files; the validator
  warns on literal secret-looking values.
- Schema failures list each violation with its JSON location.
- Reproduce a run exactly with the seed printed in its report:
  `firegate run --seed <seed>`.
