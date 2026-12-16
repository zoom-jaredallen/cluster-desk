package application

import (
	"encoding/json"
	"regexp"
)

// ChartReference contains public scalar defaults for declared settings only.
// Never include the chart values file, credentials, fixed values or example bindings.
type ChartReference struct {
	AppVersion string                       `json:"appVersion,omitempty"`
	Defaults   map[string]map[string]string `json:"defaults,omitempty"`
}

func (f Input) EditablePath() []string {
	if !one(f.Type, "boolean", "integer", "text", "enum", "quantity", "existingFilesystemClaim") || len(f.ValuesPath) == 0 {
		return nil
	}
	for _, k := range f.ValuesPath {
		if !key.MatchString(k) || one(k, "__proto__", "prototype", "constructor") || k[0] >= '0' && k[0] <= '9' {
			return nil
		}
	}
	return f.ValuesPath
}

var appVersionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_+.~-]{0,127}$`)

func (r ChartReference) PublicVersion() string {
	if appVersionPattern.MatchString(r.AppVersion) {
		return r.AppVersion
	}
	return ""
}

// PublicDefault validates a signed package independently of the writer.
func (r ChartReference) PublicDefault(profile string, f Input) string {
	raw := r.Defaults[profile][f.ID]
	if len(f.EditablePath()) == 0 || len(raw) > 256 || raw == "" {
		return ""
	}
	var value any
	switch f.Type {
	case "boolean":
		if raw == "true" || raw == "false" {
			return raw
		}
	case "integer":
		var n int64
		if raw != "null" && json.Unmarshal([]byte(raw), &n) == nil {
			return raw
		}
	case "enum", "quantity":
		if json.Unmarshal([]byte(raw), &value) == nil && validValue(f, value) {
			return raw
		}
	default:
		if raw == `""` {
			return raw
		}
	}
	return ""
}

func PublicReference(t Template, version string, defaults map[string]any) ChartReference {
	r := ChartReference{Defaults: map[string]map[string]string{}}
	if appVersionPattern.MatchString(version) {
		r.AppVersion = version
	}
	for _, p := range t.Spec.Deployment.Profiles {
		for _, f := range p.Configuration.Inputs {
			path := f.EditablePath()
			if len(path) == 0 {
				continue
			}
			var v any = defaults
			for _, k := range path {
				m, _ := v.(map[string]any)
				v = m[k]
			}
			// Free text, arbitrary strings and nonempty reference names are private.
			switch f.Type {
			case "integer":
				if n, ok := v.(int); ok {
					v = int64(n)
				}
				if _, ok := v.(int64); !ok {
					continue
				}
			case "boolean":
				if _, ok := v.(bool); !ok {
					continue
				}
			case "enum", "quantity":
				if !validValue(f, v) {
					continue
				}
			default:
				if v != "" {
					continue
				}
			}
			b, err := json.Marshal(v)
			if err != nil || len(b) > 256 {
				continue
			}
			if r.Defaults[p.ID] == nil {
				r.Defaults[p.ID] = map[string]string{}
			}
			r.Defaults[p.ID][f.ID] = string(b)
		}
	}
	return r
}
