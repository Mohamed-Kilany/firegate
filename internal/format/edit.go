package format

import (
	"bytes"
	"fmt"
	"strconv"

	"gopkg.in/yaml.v3"
)

// SetYAMLPath sets a value at a path of map keys (string) and list
// indexes (int) in a YAML document, preserving comments and key order
// of everything untouched. Missing map keys are created.
func SetYAMLPath(content []byte, path []any, value any) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		doc.Content = append(doc.Content, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
	}
	node := doc.Content[0]
	for i, seg := range path {
		last := i == len(path)-1
		switch key := seg.(type) {
		case string:
			if node.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("path %v: expected mapping at %q", path, key)
			}
			child := mapChild(node, key)
			if child == nil {
				k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
				v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				if last {
					v = valueNode(value)
				}
				node.Content = append(node.Content, k, v)
				child = v
			} else if last {
				replaceNode(child, valueNode(value))
			}
			node = child
		case int:
			if node.Kind != yaml.SequenceNode {
				return nil, fmt.Errorf("path %v: expected list at index %d", path, key)
			}
			if key < 0 || key >= len(node.Content) {
				return nil, fmt.Errorf("path %v: index %d out of range", path, key)
			}
			if last {
				replaceNode(node.Content[key], valueNode(value))
			}
			node = node.Content[key]
		default:
			return nil, fmt.Errorf("bad path segment %T", seg)
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	_ = enc.Close()
	return buf.Bytes(), nil
}

// AppendYAMLList appends a value to the list at path (creating it).
func AppendYAMLList(content []byte, path []any, value any) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		doc.Content = append(doc.Content, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
	}
	node := doc.Content[0]
	for _, seg := range path {
		key, ok := seg.(string)
		if !ok {
			return nil, fmt.Errorf("append path segments must be keys")
		}
		child := mapChild(node, key)
		if child == nil {
			k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
			v := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			node.Content = append(node.Content, k, v)
			child = v
		}
		node = child
	}
	if node.Kind != yaml.SequenceNode {
		// empty/null node becomes a list
		node.Kind = yaml.SequenceNode
		node.Tag = "!!seq"
		node.Value = ""
		node.Content = nil
	}
	node.Content = append(node.Content, valueNode(value))
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	_ = enc.Close()
	return buf.Bytes(), nil
}

// DeleteYAMLPath removes a map key or list element at path.
func DeleteYAMLPath(content []byte, path []any) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || len(path) == 0 {
		return content, nil
	}
	node := doc.Content[0]
	for _, seg := range path[:len(path)-1] {
		switch key := seg.(type) {
		case string:
			node = mapChild(node, key)
		case int:
			if node.Kind == yaml.SequenceNode && key >= 0 && key < len(node.Content) {
				node = node.Content[key]
			} else {
				node = nil
			}
		}
		if node == nil {
			return content, nil
		}
	}
	switch key := path[len(path)-1].(type) {
	case string:
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				node.Content = append(node.Content[:i], node.Content[i+2:]...)
				break
			}
		}
	case int:
		if node.Kind == yaml.SequenceNode && key >= 0 && key < len(node.Content) {
			node.Content = append(node.Content[:key], node.Content[key+1:]...)
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	_ = enc.Close()
	return buf.Bytes(), nil
}

func mapChild(node *yaml.Node, key string) *yaml.Node {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func replaceNode(dst, src *yaml.Node) {
	comment := dst.HeadComment
	line := dst.LineComment
	*dst = *src
	if dst.HeadComment == "" {
		dst.HeadComment = comment
	}
	if dst.LineComment == "" {
		dst.LineComment = line
	}
}

func valueNode(v any) *yaml.Node {
	switch t := v.(type) {
	case string:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: t}
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(t)}
	case int:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(t)}
	case int64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(t, 10)}
	case float64:
		if t == float64(int64(t)) {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(int64(t), 10)}
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(t, 'f', -1, 64)}
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	case map[string]any:
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, k := range sortedMapKeys(t) {
			n.Content = append(n.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
				valueNode(t[k]))
		}
		return n
	case []any:
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, x := range t {
			n.Content = append(n.Content, valueNode(x))
		}
		return n
	default:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: fmt.Sprintf("%v", t)}
	}
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// stable insertion sort (small maps)
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
