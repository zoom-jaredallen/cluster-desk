package gitvm

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

const proposalSource = `# keep the comment and this image ghcr.io/lab/notes:1
apiVersion: apps/v1
kind: Deployment
metadata: {name: notes, namespace: lab}
spec:
  replicas: 2
  template:
    spec:
      initContainers:
        - name: setup
          image: ghcr.io/lab/notes:1
      containers:
        - name: sidecar
          image: ghcr.io/lab/notes:1
        - name: web
          image:  "ghcr.io/lab/notes:1"  # PRIVATE
          env: [{name: TOKEN, value: PRIVATE}]
          unrelatedField: preserve
`

func imageEdit() WorkloadImageEdit {
	return WorkloadImageEdit{
		Namespace: "lab", Name: "notes", Container: "web",
		ExpectedImage: "ghcr.io/lab/notes:1",
		NextImage:     "registry.example:5000/apps/notes@sha256:" + strings.Repeat("a", 64),
	}
}

func TestWorkloadProposalSingleField(t *testing.T) {
	edit := imageEdit()
	for _, base := range []string{
		proposalSource,
		strings.TrimSuffix(proposalSource, "\n"),
		strings.ReplaceAll(proposalSource, "\n", "\r\n"),
		strings.Replace(proposalSource, "image:  \"ghcr.io/lab/notes:1\"  # PRIVATE", "image:  'ghcr.io/lab/notes:1'  # PRIVATE", 1),
		strings.Replace(proposalSource, "image:  \"ghcr.io/lab/notes:1\"  # PRIVATE", "image:  ghcr.io/lab/notes:1  # PRIVATE", 1),
		strings.Replace(proposalSource, "- name: web\n          image:  \"ghcr.io/lab/notes:1\"  # PRIVATE\n          env: [{name: TOKEN, value: PRIVATE}]\n          unrelatedField: preserve", "- {name: web, extension: 'λ', image:  ghcr.io/lab/notes:1, extra: PRIVATE}", 1),
	} {
		last := strings.LastIndex(base, edit.ExpectedImage)
		want := base[:last] + edit.NextImage + base[last+len(edit.ExpectedImage):]
		change, err := edit.Change("apps/notes.yml", base)
		if err != nil || change.Path != "apps/notes.yml" || change.Content != want {
			t.Fatalf("unexpected image edit: %v", err)
		}
		if change.Before != "image: "+edit.ExpectedImage || change.After != "image: "+edit.NextImage {
			t.Fatal("diff includes unrelated fields")
		}
		if _, err := edit.Change(change.Path, change.Content); err == nil {
			t.Fatal("stale edit repeated")
		}
	}
}

func TestWorkloadProposalInvalidTarget(t *testing.T) {
	for name, adjust := range map[string]func(*WorkloadImageEdit){
		"namespace":      func(e *WorkloadImageEdit) { e.Namespace = "other" },
		"name":           func(e *WorkloadImageEdit) { e.Name = "other" },
		"init":           func(e *WorkloadImageEdit) { e.Container = "setup" },
		"stale":          func(e *WorkloadImageEdit) { e.ExpectedImage = "ghcr.io/lab/notes:0" },
		"unpinned":       func(e *WorkloadImageEdit) { e.NextImage = "notes:latest" },
		"injected":       func(e *WorkloadImageEdit) { e.NextImage += "\n          securityContext: {}" },
		"empty tag":      func(e *WorkloadImageEdit) { e.NextImage = strings.Replace(e.NextImage, "@", ":@", 1) },
		"invalid tag":    func(e *WorkloadImageEdit) { e.NextImage = strings.Replace(e.NextImage, "@", ":-bad@", 1) },
		"multiple tags":  func(e *WorkloadImageEdit) { e.NextImage = strings.Replace(e.NextImage, "@", ":one:two@", 1) },
		"invalid suffix": func(e *WorkloadImageEdit) { e.NextImage += "@sha256:" + strings.Repeat("b", 64) },
		"nonhex":         func(e *WorkloadImageEdit) { e.NextImage = e.NextImage[:len(e.NextImage)-1] + "g" },
		"credentials":    func(e *WorkloadImageEdit) { e.NextImage = "PRIVATE@" + e.NextImage },
		"invalid path":   func(e *WorkloadImageEdit) { e.NextImage = strings.Replace(e.NextImage, "/apps/", "/../", 1) },
		"invalid port":   func(e *WorkloadImageEdit) { e.NextImage = strings.Replace(e.NextImage, ":5000", ":65536", 1) },
		"unchanged":      func(e *WorkloadImageEdit) { e.ExpectedImage = e.NextImage },
	} {
		t.Run(name, func(t *testing.T) {
			edit := imageEdit()
			adjust(&edit)
			src := proposalSource
			if name == "unchanged" {
				src = strings.ReplaceAll(src, imageEdit().ExpectedImage, edit.NextImage)
			}
			change, err := edit.Change("apps/notes.yaml", src)
			if err == nil || change != (Change{}) || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal("unsafe target accepted or leaked")
			}
		})
	}
}

