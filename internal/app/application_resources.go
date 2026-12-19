package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
)

// Only the signed namespace policy can specify a create-only resource. Never
// turn a missing reference, or a signed UID that disappeared, into a create.
type applicationResourceRule struct {
	Kind    string                  `json:"kind"`
	Name    string                  `json:"name"`
	Volumes []applicationVolumeRule `json:"volumes,omitempty"`
}
type applicationVolumeRule struct {
	Class   applicationDelayedClaim `json:"class"`
	SizeGi  int                     `json:"sizeGi"`
	Delayed bool                    `json:"delayed,omitempty"`
}

func (v applicationVolumeRule) option(id string) client.ApplicationVolumeOption {
	return client.ApplicationVolumeOption{Id: id, StorageClass: v.Class.Class, SizeGi: v.SizeGi}
}
func (g applicationApproval) validProvision(p a.Profile) bool {
	if g.Reconciler != "k3s" || len(g.Provision) == 0 || len(g.Provision) > 16 {
		return false
	}
	names := map[string]bool{}
	for id, r := range g.Provision {
		if !kube.Label(id) || !kube.Name(r.Name) || names[r.Name] {
			return false
		}
		names[r.Name] = true
		switch r.Kind {
		case "Secret":
			b := g.Attachments[id]
			if b.Name != r.Name || b.Kind != r.Kind || b.UID != "create" || b.Revision != "create" || len(r.Volumes) != 0 || len(b.Keys) == 0 || len(b.Keys) > 32 {
				return false
			}
			if !slices.ContainsFunc(p.Credentials, func(c a.Credential) bool {
				return c.ID == id && c.RetainOnUninstall && slices.Equal(c.Sources, []string{"existingSecret"}) && slices.Equal(c.RequiredKeys, b.Keys)
			}) {
				return false
			}
			generated := false
			for _, key := range b.Keys {
				switch key {
				case "admin-user":
				case "password", "admin-password", "token", "secret-key":
					generated = true
				default:
					return false
				}
			}
			if !generated {
				return false
			}
		case "PersistentVolumeClaim":
			if g.ClaimUIDs[id] != "create" || len(r.Volumes) == 0 || len(r.Volumes) > 16 || g.Delayed[id].Class != "" || !slices.ContainsFunc(p.Storage, func(m a.Mount) bool {
				return m.Input == id && !m.ReadOnly && m.ClaimTemplate == "" && (m.AccessMode == "" || m.AccessMode == "ReadWriteOnce")
			}) {
				return false
			}
			seen := map[client.ApplicationVolumeOption]bool{}
			for _, v := range r.Volumes {
				if seen[v.option(id)] || v.SizeGi < 1 || v.SizeGi > 1024 || !kube.Name(v.Class.Class) || v.Class.ClassUID == "" || v.Class.Provisioner == "" || v.Class.Provisioner == "kubernetes.io/no-provisioner" {
					return false
				}
				for _, m := range p.Storage {
					if m.Input == id && m.MinimumCapacity != "" {
						min, err := resource.ParseQuantity(m.MinimumCapacity)
						if err != nil || resource.NewQuantity(int64(v.SizeGi)<<30, resource.BinarySI).Cmp(min) < 0 {
							return false
						}
					}
				}
				seen[v.option(id)] = true
			}
		default:
			return false
		}
	}
	return true
}

// The journal stores only the identity returned by a successful create.
// A name collision or lost response can never authorize a pre-existing object.
type provisionedResource struct {
	UID, Revision string
	Option        client.ApplicationVolumeOption
}

func resourceRecordKey(g applicationApproval, id string) string {
	return "application-resource/" + a.Digest([]any{g, id})
}
func (s *Server) resourceRecord(g applicationApproval, id string) (provisionedResource, error) {
	var record provisionedResource
	if s.Activity == nil || s.Activity.db == nil {
		return record, kube.E(503, "Installation journal unavailable")
	}
	err := s.Activity.db.View(func(tx state.Tx) error {
		data := tx.Get(state.Meta, resourceRecordKey(g, id))
		if data == nil {
			return nil
		}
		return json.Unmarshal(data, &record)
	})
	return record, err
}
func (s *Server) bindProvisioned(g applicationApproval) (applicationApproval, bool) {
	resolved := g
	resolved.Attachments = maps.Clone(g.Attachments)
	resolved.ClaimUIDs = maps.Clone(g.ClaimUIDs)
	resolved.Delayed = maps.Clone(g.Delayed)
	for id, r := range g.Provision {
		record, err := s.resourceRecord(g, id)
		if err != nil || record.UID == "" || record.Revision == "" {
			return g, false
		}
		if r.Kind == "Secret" {
			b := g.Attachments[id]
			b.UID = record.UID
			b.Revision = record.Revision
			resolved.Attachments[id] = b
		} else {
			idx := slices.IndexFunc(r.Volumes, func(v applicationVolumeRule) bool { return v.option(id) == record.Option })
			if idx < 0 {
				return g, false
			}
			resolved.ClaimUIDs[id] = record.UID
			if v := r.Volumes[idx]; v.Delayed {
				if resolved.Delayed == nil {
					resolved.Delayed = map[string]applicationDelayedClaim{}
				}
				resolved.Delayed[id] = v.Class
			}
		}
	}
	return resolved, true
}

