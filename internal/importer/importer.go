// Package importer converts Postman collections, OpenAPI documents,
// and curl commands into FireGate suites.
package importer

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/Mohamed-Kilany/firegate/internal/model"
	"gopkg.in/yaml.v3"
)

type File struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type Result struct {
	Files   []File   `json:"files"`
	Skipped []string `json:"skipped,omitempty"`
}

func Import(kind string, content []byte, name string) (*Result, error) {
	switch kind {
	case "postman":
		return importPostman(content)
	case "openapi":
		return importOpenAPI(content, name)
	case "curl":
		return importCurl(string(content), name)
	default:
		return nil, fmt.Errorf("unknown import kind %q (postman|openapi|curl)", kind)
	}
}

func suiteFile(suite model.Suite) (File, error) {
	data, err := yaml.Marshal(suite)
	if err != nil {
		return File{}, err
	}
	return File{Path: "suites/" + slug(suite.Name) + ".yaml", Content: string(data)}, nil
}

func slug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "imported"
	}
	return s
}

// ---- Postman collection v2.1 ----

type postmanCollection struct {
	Info struct {
		Name string `json:"name"`
	} `json:"info"`
	Item []postmanItem `json:"item"`
}

type postmanItem struct {
	Name    string        `json:"name"`
	Item    []postmanItem `json:"item"`
	Request *struct {
		Method string `json:"method"`
		Header []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"header"`
		URL  json.RawMessage `json:"url"`
		Body *struct {
			Mode string `json:"mode"`
			Raw  string `json:"raw"`
		} `json:"body"`
		Auth *struct {
			Type   string `json:"type"`
			Bearer []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			} `json:"bearer"`
		} `json:"auth"`
	} `json:"request"`
}

func importPostman(content []byte) (*Result, error) {
	var col postmanCollection
	if err := json.Unmarshal(content, &col); err != nil {
		return nil, fmt.Errorf("not a Postman collection JSON: %w", err)
	}
	name := col.Info.Name
	if name == "" {
		name = "Imported from Postman"
	}
	suite := model.Suite{Version: 1, Name: name, Tags: []string{"imported", "postman"}}
	var skipped []string
	var walk func(items []postmanItem, prefix string)
	walk = func(items []postmanItem, prefix string) {
		for _, item := range items {
			if len(item.Item) > 0 {
				walk(item.Item, prefix+item.Name+" / ")
				continue
			}
			if item.Request == nil {
				skipped = append(skipped, prefix+item.Name+" (no request)")
				continue
			}
			step := model.Step{Name: item.Name}
			step.Request.Method = strings.ToUpper(item.Request.Method)
			if step.Request.Method == "" {
				step.Request.Method = "GET"
			}
			step.Request.URL = postmanURL(item.Request.URL)
			if len(item.Request.Header) > 0 {
				step.Request.Headers = map[string]string{}
				for _, h := range item.Request.Header {
					step.Request.Headers[h.Key] = convertVars(h.Value)
				}
			}
			if item.Request.Body != nil && item.Request.Body.Raw != "" {
				var parsed any
				if json.Unmarshal([]byte(convertVars(item.Request.Body.Raw)), &parsed) == nil {
					step.Request.Body = parsed
				} else {
					raw := convertVars(item.Request.Body.Raw)
					step.Request.BodyRaw = &raw
				}
			}
			if item.Request.Auth != nil && item.Request.Auth.Type == "bearer" {
				for _, kv := range item.Request.Auth.Bearer {
					if kv.Key == "token" {
						step.Request.Auth = &model.Auth{Type: "bearer", Token: convertVars(kv.Value)}
					}
				}
			}
			step.Expect = &model.Expect{Status: "2xx"}
			suite.Scenarios = append(suite.Scenarios, model.Scenario{
				Name: prefix + item.Name, Steps: []model.Step{step},
			})
		}
	}
	walk(col.Item, "")
	if len(suite.Scenarios) == 0 {
		return nil, fmt.Errorf("no requests found in collection")
	}
	f, err := suiteFile(suite)
	if err != nil {
		return nil, err
	}
	return &Result{Files: []File{f}, Skipped: skipped}, nil
}

func postmanURL(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return convertVars(s)
	}
	var obj struct {
		Raw string `json:"raw"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return convertVars(obj.Raw)
	}
	return ""
}

// Postman {{var}} already matches FireGate syntax; leave as-is.
func convertVars(s string) string { return s }

// ---- OpenAPI 3 ----