func TestWorkloadProposalRejectAmbiguousSource(t *testing.T) {
	for _, pair := range [][2]string{
		{"apps/v1", "apps/v1beta1"}, {"kind: Deployment", "kind: StatefulSet"}, {"namespace: lab", "namespace: other"},
		{"metadata:", "status: {}\nmetadata:"}, {"name: notes", "uid: stale, name: notes"},
		{"name: sidecar", "name: web"}, {"name: web", "name: web\n          name: other"},
		{"name: web", "name: web\n          Image: other"},
		{"image:  ", "image: other\n          image:  "},
		{"name: web", "name: &anchor web"}, {"name: web", "name: !!str web"},
		{"name: web", "name: web\n          <<: {image: other}"},
		{"image:  \"ghcr.io/lab/notes:1\"", "image: |-\n            ghcr.io/lab/notes:1"},
		{"image:  \"ghcr.io/lab/notes:1\"", "image:  \"ghcr.io/lab/notes:\\x31\""},
		{"replicas: 2", "replicas: ${REPLICAS}"}, {"# PRIVATE", `# {"$imagepolicy":"lab:notes"}`},
		{"preserve\n", "preserve\n---\nkind: Secret\n"}, {"preserve\n", "preserve\n---\n"},
		{"preserve", strings.Repeat("x", 512<<10)},
	} {
		src := strings.Replace(proposalSource, pair[0], pair[1], 1)
		change, err := imageEdit().Change("apps/notes.yaml", src)
		if err == nil || change != (Change{}) || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("did not reject unsafe declaration near %q", pair[0])
		}
	}
}

func TestWorkloadProposalDirectResource(t *testing.T) {
	const file = "app/notes.yaml"
	const index = "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - ./app/notes.yaml\n  - other.yaml\n"
	k := index
	reads := 0
	read := func(p string) (string, error) {
		reads++
		switch p {
		case "apps/kustomization.yaml":
			return k, nil
		case "apps/other.yaml":
			return "apiVersion: v1\nkind: Service\nmetadata: {name: notes, namespace: lab}", nil
		case "apps/" + file:
			return proposalSource, nil
		default:
			t.Fatalf("unexpected read %q", p)
			return "", errors.New("unavailable")
		}
	}
	edit := imageEdit()
	change, err := edit.Plan(read, "apps", file)
	if err != nil || change.Path != "apps/"+file || reads != 3 {
		t.Fatal("direct declaration not resolved", err)
	}
	for _, other := range []string{"../file.yaml", "/notes.yaml", "app/notes.json", "app//notes.yml", "app/../notes.yaml", "https://example.org/app.yaml"} {
		if _, err := edit.Plan(read, "apps", other); err == nil {
			t.Fatal("unsafe path", other)
		}
	}
	if _, err := edit.Plan(read, "../root", file); err == nil || reads != 3 {
		t.Fatal("read outside configured path")
	}
	for _, bad := range []string{
		index + "images: []\n",
		index + "patches: []\n",
		index + "  - ../escape.yaml\n",
		index + "  - https://example.org/lib\n",
		index + "  - app/notes.yaml\n",
		index + "  - overlay\n",
		index + "  - github.com/org/repo/app.yaml\n",
		index + "namespace: foreign\n",
		strings.Replace(index, file, "app/different.yaml", 1),
		strings.Replace(index, "kind: Kustomization", "kind: Deployment", 1),
	} {
		k = bad
		reads = 0
		if c, err := edit.Plan(read, "apps", file); err == nil || c != (Change{}) || reads != 1 {
			t.Fatal("accepted transformed or ambiguous source")
		}
	}
}

func TestWorkloadProposalNonCanonicalIdentity(t *testing.T) {
	edit := imageEdit()
	edit.Name = "42"
	nonString := strings.Replace(proposalSource, "name: notes", "name: 42", 1)
	if _, err := edit.Change("notes.yaml", nonString); err == nil {
		t.Error("numeric Deployment name accepted")
	}
	edit = imageEdit()
	for _, raw := range []string{
		strings.Replace(proposalSource, "name: notes", "name: notes, UID: copied", 1),
		strings.Replace(proposalSource, "name: notes", "name: notes, generateName: generated", 1),
		strings.Replace(proposalSource, "name: notes", "name: notes, deletionTimestamp: 2025-01-01", 1),
		strings.Replace(proposalSource, "name: setup", "name: web", 1),
	} {
		if _, err := edit.Change("notes.yaml", raw); err == nil {
			t.Error("ambiguous identity accepted")
		}
	}
}

