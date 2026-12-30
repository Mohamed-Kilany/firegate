package format

import (
	"fmt"
	"os"
	"path/filepath"
)

// Init scaffolds a new workspace in dir. Refuses to overwrite firegate.yaml.
func Init(dir, name string) error {
	if _, err := os.Stat(filepath.Join(dir, "firegate.yaml")); err == nil {
		return fmt.Errorf("%s already contains firegate.yaml", dir)
	}
	if name == "" {
		name = filepath.Base(dir)
	}
	files := map[string]string{
		"firegate.yaml": fmt.Sprintf(`version: 1
name: %s verification
defaults:
  timeoutMs: 10000
  headers: { Accept: application/json }
environments:
  local:   { baseUrl: http://localhost:8080 }
  staging: { baseUrl: https://staging.example.com }
variables:
  apiVersion: v1
`, name),
		"suites/smoke.yaml": `version: 1
name: Smoke
tags: [smoke]
scenarios:
  - name: Health endpoint is up
    steps:
      - name: GET health
        request: { method: GET, url: "{{baseUrl}}/health" }
        expect:
          status: 200
          maxDurationMs: 2000
          json:
            - { path: $.status, equals: ok }
`,
		"schemas/.gitkeep": "",
		"data/.gitkeep":    "",
		".env.example":     "# Copy to .env (gitignored) or export in your shell.\n# API_KEY=\n",
		".gitignore":       ".env\n.firegate/\nreports/\n",
		"README.md": `# API verification with FireGate

    firegate validate
    firegate run --env staging
    firegate ui

Suites live in suites/, contracts in schemas/, data rows in data/.
Secrets come from the environment: {{env.API_KEY}}.
`,
	}
	for rel, content := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}
