# FireGate in CI

FireGate is one binary; CI needs no SDK or runtime.

```bash
firegate validate
firegate run --env staging --report console,junit,html --report-dir reports
# exit 0 = gate passed, 1 = verification failed, 2 = config error
```

Secrets come from CI secret variables, referenced as `{{env.API_KEY}}`
in suites and masked in every report.

## GitHub Actions (example)

```yaml
name: API gate
on: [pull_request]
jobs:
  firegate:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Install FireGate
        run: |
          curl -fsSL -o firegate.tar.gz \
            https://github.com/Mohamed-Kilany/firegate/releases/latest/download/firegate_linux_amd64.tar.gz
          tar xzf firegate.tar.gz
      - name: Verify API contracts and flows
        env:
          API_KEY: ${{ secrets.API_KEY }}
        run: ./firegate run --env staging --report console,junit --report-dir reports
      - name: Publish JUnit results
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: firegate-reports
          path: reports/
```

The same shape works in GitLab CI, Azure Pipelines, and Jenkins:
download the binary, run the gate, publish `reports/firegate-junit.xml`.