func TestWorkloadProposalOpaqueReadFailures(t *testing.T) {
	for _, stage := range []string{"kustomization.yaml", "app.yaml"} {
		read := func(file string) (string, error) {
			if file == stage {
				return "", errors.New("PRIVATE transport failure")
			}
			return "resources: [app.yaml]", nil
		}
		if c, err := imageEdit().Plan(read, ".", "app.yaml"); err == nil || strings.Contains(err.Error(), "PRIVATE") || c != (Change{}) {
			t.Error("provider message escaped at", stage)
		}
	}
}

func TestWorkloadProposalRequiresUniqueDeclaration(t *testing.T) {
	for _, sibling := range []string{
		proposalSource,
		strings.Replace(proposalSource, "namespace: lab", "labels: {}", 1),
		strings.Replace(proposalSource, "name: notes", "Name: notes", 1),
		"kind: List\nitems: []",
		"kind: DeploymentList\nitems: []",
		"kind: ConfigMap\n---\n" + proposalSource,
		"unreadable",
	} {
		read := func(p string) (string, error) {
			switch p {
			case "kustomization.yaml":
				return "resources: [app.yaml, sibling.yaml]", nil
			case "app.yaml":
				return proposalSource, nil
			case "sibling.yaml":
				if sibling != "unreadable" {
					return sibling, nil
				}
			}
			return "", errors.New("PRIVATE")
		}
		if c, err := imageEdit().Plan(read, ".", "app.yaml"); err == nil || c != (Change{}) || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("uncertain sibling accepted or leaked")
		}
	}
	reads := 0
	read := func(p string) (string, error) {
		reads++
		if p != "kustomization.yaml" {
			return proposalSource, nil
		}
		index := "resources:\n- app.yaml\n"
		for i := 0; i < 32; i++ {
			index += fmt.Sprintf("- app-%d.yaml\n", i)
		}
		return index, nil
	}
	if _, err := imageEdit().Plan(read, ".", "app.yaml"); err == nil || reads != 1 {
		t.Fatal("oversized resource set triggered file reads")
	}
}

func TestWorkloadProposalRepositoryLimit(t *testing.T) {
	for _, n := range []int{255, 256} {
		edit := imageEdit()
		edit.NextImage = "registry.example:5000/" + strings.Repeat("a", n) + "@sha256:" + strings.Repeat("a", 64)
		if _, err := edit.Change("notes.yaml", proposalSource); (err == nil) != (n == 255) {
			t.Errorf("repository length %d: %v", n, err)
		}
	}
}

func TestWorkloadProposalLocateAndReplicas(t *testing.T) {
	edit := imageEdit()
	files := map[string]string{
		"apps/kustomization.yaml": "resources: [other.yaml, notes.yaml]",
		"apps/other.yaml":         "kind: Service\nmetadata: {name: notes}",
		"apps/notes.yaml":         proposalSource,
	}
	read := func(p string) (string, error) { return files[p], nil }
	src, err := edit.Locate(read, "apps")
	if err != nil || src.Path != "apps/notes.yaml" || !src.ExplicitReplicas(2) {
		t.Fatalf("wrong source: %v", err)
	}
	change, err := src.Replicas(2, 3)
	if err != nil || change.Content != strings.Replace(proposalSource, "replicas: 2", "replicas: 3", 1) || change.Before != "replicas: 2" || change.After != "replicas: 3" {
		t.Fatalf("replica change failed: %v", err)
	}
	for _, n := range []int{2, -1, 1001} {
		if _, err := src.Replicas(2, n); err == nil {
			t.Fatal("invalid count accepted")
		}
	}
	for _, substitution := range []string{"", "replicas: '2'", "replicas: 02", "replicas: 1", "replicas: 2\n  Replicas: 2"} {
		files["apps/notes.yaml"] = strings.Replace(proposalSource, "replicas: 2", substitution, 1)
		s, err := edit.Locate(read, "apps")
		if err == nil && s.ExplicitReplicas(2) {
			t.Fatalf("unsafe replica source: %s", substitution)
		}
	}
	files["apps/other.yaml"] = proposalSource
	if _, err := edit.Locate(read, "apps"); err == nil {
		t.Fatal("duplicate source")
	}
}

func TestWorkloadProposalGeneratedManifests(t *testing.T) {
	for _, banner := range []string{"# Code generated by example. DO NOT EDIT.\n", "# Generated by Helm\n", "# Source: chart/templates/deployment.yaml\n", "# AUTO-GENERATED\n"} {
		if _, err := imageEdit().Change("notes.yaml", banner+proposalSource); err == nil {
			t.Errorf("accepted generated source %q", banner)
		}
	}
}

func TestWorkloadProposalTaggedDigest(t *testing.T) {
	for _, n := range []int{128, 129} {
		edit := imageEdit()
		edit.NextImage = strings.Replace(edit.NextImage, "@", ":"+strings.Repeat("a", n)+"@", 1)
		change, err := edit.Change("notes.yaml", proposalSource)
		if (err == nil) != (n == 128) || err == nil && change.After != "image: "+edit.NextImage {
			t.Errorf("tag length %d: %v", n, err)
		}
	}
}
