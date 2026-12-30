package importer

import (
	"strings"
	"testing"
)

func TestImportPostman(t *testing.T) {
	col := `{"info":{"name":"Shop"},"item":[
		{"name":"Users","item":[
			{"name":"List users","request":{"method":"GET","url":{"raw":"{{baseUrl}}/users"}}},
			{"name":"Create","request":{"method":"POST","url":"{{baseUrl}}/users",
			 "header":[{"key":"Content-Type","value":"application/json"}],
			 "body":{"mode":"raw","raw":"{\"name\":\"Alice\"}"}}}
		]}]}`
	res, err := Import("postman", []byte(col), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 1 || res.Files[0].Path != "suites/shop.yaml" {
		t.Fatalf("files: %+v", res.Files)
	}
	content := res.Files[0].Content
	for _, want := range []string{"List users", "Create", "version: 1"} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q:\n%s", want, content)
		}
	}
}

func TestImportOpenAPI(t *testing.T) {
	doc := `{"openapi":"3.0.0","info":{"title":"Shop API"},
		"servers":[{"url":"https://api.example.com"}],
		"paths":{"/users":{"get":{"summary":"List users","responses":{"200":{}}},
		 "post":{"summary":"Create user","responses":{"201":{}}}},
		 "/users/{id}":{"get":{"summary":"Get user","responses":{"200":{}}}}}}`
	res, err := Import("openapi", []byte(doc), "")
	if err != nil {
		t.Fatal(err)
	}
	content := res.Files[0].Content
	for _, want := range []string{"List users", "Create user", "Get user", "{{id}}", "201"} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q:\n%s", want, content)
		}
	}
}

func TestImportCurl(t *testing.T) {
	res, err := Import("curl", []byte(
		`curl -X POST https://api.example.com/users -H "Authorization: Bearer {{token}}" -d '{"name":"Alice"}'`), "")
	if err != nil {
		t.Fatal(err)
	}
	content := res.Files[0].Content
	for _, want := range []string{"POST", "api.example.com/users", "Alice"} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q:\n%s", want, content)
		}
	}
}
