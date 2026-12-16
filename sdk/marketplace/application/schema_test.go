package application

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type schema map[string]any

// Keep editor shape and the strict reader on the same field tags. The SDK
// enforces cross-field semantics and the bounded YAML subset.
func describe(t reflect.Type, defs schema) schema {
	switch t.Kind() {
	case reflect.Struct:
		ref := schema{"$ref": "#/$defs/" + t.Name()}
		if defs[t.Name()] != nil {
			return ref
		}
		props := schema{}
		required := []string{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, opt := field(f)
			props[name] = describe(f.Type, defs)
			if !opt {
				required = append(required, name)
			}
		}
		switch t.Name() {
		case "Template":
			props["apiVersion"] = schema{"const": Version}
			props["kind"] = schema{"const": "ApplicationTemplate"}
		case "Distribution":
			props["archiveDigest"] = schema{"type": "string", "pattern": sha.String()}
		case "Compatibility":
			props["os"] = schema{"const": "linux"}
			props["architectures"] = schema{"type": "array", "uniqueItems": true, "minItems": 2, "items": schema{"enum": []string{"amd64", "arm64"}}}
		}
		defs[t.Name()] = schema{"type": "object", "properties": props, "required": required, "additionalProperties": false}
		return ref
	case reflect.Map:
		return schema{"type": "object", "additionalProperties": describe(t.Elem(), defs)}
	case reflect.Slice:
		return schema{"type": "array", "items": describe(t.Elem(), defs)}
	case reflect.Pointer:
		return schema{"anyOf": []schema{describe(t.Elem(), defs), {"type": "null"}}}
	case reflect.String:
		return schema{"type": "string"}
	case reflect.Bool:
		return schema{"type": "boolean"}
	case reflect.Int:
		return schema{"type": "integer"}
	case reflect.Interface:
		return schema{}
	}
	panic(t.String())
}
func TestSchema(t *testing.T) {
	defs := schema{}
	root := describe(reflect.TypeOf(Template{}), defs)
	root["$defs"] = defs
	root["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	const path = "../../../api/application-template.schema.json"
	if os.Getenv("UPDATE_APPLICATION_SCHEMA") == "1" {
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(data, got) {
		t.Fatal("regenerate with UPDATE_APPLICATION_SCHEMA=1 go test -run TestSchema ./sdk/marketplace/application")
	}
}
