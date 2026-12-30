package format

import (
	"strings"
	"testing"
)

const commented = `# suite comment
version: 1
name: Users # trailing comment
scenarios:
  - name: Create
    steps:
      - name: Create user
        request:
          method: POST
          url: "{{baseUrl}}/users" # the endpoint
`

func TestSetYAMLPathPreservesComments(t *testing.T) {
	out, err := SetYAMLPath([]byte(commented),
		[]any{"scenarios", 0, "steps", 0, "request", "url"}, "{{baseUrl}}/v2/users")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"# suite comment", "# trailing comment", "/v2/users", "method: POST"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if strings.Index(s, "version:") > strings.Index(s, "name:") {
		t.Errorf("key order changed:\n%s", s)
	}
}

func TestSetYAMLPathCreatesKeys(t *testing.T) {
	out, err := SetYAMLPath([]byte(commented),
		[]any{"scenarios", 0, "steps", 0, "expect", "status"}, 201)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "status: 201") {
		t.Fatalf("not created:\n%s", out)
	}
}

func TestAppendAndDelete(t *testing.T) {
	out, err := AppendYAMLList([]byte(commented), []any{"scenarios"},
		map[string]any{"name": "Second", "steps": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "Second") || !strings.Contains(string(out), "# suite comment") {
		t.Fatalf("append:\n%s", out)
	}
	out, err = DeleteYAMLPath(out, []any{"scenarios", 1})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "Second") {
		t.Fatalf("delete failed:\n%s", out)
	}
}
