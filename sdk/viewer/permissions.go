package viewer

// Permissions describes a review artifact derived from the exact viewer
// bytes. The signed manifest remains authoritative. No rule grants access.
type Permissions struct {
	APIVersion     string       `json:"apiVersion" yaml:"apiVersion"`
	Kind           string       `json:"kind" yaml:"kind"`
	Name           string       `json:"name" yaml:"name"`
	Version        string       `json:"version" yaml:"version"`
	ManifestDigest string       `json:"manifestDigest" yaml:"manifestDigest"`
	Host           []Permission `json:"host" yaml:"host"`
	Installer      []Permission `json:"installer" yaml:"installer"`
	Runtime        []Permission `json:"runtime" yaml:"runtime"`
}
type Permission struct {
	APIGroup  string   `json:"apiGroup" yaml:"apiGroup"`
	Version   string   `json:"version" yaml:"version"`
	Resources []string `json:"resources" yaml:"resources"`
	Verbs     []string `json:"verbs" yaml:"verbs"`
	Scope     string   `json:"scope" yaml:"scope"`
	Reason    string   `json:"reason" yaml:"reason"`
}

// DescribePermissions derives namespace-scoped list requirements. Viewers
// have neither independent installer credentials nor a runtime identity.
func DescribePermissions(data []byte) (Permissions, error) {
	report, err := Inspect(data)
	if err != nil {
		return Permissions{}, err
	}
	p := Permissions{APIVersion: "marketplace.clusterdesk.local/v1", Kind: "PackagePermissions", Name: report.Name, Version: report.Version, ManifestDigest: "sha256:" + report.SHA256, Installer: []Permission{}, Runtime: []Permission{}}
	for _, r := range report.Requirements {
		p.Host = append(p.Host, Permission{APIGroup: r.Group, Version: r.Version, Resources: []string{r.Resource}, Verbs: []string{r.Verb}, Scope: r.Scope, Reason: "Display " + r.Kind + " resources in " + report.Name})
	}
	return p, nil
}
