package application

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// FluxInstallObjects separates inert Helm test Pods from the resources
// installed by a HelmRelease with tests and hooks disabled. Always sign
// the complete double render. Never suppress a mixed or lifecycle hook.
func FluxInstallObjects(raw []byte, d Distribution) ([]byte, error) {
	invalid := errors.New("unexpected Flux hook or invalid render")
	if !sha.MatchString(d.ManifestDigest) || len(raw) > 4<<20 {
		return nil, invalid
	}
	return installObjects(raw, &d)
}

// PrivateInstallObjects omits only standalone Helm test Pods. K3s runs
// install/upgrade, never helm test. The full render remains signed.
func PrivateInstallObjects(raw []byte) ([]byte, error) {
	return installObjects(raw, nil)
}

func installObjects(raw []byte, flux *Distribution) ([]byte, error) {
	invalid := errors.New("unexpected Helm hook or invalid render")
	if len(raw) > 4<<20 {
		return nil, invalid
	}
	r := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(raw)))
	var out bytes.Buffer
	for count := 0; ; count++ {
		doc, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || count >= 128 {
			return nil, invalid
		}
		if len(bytes.TrimSpace(doc)) == 0 {
			continue
		}
		var head struct {
			meta.TypeMeta `json:",inline"`
			Metadata      meta.ObjectMeta `json:"metadata"`
		}
		if yaml.Unmarshal(doc, &head) != nil {
			return nil, invalid
		}
		if flux == nil && head.Kind == "" && head.APIVersion == "" {
			data, e := yaml.YAMLToJSONStrict(doc)
			if e == nil && string(data) == "null" {
				continue
			}
			return nil, invalid
		}
		if hook, ok := head.Metadata.Annotations["helm.sh/hook"]; ok {
			var pod core.Pod
			if hook != "test" || head.APIVersion != "v1" || head.Kind != "Pod" || yaml.UnmarshalStrict(doc, &pod) != nil || pod.Name == "" {
				return nil, invalid
			}
			if flux == nil {
				if pod.Spec.RestartPolicy != core.RestartPolicyNever || !inertTestPod(pod.Spec) {
					return nil, invalid
				}
				if policy, ok := pod.Annotations["helm.sh/hook-delete-policy"]; ok && policy == "before-hook-creation,hook-succeeded" {
					delete(pod.Annotations, "helm.sh/hook-delete-policy")
				}
			}
			if len(pod.Annotations) != 1 {
				return nil, invalid
			}
			continue
		}
		if flux == nil {
			if !bytes.HasPrefix(doc, []byte("---\n")) {
				out.WriteString("---\n")
			}
			out.Write(doc)
			continue
		}
		d := *flux
		// Flux appends OCI revision metadata to Chart.Version. Predict
		// only the conventional chart label, including the exact digest.
		// Any other rendered effect must still match the signed inventory.
		data, err := yaml.YAMLToJSONStrict(doc)
		if err != nil {
			return nil, invalid
		}
		var obj map[string]any
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if dec.Decode(&obj) != nil {
			return nil, invalid
		}
		spec, _ := obj["spec"].(map[string]any)
		template, _ := spec["template"].(map[string]any)
		for _, where := range []map[string]any{obj, template} {
			md, _ := where["metadata"].(map[string]any)
			labels, _ := md["labels"].(map[string]any)
			if label, ok := labels["helm.sh/chart"]; ok {
				expected := d.Name + "-" + d.Version
				if label != expected || len(expected) > 50 {
					return nil, invalid
				}
				labels["helm.sh/chart"] = expected + "_" + d.ManifestDigest[7:19]
			}
		}
		out.WriteString("---\n")
		if json.NewEncoder(&out).Encode(obj) != nil {
			return nil, invalid
		}
	}
	if out.Len() == 0 {
		return nil, invalid
	}
	return out.Bytes(), nil
}

// A test that omits automount must be a single isolated, pinned helper
// without inputs. It is excluded from install and must never be run.
func inertTestPod(p core.PodSpec) bool {
	if p.AutomountServiceAccountToken != nil {
		return !*p.AutomountServiceAccountToken
	}
	if len(p.Containers) != 1 || len(p.Volumes)+len(p.ImagePullSecrets)+len(p.InitContainers)+len(p.EphemeralContainers) > 0 || p.HostNetwork || p.HostIPC || p.HostPID || p.ServiceAccountName != "" || p.DeprecatedServiceAccount != "" {
		return false
	}
	c := p.Containers[0]
	// A standalone connection test can use an image without a digest.
	// Only accept the bare command and arguments, with no other Pod or
	// container settings. Workload images still require an exact lock.
	if c.Name != "" && c.Image != "" && len(c.Command) > 0 && reflect.DeepEqual(p, core.PodSpec{
		RestartPolicy: core.RestartPolicyNever,
		Containers:    []core.Container{{Name: c.Name, Image: c.Image, Command: c.Command, Args: c.Args}},
	}) {
		return true
	}
	_, digest, _ := strings.Cut(c.Image, "@")
	return sha.MatchString(digest) && len(c.Env)+len(c.EnvFrom)+len(c.VolumeMounts)+len(c.VolumeDevices) == 0 && c.SecurityContext == nil
}
