package gitvm

import (
	"context"
	"errors"
	"path"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
	"k8s.io/apimachinery/pkg/util/validation"
)

// WorkloadImageEdit binds an image change to a single regular container.
// The caller verifies the live UID, Flux inventory and Git revision.
type WorkloadImageEdit struct {
	Namespace, Name, Container string
	ExpectedImage, NextImage   string
}

var (
	errWorkloadSource = errors.New("Cannot verify a single direct Deployment. Check its declaration and Kustomize source in Git.")
	errWorkloadImage  = errors.New("Check the selected container and use an image pinned by SHA-256 digest.")
	errWorkloadStale  = errors.New("The container image changed. Refresh the source before reviewing again.")
	workloadRepo      = regexp.MustCompile(`^[a-z0-9]+(([._]|__|-+|/)[a-z0-9]+)*$`)
	workloadTag       = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`)
)

func workloadReference(image string, requireDigest bool) bool {
	if len(image) > 512 {
		return false
	}
	repo, digest, pinned := strings.Cut(image, "@")
	if requireDigest && !pinned || pinned && !indexDigest.MatchString(digest) {
		return false
	}
	if colon := strings.LastIndexByte(repo, ':'); colon > strings.LastIndexByte(repo, '/') {
		if requireDigest || !workloadTag.MatchString(repo[colon+1:]) {
			return false
		}
		repo = repo[:colon]
	}
	if first, rest, ok := strings.Cut(repo, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		host, port, hasPort := strings.Cut(first, ":")
		if len(validation.IsDNS1123Subdomain(host)) != 0 {
			return false
		}
		if hasPort {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil || n == 0 || len(port) > 5 {
				return false
			}
		}
		repo = rest
	}
	return len(repo) <= 255 && workloadRepo.MatchString(repo)
}

func workloadPath(file string) bool {
	return SafePath(file) && (path.Ext(file) == ".yaml" || path.Ext(file) == ".yml")
}

func localWorkloadRef(file string) bool {
	// Dot-bearing directory components can also denote Kustomize Git
	// shorthand (for example github.com/org/repo/file.yaml).
	dir, _ := path.Split(file)
	return workloadPath(file) && !strings.Contains(dir, ".")
}

// Plan verifies uniqueness across direct resources before editing the
// server-selected file. Pin every read to the same reviewed commit. Nested
// bases and transformations require a separate source resolution workflow.
func (e WorkloadImageEdit) Plan(read Read, root, file string) (Change, error) {
	index := path.Join(root, "kustomization.yaml")
	target := path.Join(root, file)
	if read == nil || root != "." && !SafePath(root) || !SafePath(index) || !localWorkloadRef(file) || !SafePath(target) || target == index {
		return Change{}, errWorkloadSource
	}
	raw, err := read(index)
	if err != nil {
		return Change{}, workloadReadError(err)
	}
	k, err := workloadDocument(raw)
	if err != nil {
		return Change{}, err
	}
	for i := 0; i < len(k.Content); i += 2 {
		key, v := k.Content[i].Value, k.Content[i+1]
		switch key {
		case "apiVersion":
			if v.Value != "kustomize.config.k8s.io/v1beta1" {
				return Change{}, errWorkloadSource
			}
		case "kind":
			if v.Value != "Kustomization" {
				return Change{}, errWorkloadSource
			}
		case "resources":
		default:
			return Change{}, errWorkloadSource
		}
	}
	refs := field(k, "resources")
	if refs.Kind != yaml.SequenceNode || len(refs.Content) > 32 {
		return Change{}, errWorkloadSource
	}
	seen := map[string]bool{}
	for _, entry := range refs.Content {
		p := strings.TrimPrefix(entry.Value, "./")
		if entry.Tag != "!!str" || !localWorkloadRef(p) || !SafePath(path.Join(root, p)) || seen[p] || p == "kustomization.yaml" {
			return Change{}, errWorkloadSource
		}
		seen[p] = true
	}
	if !seen[file] {
		return Change{}, errWorkloadSource
	}
	// Fail closed on unreadable siblings, ambiguous namespaces, resource
	// lists and documents whose identity cannot be established.
	for _, entry := range refs.Content {
		p := strings.TrimPrefix(entry.Value, "./")
		if p == file {
			continue
		}
		content, err := read(path.Join(root, p))
		if err != nil {
			return Change{}, workloadReadError(err)
		}
		doc, err := workloadDocument(content)
		if err != nil || !e.distinctResource(doc) {
			return Change{}, errWorkloadSource
		}
	}
	source, err := read(target)
	if err != nil {
		return Change{}, workloadReadError(err)
	}
	return e.Change(target, source)
}

func (e WorkloadImageEdit) distinctResource(doc *yaml.Node) bool {
	kind := workloadField(doc, "kind")
	if kind.Tag != "!!str" || kind.Value == "" || strings.HasSuffix(strings.ToLower(kind.Value), "list") || workloadHas(doc, "items") {
		return false
	}
	if !strings.EqualFold(kind.Value, "Deployment") {
		return true
	}
	meta := workloadField(doc, "metadata")
	name, ns := workloadField(meta, "name"), workloadField(meta, "namespace")
	return name.Tag == "!!str" && ns.Tag == "!!str" && len(validation.IsDNS1123Subdomain(name.Value)) == 0 &&
		len(validation.IsDNS1123Label(ns.Value)) == 0 && (name.Value != e.Name || ns.Value != e.Namespace)
}

func workloadReadError(err error) error {
	for _, known := range []error{context.Canceled, context.DeadlineExceeded, errMissing} {
		if errors.Is(err, known) {
			return known
		}
	}
	return networkError
}

func workloadDocument(source string) (*yaml.Node, error) {
	if len(source) > 512<<10 || strings.Contains(source, "${") || strings.Contains(source, "{{") || strings.Contains(source, "$imagepolicy") {
		return nil, errWorkloadSource
	}
	n, err := parse(strings.ReplaceAll(source, "\r\n", "\n"))
	if err != nil {
		return nil, errWorkloadSource
	}
	return n, nil
}

// Kubernetes can decode a differently cased key into the same typed field.
func workloadField(n *yaml.Node, key string) *yaml.Node {
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if k != key && strings.EqualFold(k, key) {
				return &yaml.Node{}
			}
		}
	}
	return field(n, key)
}

func workloadHas(n *yaml.Node, keys ...string) bool {
	for i := 0; i < len(n.Content); i += 2 {
		for _, key := range keys {
			if strings.EqualFold(n.Content[i].Value, key) {
				return true
			}
		}
	}
	return false
}

func (e WorkloadImageEdit) imageField(doc *yaml.Node) (*yaml.Node, error) {
	meta := workloadField(doc, "metadata")
	ns, name := workloadField(meta, "namespace"), workloadField(meta, "name")
	if workloadField(doc, "apiVersion").Value != "apps/v1" || workloadField(doc, "kind").Value != "Deployment" ||
		ns.Tag != "!!str" || ns.Value != e.Namespace || name.Tag != "!!str" || name.Value != e.Name ||
		workloadHas(doc, "status") || workloadHas(meta, "uid", "resourceVersion", "generateName", "deletionTimestamp", "managedFields", "ownerReferences") {
		return nil, errWorkloadSource
	}
	template := workloadField(workloadField(doc, "spec"), "template")
	pod := workloadField(template, "spec")
	names := map[string]bool{}
	var image *yaml.Node
	for _, key := range []string{"containers", "initContainers"} {
		containers := workloadField(pod, key)
		if key == "initContainers" && !workloadHas(pod, key) {
			continue
		}
		if containers.Kind != yaml.SequenceNode {
			return nil, errWorkloadSource
		}
		for _, c := range containers.Content {
			name := workloadField(c, "name")
			if name.Tag != "!!str" || len(validation.IsDNS1123Label(name.Value)) != 0 || names[name.Value] {
				return nil, errWorkloadSource
			}
			names[name.Value] = true
			if key == "containers" && name.Value == e.Container {
				image = workloadField(c, "image")
			}
		}
	}
	if image == nil || image.Tag != "!!str" {
		return nil, errWorkloadSource
	}
	if image.Value != e.ExpectedImage {
		return nil, errWorkloadStale
	}
	return image, nil
}

// Change returns the full proposed Content for the Git writer only. Before
// and After contain just the image field, without source comments or values
// from adjacent fields. Never send Content to a browser or audit record.
func (e WorkloadImageEdit) Change(file, source string) (Change, error) {
	if !workloadPath(file) || len(validation.IsDNS1123Label(e.Namespace)) != 0 ||
		len(validation.IsDNS1123Subdomain(e.Name)) != 0 || len(validation.IsDNS1123Label(e.Container)) != 0 {
		return Change{}, errWorkloadSource
	}
	if e.ExpectedImage == e.NextImage || !workloadReference(e.ExpectedImage, false) || !workloadReference(e.NextImage, true) {
		return Change{}, errWorkloadImage
	}
	doc, err := workloadDocument(source)
	if err != nil {
		return Change{}, err
	}
	image, err := e.imageField(doc)
	if err != nil {
		return Change{}, err
	}
	pos, ok := workloadScalarOffset(source, image)
	if !ok {
		return Change{}, errWorkloadSource
	}
	updated := source[:pos] + e.NextImage + source[pos+len(e.ExpectedImage):]
	reparsed, err := workloadDocument(updated)
	image.Value = e.NextImage
	if err != nil || !sameWorkloadTree(doc, reparsed) {
		return Change{}, errWorkloadSource
	}
	return Change{Path: file, Content: updated, Before: "image: " + e.ExpectedImage, After: "image: " + e.NextImage}, nil
}

// Node columns count runes, not bytes. Require an exact lexical match to
// avoid rewriting escaped, folded or multiline representations.
func workloadScalarOffset(source string, n *yaml.Node) (int, bool) {
	quote := ""
	switch n.Style {
	case 0:
	case yaml.SingleQuotedStyle:
		quote = "'"
	case yaml.DoubleQuotedStyle:
		quote = "\""
	default:
		return 0, false
	}
	line, col := 1, 1
	for i, r := range source {
		if line == n.Line && col == n.Column {
			return i + len(quote), strings.HasPrefix(source[i:], quote+n.Value+quote)
		}
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return 0, false
}

func sameWorkloadTree(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.Tag != b.Tag || a.Value != b.Value || a.Style != b.Style || len(a.Content) != len(b.Content) {
		return false
	}
	for i, child := range a.Content {
		if !sameWorkloadTree(child, b.Content[i]) {
			return false
		}
	}
	return true
}
