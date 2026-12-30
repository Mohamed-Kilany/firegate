# Definition Format Specification (v1, proposed)

## Workspace file: firegate.yaml

```yaml
version: 1
name: Shop API verification
defaults:
  timeoutMs: 10000
  headers: { Accept: application/json }
environments:
  local:   { baseUrl: http://localhost:8080 }
  staging: { baseUrl: https://staging.example.com }
  prod:    { baseUrl: https://api.example.com }
variables:            # workspace scope
  apiVersion: v1
```

Secrets are never written here: use `{{env.API_KEY}}` anywhere a value
is expected; the tool reads OS environment / local `.env` and masks them.

## Suite file: suites/users.yaml

```yaml
version: 1
name: Users
tags: [users, contract]
variables: { }              # suite scope
setup: [ ]                  # scenarios run once before the suite
teardown: [ ]               # scenarios run once after, even on failure
scenarios:
  - name: Create and fetch user
    tags: [smoke]
    variables: { }          # scenario scope
    data:                   # optional data-driven rows
      file: data/users.csv
    steps:
      - name: Create user
        request:
          method: POST
          url: "{{baseUrl}}/{{apiVersion}}/users"
          headers: { Authorization: "Bearer {{token}}" }
          query: { notify: "false" }
          body:             # JSON body (nested allowed); or bodyForm / bodyRaw / bodyFile
            name: "{{random.name}}"
            email: "{{random.email}}"
            role: tester
        expect:
          status: 201                 # or [200, 201] or "2xx"
          schema: schemas/user.json   # JSON Schema contract
          maxDurationMs: 2000
          headers:
            - { name: Content-Type, contains: application/json }
          json:
            - { path: $.name, equals: "{{random.name}}" }
            - { path: $.id, type: integer }
            - { path: $.email, matches: "^[^@]+@[^@]+$" }
            - { path: $.password, absent: true }
        extract:
          userId: $.id                # typed value saved for later steps
        retry: { attempts: 3, onStatus: [502, 503], delayMs: 500 }
        poll:                       # repeat until expectations pass
          timeoutMs: 30000
          intervalMs: 1000
        cleanup: false              # true = run even if scenario failed
```

## Rules

- Placeholders `{{name}}` resolve in url, headers, query, body,
  assertions, and extraction targets. Unknown name = hard error.
- Generators: `{{random.name|email|uuid|int|regex:[a-z]{8}}}`,
  `{{now}}`, `{{now+1h}}`, `{{timestamp}}`. Seeded by `--seed`.
- Assertion operators: equals, notEquals, contains, matches, type
  (string/integer/number/boolean/object/array/null), exists, absent,
  greaterThan, lessThan, count, each (apply rule to every item).
- Body kinds: `body` (JSON), `bodyForm` (urlencoded), `bodyMultipart`
  (fields + files), `bodyRaw` (text), `bodyFile` (path). One per step.
- Auth helpers: `auth: { type: bearer, token: "{{token}}" }`,
  `{ type: apiKey, header: X-Api-Key, value: "{{env.API_KEY}}" }`,
  `{ type: basic, username: ..., password: "{{env.PASS}}" }`,
  `{ type: oauth2ClientCredentials, tokenUrl: ..., clientId: ...,
     clientSecret: "{{env.SECRET}}", scope: ... }` (token cached).
- Flow: steps run in order; a failed expectation fails the step and,
  by default, the scenario (remaining steps skipped except cleanup).
  `continueOnFailure: true` overrides per scenario.
- Parallelism: suites/scenarios may run in parallel (`--parallel N`);
  variable scopes are isolated per scenario instance.
- Validation: `firegate validate` checks every file before any request:
  unknown keys, bad placeholders, missing schema/data files, literal
  secrets, duplicate names. Errors carry file and line.