func importOpenAPI(content []byte, name string) (*Result, error) {
	var doc map[string]any
	if err := json.Unmarshal(content, &doc); err != nil {
		if err := yaml.Unmarshal(content, &doc); err != nil {
			return nil, fmt.Errorf("not an OpenAPI JSON/YAML document")
		}
	}
	doc = normalize(doc).(map[string]any)
	info, _ := doc["info"].(map[string]any)
	title, _ := info["title"].(string)
	if name == "" {
		name = title
	}
	if name == "" {
		name = "Imported from OpenAPI"
	}
	baseURL := "{{baseUrl}}"
	if servers, ok := doc["servers"].([]any); ok && len(servers) > 0 {
		if first, ok := servers[0].(map[string]any); ok {
			if u, ok := first["url"].(string); ok && u != "" {
				baseURL = u
			}
		}
	}
	paths, _ := doc["paths"].(map[string]any)
	if len(paths) == 0 {
		return nil, fmt.Errorf("no paths in OpenAPI document")
	}
	suite := model.Suite{Version: 1, Name: name, Tags: []string{"imported", "openapi", "contract"}}
	var skipped []string
	pathNames := make([]string, 0, len(paths))
	for p := range paths {
		pathNames = append(pathNames, p)
	}
	sort.Strings(pathNames)
	methods := []string{"get", "post", "put", "patch", "delete"}
	for _, p := range pathNames {
		ops, _ := paths[p].(map[string]any)
		for _, m := range methods {
			opRaw, ok := ops[m]
			if !ok {
				continue
			}
			op, _ := opRaw.(map[string]any)
			summary, _ := op["summary"].(string)
			if summary == "" {
				summary = strings.ToUpper(m) + " " + p
			}
			// path params {id} -> {{id}} variable (tester supplies value)
			urlPath := regexp.MustCompile(`\{([^}]+)\}`).ReplaceAllString(p, "{{$1}}")
			step := model.Step{Name: summary}
			step.Request.Method = strings.ToUpper(m)
			step.Request.URL = baseURL + urlPath
			// expected status: smallest 2xx declared, else 2xx
			status := any("2xx")
			if responses, ok := op["responses"].(map[string]any); ok {
				best := 999
				for code := range responses {
					var n int
					if _, err := fmt.Sscanf(code, "%d", &n); err == nil && n >= 200 && n < 300 && n < best {
						best = n
					}
				}
				if best != 999 {
					status = best
				}
			}
			step.Expect = &model.Expect{Status: status}
			suite.Scenarios = append(suite.Scenarios, model.Scenario{Name: summary, Steps: []model.Step{step}})
		}
	}
	if len(suite.Scenarios) == 0 {
		return nil, fmt.Errorf("no operations found in OpenAPI document")
	}
	f, err := suiteFile(suite)
	if err != nil {
		return nil, err
	}
	return &Result{Files: []File{f}, Skipped: skipped}, nil
}

func normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range t {
			out[k] = normalize(x)
		}
		return out
	case map[any]any:
		out := map[string]any{}
		for k, x := range t {
			out[fmt.Sprintf("%v", k)] = normalize(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = normalize(x)
		}
		return out
	default:
		return v
	}
}

// ---- curl ----

func importCurl(cmd, name string) (*Result, error) {
	if name == "" {
		name = "Imported from curl"
	}
	tokens := shellSplit(strings.ReplaceAll(cmd, "\\\n", " "))
	step := model.Step{Name: name}
	step.Request.Method = "GET"
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		next := func() string {
			if i+1 < len(tokens) {
				i++
				return tokens[i]
			}
			return ""
		}
		switch {
		case t == "curl":
		case t == "-X" || t == "--request":
			step.Request.Method = strings.ToUpper(next())
		case t == "-H" || t == "--header":
			h := next()
			if k, v, ok := strings.Cut(h, ":"); ok {
				if step.Request.Headers == nil {
					step.Request.Headers = map[string]string{}
				}
				step.Request.Headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		case t == "-d" || t == "--data" || t == "--data-raw" || t == "--data-binary":
			data := next()
			var parsed any
			if json.Unmarshal([]byte(data), &parsed) == nil {
				step.Request.Body = parsed
			} else {
				step.Request.BodyRaw = &data
			}
			if step.Request.Method == "GET" {
				step.Request.Method = "POST"
			}
		case t == "-u" || t == "--user":
			cred := next()
			user, pass, _ := strings.Cut(cred, ":")
			step.Request.Auth = &model.Auth{Type: "basic", Username: user, Password: pass}
		case strings.HasPrefix(t, "-"):
			// unknown flag: skip its value if it looks like one
			if i+1 < len(tokens) && !strings.HasPrefix(tokens[i+1], "-") && !strings.HasPrefix(tokens[i+1], "http") {
				i++
			}
		case strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://"):
			step.Request.URL = t
		}
	}
	if step.Request.URL == "" {
		return nil, fmt.Errorf("no URL found in curl command")
	}
	step.Expect = &model.Expect{Status: "2xx"}
	suite := model.Suite{
		Version: 1, Name: name, Tags: []string{"imported", "curl"},
		Scenarios: []model.Scenario{{Name: name, Steps: []model.Step{step}}},
	}
	f, err := suiteFile(suite)
	if err != nil {
		return nil, err
	}
	return &Result{Files: []File{f}}, nil
}

func shellSplit(s string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote = c
		case c == ' ' || c == '\t' || c == '\n':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
