// Package assert evaluates expectations against a response.
package assert

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Mohamed-Kilany/firegate/internal/model"
	"github.com/Mohamed-Kilany/firegate/internal/vars"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

type Result struct {
	Description string `json:"description"`
	Passed      bool   `json:"passed"`
	Expected    string `json:"expected,omitempty"`
	Actual      string `json:"actual,omitempty"`
}

type Response struct {
	Status   int
	Header   http.Header
	Cookies  []*http.Cookie
	Body     []byte
	JSON     any // parsed if JSON, else nil
	Duration time.Duration
}

// Check evaluates all expectations; schemaRoot resolves schema paths.
func Check(exp *model.Expect, resp *Response, scope *vars.Scope, schemaRoot string) []Result {
	if exp == nil {
		return nil
	}
	var results []Result
	if exp.Status != nil {
		results = append(results, checkStatus(exp.Status, resp.Status, scope))
	}
	if exp.MaxDurationMs > 0 {
		pass := resp.Duration <= time.Duration(exp.MaxDurationMs)*time.Millisecond
		results = append(results, Result{
			Description: fmt.Sprintf("duration <= %dms", exp.MaxDurationMs),
			Passed:      pass,
			Expected:    fmt.Sprintf("<= %dms", exp.MaxDurationMs),
			Actual:      fmt.Sprintf("%dms", resp.Duration.Milliseconds()),
		})
	}
	if exp.Schema != "" {
		results = append(results, checkSchema(exp.Schema, resp, schemaRoot)...)
	}
	for _, h := range exp.Headers {
		results = append(results, checkHeader("header", h, resp.Header.Get(h.Name), headerExists(resp.Header, h.Name), scope))
	}
	for _, c := range exp.Cookies {
		val, exists := "", false
		for _, ck := range resp.Cookies {
			if ck.Name == c.Name {
				val, exists = ck.Value, true
			}
		}
		results = append(results, checkHeader("cookie", c, val, exists, scope))
	}
	if exp.BodyContains != "" {
		want, err := resolveStr(exp.BodyContains, scope)
		pass := err == nil && strings.Contains(string(resp.Body), want)
		results = append(results, Result{Description: "body contains", Passed: pass, Expected: want, Actual: truncate(string(resp.Body), 200)})
	}
	for _, a := range exp.JSON {
		results = append(results, checkJSON(a, resp.JSON, scope)...)
	}
	return results
}

func headerExists(h http.Header, name string) bool {
	_, ok := h[http.CanonicalHeaderKey(name)]
	return ok
}

func checkStatus(spec any, actual int, scope *vars.Scope) Result {
	resolved, err := scope.ResolveValue(spec)
	desc := "status"
	if err != nil {
		return Result{Description: desc, Passed: false, Expected: fmt.Sprintf("%v", spec), Actual: err.Error()}
	}
	pass := false
	switch t := resolved.(type) {
	case int:
		pass = actual == t
	case int64:
		pass = int64(actual) == t
	case float64:
		pass = actual == int(t)
	case string:
		if strings.HasSuffix(t, "xx") && len(t) == 3 {
			pass = actual/100 == int(t[0]-'0')
		} else if n, e := strconv.Atoi(t); e == nil {
			pass = actual == n
		}
	case []any:
		for _, x := range t {
			if checkStatus(x, actual, scope).Passed {
				pass = true
			}
		}
	}
	return Result{Description: desc, Passed: pass, Expected: describeStatus(resolved), Actual: strconv.Itoa(actual)}
}

func describeStatus(v any) string {
	if arr, ok := v.([]any); ok {
		parts := make([]string, len(arr))
		for i, x := range arr {
			parts[i] = vars.Stringify(x)
		}
		return "one of [" + strings.Join(parts, ", ") + "]"
	}
	return vars.Stringify(v)
}

