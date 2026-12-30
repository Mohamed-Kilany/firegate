package assert

import (
	"fmt"
	"strconv"
	"strings"
)

// Query evaluates the documented JSONPath subset:
// $  $.a.b  $.a[0]  $.a[*].id  $.a.*   and a trailing |count.
// Returns all matched values (empty slice = absent).
func Query(root any, path string) ([]any, error) {
	p := strings.TrimSpace(path)
	count := false
	if strings.HasSuffix(p, "|count") {
		count = true
		p = strings.TrimSpace(strings.TrimSuffix(p, "|count"))
	}
	if !strings.HasPrefix(p, "$") {
		return nil, fmt.Errorf("JSONPath must start with $: %q", path)
	}
	p = p[1:]
	current := []any{root}
	for len(p) > 0 {
		switch {
		case strings.HasPrefix(p, "."):
			p = p[1:]
			end := strings.IndexAny(p, ".[")
			var key string
			if end < 0 {
				key, p = p, ""
			} else {
				key, p = p[:end], p[end:]
			}
			if key == "" {
				return nil, fmt.Errorf("empty key in JSONPath %q", path)
			}
			var next []any
			for _, node := range current {
				if key == "*" {
					switch t := node.(type) {
					case map[string]any:
						for _, v := range t {
							next = append(next, v)
						}
					case []any:
						next = append(next, t...)
					}
					continue
				}
				if m, ok := node.(map[string]any); ok {
					if v, exists := m[key]; exists {
						next = append(next, v)
					}
				}
			}
			current = next
		case strings.HasPrefix(p, "["):
			end := strings.Index(p, "]")
			if end < 0 {
				return nil, fmt.Errorf("unterminated [ in JSONPath %q", path)
			}
			inner := strings.TrimSpace(p[1:end])
			p = p[end+1:]
			var next []any
			if inner == "*" {
				for _, node := range current {
					if arr, ok := node.([]any); ok {
						next = append(next, arr...)
					}
				}
			} else {
				idx, err := strconv.Atoi(inner)
				if err != nil {
					return nil, fmt.Errorf("bad index [%s] in JSONPath %q", inner, path)
				}
				for _, node := range current {
					if arr, ok := node.([]any); ok && idx >= 0 && idx < len(arr) {
						next = append(next, arr[idx])
					}
				}
			}
			current = next
		default:
			return nil, fmt.Errorf("unexpected %q in JSONPath %q", p, path)
		}
	}
	if count {
		// count of a single array = its length; else number of matches
		if len(current) == 1 {
			if arr, ok := current[0].([]any); ok {
				return []any{len(arr)}, nil
			}
		}
		return []any{len(current)}, nil
	}
	return current, nil
}

// SetPath sets a value at a simple $.a.b path (used by pagination merge).
func SetPath(root any, path string, value any) error {
	p := strings.TrimPrefix(strings.TrimSpace(path), "$")
	parts := strings.Split(strings.TrimPrefix(p, "."), ".")
	node := root
	for i, part := range parts {
		m, ok := node.(map[string]any)
		if !ok {
			return fmt.Errorf("cannot set %s: %q is not an object", path, part)
		}
		if i == len(parts)-1 {
			m[part] = value
			return nil
		}
		node = m[part]
	}
	return nil
}
