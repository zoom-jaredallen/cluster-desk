package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

func (q managedResource) change(w http.ResponseWriter) error {
	k, ns, r := q.gvr.Resource, q.namespace, q.request
	kind := managedKinds[k]
	var in client.ManagedChange
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !kube.Name(in.Name) {
		return kube.E(400, "Check the resource name.")
	}
	if k == "configmaps" && ns == "kube-system" && (in.Name == "coredns" || in.Name == "coredns-custom") {
		return kube.E(403, "Manage cluster DNS through its source or the DNS workspace.")
	}
	created(w, in.Name)

	verb, target := managedPermission(in)
	if !q.allow(verb, target) {
		return kube.E(403, "Kubernetes denied this change.")
	}
	var current, result *u.Unstructured
	var err error
	if verb != "create" {
		current, err = q.confirm(in)
		if err != nil {
			return err
		}
	}
	if rec, ok := w.(*activityWriter); ok {
		rec.action = in.Action
	}
	switch verb {
	case "delete":
		uid := types.UID(in.UID)
		err = q.api.Delete(r.Context(), in.Name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &in.ResourceVersion}})
		err = workErr(err)
		result = current
	case "create":
		result, err = q.create(in)
	default:
		result, err = q.patch(in, current)
	}
	if err != nil {
		return err
	}
	if result == nil || result.GetUID() == "" {
		return kube.E(502, "Refresh to verify the change.")
	}
	if verb == "patch" {
		q.server.rememberConfigEdit(ns, kind, in.Name, in.UID, current, result)
		if k == "configmaps" {
			q.server.rememberConfigMapRevision(current, result)
		}
	}
	output(w, 202, client.WorkloadResult{Name: result.GetName(), UID: string(result.GetUID())})
	return nil
}

func managedPermission(in client.ManagedChange) (verb, target string) {
	switch in.Action {
	case "create":
		return "create", ""
	case "delete":
		return "delete", in.Name
	default:
		return "patch", in.Name
	}
}

func (q managedResource) confirm(in client.ManagedChange) (*u.Unstructured, error) {
	k, ctx, dyn := q.gvr.Resource, q.request.Context(), q.dyn
	if in.ConfirmName != in.Name || in.UID == "" || in.ResourceVersion == "" {
		return nil, kube.E(400, "Review and confirm the exact resource.")
	}
	current, err := q.read(in.Name)
	if err != nil {
		return nil, err
	}
	if string(current.GetUID()) != in.UID || current.GetResourceVersion() != in.ResourceVersion {
		return nil, kube.E(409, "Resource changed. Review again.")
	}
	if k == "namespaces" {
		if err := verifyNamespaceChange(ctx, dyn, q.server.namespaceGuard(ctx, dyn), current, in); err != nil {
			return nil, err
		}
	} else if !slices.Contains(managedSummary(k, current, true).Actions, in.Action) {
		return nil, kube.E(403, "Change unavailable. Check ownership and resource state.")
	}
	return current, nil
}

func (q managedResource) create(in client.ManagedChange) (*u.Unstructured, error) {
	k, s, ns, r := q.gvr.Resource, q.server, q.namespace, q.request
	if k == "namespaces" && s.Mode == "managed" && slices.Contains(s.Managed.namespaces, in.Name) {
		return nil, kube.E(409, "This name still has workload grants. Remove the old enrolment before reusing it.")
	}
	if (k == "namespaces" && reservedNamespace(in.Name)) || !kube.Label(in.Name) || (k == "helmreleases" && !strings.HasPrefix(in.Name, "desk-")) {
		return nil, kube.E(400, "Use an available DNS label outside protected namespaces. Helm release names must start with desk-.")
	}
	fields, errBuild := managedFields(k, ns, in, nil)
	if errBuild != nil {
		return nil, errBuild
	}
	md := object{"name": in.Name, "labels": object{ownerKey: "true"}}
	if ns != "" {
		md["namespace"] = ns
	}
	if k == "namespaces" {
		md["annotations"] = object{descriptionKey: in.Description, namespaceCreator: s.principal(r).actor}
	}
	obj := object{"apiVersion": q.gvr.GroupVersion().String(), "kind": managedKinds[k], "metadata": md}
	for key, val := range fields {
		obj[key] = val
	}

	result, err := q.api.Create(r.Context(), &u.Unstructured{Object: obj}, meta.CreateOptions{FieldManager: "cluster-desk"})
	return result, workErr(err)
}

func (q managedResource) patch(in client.ManagedChange, current *u.Unstructured) (*u.Unstructured, error) {
	k, s, ns, r := q.gvr.Resource, q.server, q.namespace, q.request
	fields, buildErr := managedFields(k, ns, in, current)
	if k == "namespaces" && in.Action == "adopt" {
		fields = adoptionFields(current, s.principal(r).actor)
	}
	if buildErr != nil {
		return nil, buildErr
	}
	ops := []object{{"op": "test", "path": "/metadata/uid", "value": in.UID}, {"op": "test", "path": "/metadata/resourceVersion", "value": in.ResourceVersion}}
	for key, val := range fields {
		ops = append(ops, object{"op": "add", "path": "/" + key, "value": val})
	}
	body, marshalErr := json.Marshal(ops)
	if marshalErr != nil {
		return nil, kube.E(400, "Invalid change.")
	}
	result, err := q.api.Patch(r.Context(), in.Name, types.JSONPatchType, body, meta.PatchOptions{FieldManager: "cluster-desk"})
	// A failed JSON Patch version test is reported as Invalid by Kubernetes.
	var status *kube.Error
	if errors.As(err, &status) && status.Code == 422 {
		latest, readErr := q.read(in.Name)
		if readErr == nil && (string(latest.GetUID()) != in.UID || latest.GetResourceVersion() != in.ResourceVersion) {
			return nil, kube.E(409, "Resource changed. Review again.")
		}
	}
	return result, workErr(err)
}
