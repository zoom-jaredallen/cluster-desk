package application

import (
	"strings"
	"testing"

	core "k8s.io/api/core/v1"
)

func TestPrivateBindings(t *testing.T) {
	p := Profile{Credentials: []Credential{{ID: "auth", Sources: []string{"existingSecret"}, RequiredKeys: []string{"password"}, RetainOnUninstall: true}}}
	p.Configuration.Inputs = []Input{{ID: "cfg", Type: "configMapRef", Required: true, RequiredKeys: []string{"settings"}}}
	i := Intent{Answers: map[string]any{"auth": "credential", "cfg": "config"}}
	inv := inventory{accounts: map[string]bool{"worker": true}}
	var pod core.PodSpec
	pod.ServiceAccountName = "worker"
	pod.Volumes = []core.Volume{{Name: "conf", VolumeSource: core.VolumeSource{ConfigMap: &core.ConfigMapVolumeSource{LocalObjectReference: core.LocalObjectReference{Name: "config"}}}}}
	pod.Containers = []core.Container{{Name: "worker", Image: "image@sha256:" + strings.Repeat("a", 64), Env: []core.EnvVar{{Name: "AUTH", ValueFrom: &core.EnvVarSource{SecretKeyRef: &core.SecretKeySelector{LocalObjectReference: core.LocalObjectReference{Name: "credential"}, Key: "password"}}}}, VolumeMounts: []core.VolumeMount{{Name: "conf", MountPath: "/etc/conf", SubPath: "settings"}}}}
	inspect := func(v core.PodSpec) error { return inv.inspectPod(v, p, i, map[string]bool{}, map[string]bool{}) }
	if err := inspect(pod); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*core.PodSpec){
		func(v *core.PodSpec) { v.Containers[0].Env[0].ValueFrom.SecretKeyRef.Key = "other" },
		func(v *core.PodSpec) { v.Containers[0].Env[0].ValueFrom.SecretKeyRef.Name = "other" },
		func(v *core.PodSpec) { b := true; v.Containers[0].Env[0].ValueFrom.SecretKeyRef.Optional = &b },
		func(v *core.PodSpec) { v.Containers[0].Env = nil },
		func(v *core.PodSpec) { v.Volumes[0].ConfigMap.Name = "other" },
		func(v *core.PodSpec) { v.Volumes[0].EmptyDir = &core.EmptyDirVolumeSource{} },
		func(v *core.PodSpec) { v.Containers[0].VolumeMounts[0].SubPath = "../settings" },
	} {
		v := pod.DeepCopy()
		change(v)
		if inspect(*v) == nil {
			t.Fatal("unverified binding accepted")
		}
	}
}
func TestPrivateConfigMap(t *testing.T) {
	inv := inventory{objects: map[string]bool{}}
	if _, err := inv.add([]byte("apiVersion: v1\nkind: ConfigMap\nmetadata: {name: cfg}\ndata: {setting: value}"), Intent{}); err != nil {
		t.Fatal(err)
	}
	if _, err := inv.add([]byte("apiVersion: v1\nkind: Secret\nmetadata: {name: credentials}"), Intent{}); err == nil {
		t.Fatal("chart Secret accepted")
	}
}

func TestPrivateTestPod(t *testing.T) {
	const work = "---\napiVersion: v1\nkind: Service\nmetadata: {name: example}\n"
	const hook = "---\napiVersion: v1\nkind: Pod\nmetadata:\n  name: test\n  annotations:\n    helm.sh/hook: test\n    helm.sh/hook-delete-policy: before-hook-creation,hook-succeeded\nspec: {automountServiceAccountToken: false, restartPolicy: Never}\n"
	out, err := PrivateInstallObjects([]byte(work + hook))
	if err != nil || strings.Contains(string(out), "Pod") || !strings.Contains(string(out), "Service") {
		t.Fatal(err)
	}
	for _, raw := range []string{hook, work + strings.Replace(hook, "hook: test", "hook: pre-install,test", 1), work + strings.Replace(hook, "false", "true", 1), work + strings.Replace(hook, "kind: Pod", "kind: Job", 1)} {
		if _, err := PrivateInstallObjects([]byte(raw)); err == nil {
			t.Fatal("accepted invalid hook")
		}
	}
}

func TestWholeEnvironmentBindings(t *testing.T) {
	inv := inventory{accounts: map[string]bool{"worker": true}, configs: map[string][]string{"settings": {"API_URL"}}}
	p := Profile{Credentials: []Credential{{ID: "auth", Sources: []string{"existingSecret"}, RequiredKeys: []string{"API_TOKEN"}, RetainOnUninstall: true}}}
	i := Intent{Answers: map[string]any{"auth": "credentials"}}
	var pod core.PodSpec
	pod.ServiceAccountName = "worker"
	pod.Containers = []core.Container{{Image: "worker@sha256:" + strings.Repeat("a", 64), EnvFrom: []core.EnvFromSource{
		{ConfigMapRef: &core.ConfigMapEnvSource{LocalObjectReference: core.LocalObjectReference{Name: "settings"}}},
		{SecretRef: &core.SecretEnvSource{LocalObjectReference: core.LocalObjectReference{Name: "credentials"}}},
	}}}
	inspect := func() error { return inv.inspectPod(pod, p, i, map[string]bool{}, map[string]bool{}) }
	if err := inspect(); err != nil {
		t.Fatal(err)
	}
	pod.Containers[0].Env = []core.EnvVar{{Name: "API_TOKEN", Value: "override"}}
	if inspect() == nil {
		t.Fatal("shadowed Secret")
	}
	pod.Containers[0].Env = nil
	inv.configs["settings"] = []string{"API_TOKEN"}
	if inspect() == nil {
		t.Fatal("overlapping sources")
	}
}