func checkSchema(schemaPath string, resp *Response, root string) []Result {
	desc := "schema " + schemaPath
	data, err := os.ReadFile(filepath.Join(root, schemaPath))
	if err != nil {
		return []Result{{Description: desc, Passed: false, Actual: "cannot read schema: " + err.Error()}}
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	var schemaDoc any
	if err := json.Unmarshal(data, &schemaDoc); err != nil {
		return []Result{{Description: desc, Passed: false, Actual: "invalid schema JSON: " + err.Error()}}
	}
	if err := c.AddResource(schemaPath, schemaDoc); err != nil {
		return []Result{{Description: desc, Passed: false, Actual: err.Error()}}
	}
	sch, err := c.Compile(schemaPath)
	if err != nil {
		return []Result{{Description: desc, Passed: false, Actual: "schema compile: " + err.Error()}}
	}
	if resp.JSON == nil {
		return []Result{{Description: desc, Passed: false, Actual: "response body is not JSON"}}
	}
	if err := sch.Validate(resp.JSON); err != nil {
		var results []Result
		if ve, ok := err.(*jsonschema.ValidationError); ok {
			collectSchemaErrors(ve, &results, desc)
		} else {
			results = append(results, Result{Description: desc, Passed: false, Actual: err.Error()})
		}
		return results
	}
	return []Result{{Description: desc, Passed: true}}
}

func collectSchemaErrors(ve *jsonschema.ValidationError, out *[]Result, desc string) {
	if len(ve.Causes) == 0 {
		loc := "/" + strings.Join(ve.InstanceLocation, "/")
		*out = append(*out, Result{
			Description: desc,
			Passed:      false,
			Expected:    fmt.Sprintf("%v", ve.ErrorKind),
			Actual:      "at " + loc,
		})
		return
	}
	for _, cause := range ve.Causes {
		collectSchemaErrors(cause, out, desc)
	}
}

func resolveStr(s string, scope *vars.Scope) (string, error) {
	v, err := scope.ResolveString(s)
	if err != nil {
		return "", err
	}
	return vars.Stringify(v), nil
}

func checkHeader(kind string, h model.HeaderAssert, actual string, exists bool, scope *vars.Scope) Result {
	desc := fmt.Sprintf("%s %s", kind, h.Name)
	switch {
	case h.Absent:
		return Result{Description: desc + " absent", Passed: !exists, Expected: "absent", Actual: actual}
	case h.Exists != nil:
		return Result{Description: desc + " exists", Passed: exists == *h.Exists, Expected: fmt.Sprintf("exists=%v", *h.Exists), Actual: actual}
	case h.Equals != nil:
		want, err := scope.ResolveValue(h.Equals)
		if err != nil {
			return Result{Description: desc, Passed: false, Actual: err.Error()}
		}
		return Result{Description: desc, Passed: exists && actual == vars.Stringify(want), Expected: vars.Stringify(want), Actual: actual}
	case h.Contains != "":
		want, err := resolveStr(h.Contains, scope)
		return Result{Description: desc + " contains", Passed: err == nil && exists && strings.Contains(actual, want), Expected: want, Actual: actual}
	case h.Matches != "":
		re, err := regexp.Compile(h.Matches)
		return Result{Description: desc + " matches", Passed: err == nil && exists && re.MatchString(actual), Expected: h.Matches, Actual: actual}
	default:
		return Result{Description: desc + " exists", Passed: exists, Expected: "present", Actual: actual}
	}
}

func checkJSON(a model.JSONAssert, root any, scope *vars.Scope) []Result {
	matches, err := Query(root, a.Path)
	if err != nil {
		return []Result{{Description: a.Path, Passed: false, Actual: err.Error()}}
	}
	if a.Each != nil {
		if len(matches) == 0 {
			return []Result{{Description: a.Path + " each", Passed: false, Expected: "array present", Actual: "absent"}}
		}
		arr, ok := matches[0].([]any)
		if !ok {
			return []Result{{Description: a.Path + " each", Passed: false, Expected: "array", Actual: typeName(matches[0])}}
		}
		var results []Result
		for i, item := range arr {
			sub := *a.Each
			// each.path is evaluated relative to the item: $.id means item.id
			for _, r := range checkJSON(sub, item, scope) {
				r.Description = fmt.Sprintf("%s[%d] %s", a.Path, i, strings.TrimPrefix(r.Description, "$"))
				results = append(results, r)
			}
		}
		if len(arr) == 0 {
			results = append(results, Result{Description: a.Path + " each", Passed: true, Actual: "empty array (vacuous)"})
		}
		return results
	}

	desc := a.Path
	present := len(matches) > 0
	var actual any
	if present {
		actual = matches[0]
		if len(matches) > 1 {
			actual = matches
		}
	}
	actualStr := "absent"
	if present {
		actualStr = describeValue(actual)
	}
	fail := func(op, expected string) []Result {
		return []Result{{Description: desc + " " + op, Passed: false, Expected: expected, Actual: actualStr}}
	}
	pass := func(op, expected string) []Result {
		return []Result{{Description: desc + " " + op, Passed: true, Expected: expected, Actual: actualStr}}
	}

	switch {
	case a.Absent:
		if !present {
			return pass("absent", "absent")
		}
		return fail("absent", "absent")
	case a.Exists != nil:
		if present == *a.Exists {
			return pass("exists", fmt.Sprintf("exists=%v", *a.Exists))
		}
		return fail("exists", fmt.Sprintf("exists=%v", *a.Exists))
	case a.Equals != nil:
		want, err := scope.ResolveValue(a.Equals)
		if err != nil {
			return fail("equals", err.Error())
		}
		if present && valuesEqual(actual, want) {
			return pass("equals", describeValue(want))
		}
		return fail("equals", describeValue(want))
	case a.NotEquals != nil:
		want, err := scope.ResolveValue(a.NotEquals)
		if err != nil {
			return fail("notEquals", err.Error())
		}
		if present && !valuesEqual(actual, want) {
			return pass("notEquals", describeValue(want))
		}
		return fail("notEquals", describeValue(want))
	case a.Contains != nil:
		want, err := scope.ResolveValue(a.Contains)
		if err != nil {
			return fail("contains", err.Error())
		}
		if present && containsValue(actual, want) {
			return pass("contains", describeValue(want))
		}
		return fail("contains", describeValue(want))
	case a.Matches != "":
		pattern, err := resolveStr(a.Matches, scope)
		if err != nil {
			return fail("matches", err.Error())
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return fail("matches", "invalid regex: "+err.Error())
		}
		if present && re.MatchString(vars.Stringify(actual)) {
			return pass("matches", pattern)
		}
		return fail("matches", pattern)
	case a.Type != "":
		if present && typeName(actual) == a.Type {
			return pass("type", a.Type)
		}
		return fail("type", a.Type)
	case a.Count != nil:
		n := -1
		if arr, ok := actual.([]any); ok {
			n = len(arr)
		} else if s, ok := actual.(string); ok {
			n = len([]rune(s))
		} else if m, ok := actual.(map[string]any); ok {
			n = len(m)
		}
		if present && n == *a.Count {
			return pass("count", strconv.Itoa(*a.Count))
		}
		return fail("count", strconv.Itoa(*a.Count))
	case a.GreaterThan != nil:
		want, err := scope.ResolveValue(a.GreaterThan)
		if err == nil && present && compare(actual, want) > 0 {
			return pass("greaterThan", describeValue(want))
		}
		return fail("greaterThan", describeValue(want))
	case a.LessThan != nil:
		want, err := scope.ResolveValue(a.LessThan)
		if err == nil && present && compare(actual, want) < 0 {
			return pass("lessThan", describeValue(want))
		}
		return fail("lessThan", describeValue(want))
	default:
		if present {
			return pass("exists", "present")
		}
		return fail("exists", "present")
	}
}

func valuesEqual(a, b any) bool {
	// numeric coercion: 1 == 1.0 == "1" when one side is numeric string from data rows
	if af, ok := toFloat(a); ok {
		if bf, ok := toFloat(b); ok {
			return af == bf
		}
	}
	if reflect.DeepEqual(normalize(a), normalize(b)) {
		return true
	}
	return vars.Stringify(a) == vars.Stringify(b) && (isScalar(a) && isScalar(b))
}

func normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range t {
			out[k] = normalize(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = normalize(x)
		}
		return out
	case int:
		return float64(t)
	case int64:
		return float64(t)
	default:
		return v
	}
}

func isScalar(v any) bool {
	switch v.(type) {
	case string, bool, int, int64, float64, nil:
		return true
	}
	return false
}

func containsValue(actual, want any) bool {
	switch t := actual.(type) {
	case string:
		return strings.Contains(t, vars.Stringify(want))
	case []any:
		for _, x := range t {
			if valuesEqual(x, want) {
				return true
			}
		}
	}
	return false
}

func compare(a, b any) int {
	af, aok := toFloat(a)
	bf, bok := toFloat(b)
	if aok && bok {
		switch {
		case af < bf:
			return -1
		case af > bf:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(vars.Stringify(a), vars.Stringify(b))
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case float64:
		return t, true
	case string:
		f, err := strconv.ParseFloat(t, 64)
		return f, err == nil
	}
	return 0, false
}

func typeName(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case int, int64:
		return "integer"
	case float64:
		if t == float64(int64(t)) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

func describeValue(v any) string {
	if v == nil {
		return "null"
	}
	if s, ok := v.(string); ok {
		return strconv.Quote(s)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return truncate(string(data), 300)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
