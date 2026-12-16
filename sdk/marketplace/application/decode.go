package application

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
	strict "sigs.k8s.io/json"
)

const MaxDocument = 1 << 20

func Parse(raw []byte) (Template, error) {
	var t Template
	if err := Decode(raw, &t); err != nil {
		return Template{}, err
	}
	return t, t.Validate()
}

// Decode accepts one bounded JSON-compatible YAML document. Never echo scalar values.
func Decode(raw []byte, dest any) error {
	if len(raw) > MaxDocument || !utf8.Valid(raw) {
		return fmt.Errorf("invalid document size or encoding")
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var node yaml.Node
	if dec.Decode(&node) != nil || len(node.Content) != 1 || dec.Decode(&yaml.Node{}) != io.EOF {
		return fmt.Errorf("expected one YAML document")
	}
	if err := checkNode(node.Content[0], 0); err != nil {
		return err
	}
	var obj any
	if node.Decode(&obj) != nil {
		return fmt.Errorf("invalid object")
	}
	if err := shape(reflect.TypeOf(dest).Elem(), obj, "$"); err != nil {
		return err
	}
	data, err := json.Marshal(obj)
	if err != nil {
		return fmt.Errorf("unsupported value")
	}
	errs, err := strict.UnmarshalStrict(data, dest)
	if err != nil || len(errs) > 0 {
		return fmt.Errorf("invalid field or value type")
	}
	return nil
}
func checkNode(n *yaml.Node, depth int) error {
	invalid := func() error { return fmt.Errorf("line %d: invalid or ambiguous YAML", n.Line) }
	if depth > 32 || n.Anchor != "" || n.Alias != nil || n.Style&yaml.TaggedStyle != 0 {
		return invalid()
	}
	switch n.Tag {
	case "!!map":
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Tag != "!!str" || k.Value == "" || seen[k.Value] {
				return invalid()
			}
			seen[k.Value] = true
		}
	case "!!seq", "!!str", "!!null", "!!bool", "!!int":
	case "!!float":
		return invalid()
	default:
		return invalid()
	}
	for _, c := range n.Content {
		if err := checkNode(c, depth+1); err != nil {
			return err
		}
	}
	return nil
}
func field(f reflect.StructField) (string, bool) {
	name, opt, _ := strings.Cut(f.Tag.Get("json"), ",")
	return name, opt == "omitempty"
}
func shape(t reflect.Type, x any, path string) error {
	if t.Kind() == reflect.Pointer {
		if x == nil {
			return nil
		}
		t = t.Elem()
	}
	invalid := func() error { return fmt.Errorf("%s: invalid %s", path, t) }
	if x == nil {
		return invalid()
	}
	switch t.Kind() {
	case reflect.Struct:
		obj, ok := x.(map[string]any)
		if !ok {
			return invalid()
		}
		count := 0
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, opt := field(f)
			value, exists := obj[name]
			if !exists {
				if opt {
					continue
				}
				return fmt.Errorf("%s.%s: required", path, name)
			}
			count++
			if err := shape(f.Type, value, path+"."+name); err != nil {
				return err
			}
		}
		if count != len(obj) {
			return fmt.Errorf("%s: unknown field", path)
		}
	case reflect.Slice:
		a, ok := x.([]any)
		if !ok {
			return invalid()
		}
		for i, v := range a {
			if err := shape(t.Elem(), v, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		m, ok := x.(map[string]any)
		if !ok {
			return invalid()
		}
		for _, v := range m {
			if err := shape(t.Elem(), v, path+".*"); err != nil {
				return err
			}
		}
	case reflect.String:
		if _, ok := x.(string); !ok {
			return invalid()
		}
	case reflect.Bool:
		if _, ok := x.(bool); !ok {
			return invalid()
		}
	case reflect.Int:
		if _, ok := x.(int); !ok {
			return invalid()
		}
	}
	return nil
}
func canonical(x any) []byte { b, _ := json.Marshal(x); return b }
func Digest(x any) string {
	var sorted any
	dec := json.NewDecoder(bytes.NewReader(canonical(x)))
	dec.UseNumber()
	if dec.Decode(&sorted) != nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(canonical(sorted)))
}