func (s *Server) createResource(ctx context.Context, api typed.CoreV1Interface, scope applicationScope, g applicationApproval, id string, choice client.ApplicationVolumeOption) error {
	conflict := kube.E(409, "Cannot verify resource creation. Inspect the namespace before retrying. Existing resources are never replaced.")
	if scope.Cluster != g.Cluster || scope.Namespace != g.Namespace || scope.NamespaceUID != g.NamespaceUID {
		return conflict
	}
	old, err := s.resourceRecord(g, id)
	if err != nil {
		return conflict
	}
	if old.UID != "" {
		if old.Option != choice {
			return conflict
		}
		return nil
	}
	r := g.Provision[id]
	metadata := meta.ObjectMeta{Name: r.Name, Namespace: g.Namespace}
	var m meta.ObjectMeta
	switch r.Kind {
	case "Secret":
		data := map[string][]byte{}
		for _, key := range g.Attachments[id].Keys {
			if key == "admin-user" {
				data[key] = []byte("admin")
				continue
			}
			var raw [32]byte
			rand.Read(raw[:])
			data[key] = []byte(base64.RawURLEncoding.EncodeToString(raw[:]))
		}
		immutable := true
		created, e := api.Secrets(g.Namespace).Create(ctx, &core.Secret{ObjectMeta: metadata, Type: core.SecretTypeOpaque, Immutable: &immutable, Data: data}, meta.CreateOptions{})
		if e != nil || created.Type != core.SecretTypeOpaque || created.Immutable == nil || !*created.Immutable || !maps.EqualFunc(data, created.Data, bytes.Equal) {
			return conflict
		}
		m = created.ObjectMeta
	case "PersistentVolumeClaim":
		if !slices.ContainsFunc(r.Volumes, func(v applicationVolumeRule) bool { return v.option(id) == choice }) {
			return conflict
		}
		mode := core.PersistentVolumeFilesystem
		size := resource.MustParse(fmt.Sprintf("%dGi", choice.SizeGi))
		spec := core.PersistentVolumeClaimSpec{StorageClassName: &choice.StorageClass, VolumeMode: &mode, AccessModes: []core.PersistentVolumeAccessMode{core.ReadWriteOnce}, Resources: core.VolumeResourceRequirements{Requests: core.ResourceList{core.ResourceStorage: size}}}
		created, e := api.PersistentVolumeClaims(g.Namespace).Create(ctx, &core.PersistentVolumeClaim{ObjectMeta: metadata, Spec: spec}, meta.CreateOptions{})
		if e != nil {
			return conflict
		}
		v := created.Spec
		if v.StorageClassName == nil || *v.StorageClassName != choice.StorageClass || v.VolumeMode == nil || *v.VolumeMode != mode || !slices.Equal(v.AccessModes, spec.AccessModes) || v.Resources.Requests.Storage().Cmp(size) != 0 || v.Selector != nil || v.DataSource != nil || v.DataSourceRef != nil || v.VolumeAttributesClassName != nil || v.VolumeName != "" {
			return conflict
		}
		m = created.ObjectMeta
	default:
		return conflict
	}
	if m.UID == "" || m.ResourceVersion == "" || m.Name != r.Name || m.Namespace != g.Namespace || m.DeletionTimestamp != nil || len(m.OwnerReferences) > 0 {
		return conflict
	}
	rec := provisionedResource{string(m.UID), m.ResourceVersion, choice}
	return s.Activity.db.Update(func(tx state.Tx) error {
		key := resourceRecordKey(g, id)
		if tx.Get(state.Meta, key) != nil {
			return conflict
		}
		if err := putRecord(tx, state.Meta, key, rec); err != nil {
			return err
		}
		entry := ActivityEntry{Time: time.Now(), Actor: scope.Actor, Namespace: scope.Namespace, Resource: r.Name, Action: "Created retained application " + r.Kind, RequestID: deskID(), Status: 201}
		return putRecord(tx, state.Activity, activityKey(entry, entry.RequestID), entry)
	})
}