func TestOnlySuspendedCronJobs(t *testing.T) {
	raw := "apiVersion: batch/v1\nkind: CronJob\nmetadata: {name: daily}\nspec:\n  schedule: '0 1 * * *'\n  suspend: true\n  concurrencyPolicy: Forbid\n  jobTemplate:\n    spec:\n      activeDeadlineSeconds: 300\n      template:\n        spec:\n          restartPolicy: Never\n"
	check := func(s string) error {
		inv := inventory{objects: map[string]bool{}, workloads: map[string]int{}}
		_, e := inv.add([]byte(s), Intent{})
		return e
	}
	if err := check(raw); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{strings.Replace(raw, "true", "false", 1), strings.Replace(raw, "300", "301", 1), strings.Replace(raw, "Forbid", "Allow", 1)} {
		if check(s) == nil {
			t.Fatal("unsafe scheduled workload")
		}
	}
}
func TestReviewedSubPath(t *testing.T) {
	c := casesForTest(t)[1]
	p := &c.Template.Spec.Deployment.Profiles[0]
	p.Storage[0].SubPath = "logs"
	if err := c.Template.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../logs", "/logs", "a/b", "..", "$(POD_NAME)"} {
		p.Storage[0].SubPath = path
		if c.Template.Validate() == nil {
			t.Fatal("invalid mount path accepted")
		}
	}
}

func TestOnlyOwnPodNameFromDownwardAPI(t *testing.T) {
	for _, path := range []string{"metadata.name", "metadata.namespace", "status.hostIP", "spec.nodeName", "metadata.annotations['secret']"} {
		e := core.EnvVar{Name: "POD_NAME", ValueFrom: &core.EnvVarSource{FieldRef: &core.ObjectFieldSelector{APIVersion: "v1", FieldPath: path}}}
		if (attachmentKeys{}).environment(e) != (path == "metadata.name") {
			t.Error(path)
		}
		e.ValueFrom.SecretKeyRef = &core.SecretKeySelector{}
		if (attachmentKeys{}).environment(e) {
			t.Error("mixed reference")
		}
	}
}

func TestRetainedAccountPolicy(t *testing.T) {
	c := casesForTest(t)[0]
	p := &c.Template.Spec.Deployment.Profiles[0]
	p.Permissions.ExistingServiceAccount = "broker"
	p.Permissions.HostReads = []string{"serviceaccounts"}
	p.Permissions.InstallerResources = []string{"services"}
	p.Permissions.RuntimeAPIAccess = false
	c.Pass.Snapshot.Rendered.Resources = p.Permissions.InstallerResources
	c.Pass.Snapshot.Rendered.RuntimeAPI = false
	if err := c.Template.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Pass.Policy.PackageDigest = Digest(c.Template)
	key := "binding/service-account/broker"
	for _, ev := range []Evidence{{State: Denied}, {State: Missing}, {State: Satisfied}, {State: Satisfied, Identity: "uid", Stale: true}, {State: Satisfied, Identity: "uid"}} {
		c.Pass.Snapshot.Facts[key] = ev
		plan := Evaluate(c.Template, c.Pass)
		if (plan.Status == Eligible) != (ev.State == Satisfied && ev.Identity != "" && !ev.Stale) {
			t.Fatalf("%v: %+v", ev, plan.Reasons)
		}
	}
	p.Permissions.ExistingServiceAccount = "default"
	if c.Template.Validate() == nil {
		t.Fatal("accepted default account")
	}
	p.Permissions.ExistingServiceAccount = "broker"
	p.Permissions.InstallerResources = []string{"serviceaccounts"}
	if c.Template.Validate() == nil {
		t.Fatal("accepted dual ownership")
	}
}

// The unmodified Helm starter test uses a floating image. It must remain in the
// signed archive, but neither install nor upgrade runs helm test.
func TestNativeStandaloneTestHook(t *testing.T) {
	const work = "---\napiVersion: v1\nkind: Service\nmetadata: {name: media}\n"
	const test = `---
apiVersion: v1
kind: Pod
metadata:
  name: connection
  annotations: {helm.sh/hook: test}
spec:
  restartPolicy: Never
  containers:
    - name: wget
      image: busybox
      command: [wget]
      args: ["media:80"]
`
	got, err := PrivateInstallObjects([]byte(work + test))
	if err != nil || string(got) != work {
		t.Fatalf("inventory %q, error %v", got, err)
	}
	for _, change := range []string{"hostNetwork: true", "automountServiceAccountToken: true", "serviceAccountName: default", "volumes: [{name: data, emptyDir: {}}]", "securityContext: {runAsUser: 0}"} {
		bad := strings.Replace(test, "  containers:", "  "+change+"\n  containers:", 1)
		if _, err := PrivateInstallObjects([]byte(work + bad)); err == nil {
			t.Fatalf("accepted %s", change)
		}
	}
	for _, bad := range []string{strings.Replace(test, "hook: test", "hook: test,pre-install", 1), strings.Replace(test, "image: busybox", "image: busybox\n      securityContext: {privileged: true}", 1), strings.Replace(test, "image: busybox", "image: busybox\n      envFrom: [{secretRef: {name: account}}]", 1)} {
		if _, err := PrivateInstallObjects([]byte(work + bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}
