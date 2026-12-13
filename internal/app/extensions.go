package app

import (
	"context"
	"net/http"
	"os"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

const extensionReviewRoute = "POST /api/v1/extensions/review"

func (s *Server) canReviewExtensions(r *http.Request) bool {
	return s.writable(r) && (s.Mode == "local" || s.allNamespaceAdmin(r))
}

func (s *Server) extensions(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	if s.Mode == "cluster" {
		if err := kube.VerifyCaller(r.Context(), c, s.Cluster.Base); err != nil {
			return err
		}
	}
	inventory := s.Modules.Extensions(s.canReviewExtensions(r))
	inventory.Offers = catalog.ViewerOffers()
	if s.canReviewExtensions(r) {
		bundled, err := (catalog.Bundled{}).Packages()
		if err != nil {
			inventory.RegistryError = "Bundled catalog verification failed."
		} else {
			inventory.Packages = append(bundled, inventory.Packages...)
		}
	}
	output(w, http.StatusOK, inventory)
	return nil
}

func (s *Server) reviewExtension(cache *reviews) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var input client.ExtensionRequest
		// JSON can escape each byte of a 64 KiB manifest as six ASCII bytes.
		if err := decodeLimit(w, r, &input, 400<<10); err != nil {
			return err
		}
		plan, err := s.Modules.Review(input)
		if err != nil {
			return err
		}
		scope := input.AccessNamespace
		if scope != "" && !kube.Label(scope) {
			return kube.E(400, "Invalid permission review namespace")
		}
		if plan.Candidate != nil {
			resources := make([]modules.InventoryResource, 0, len(plan.Candidate.Permissions))
			for _, p := range plan.Candidate.Permissions {
				resources = append(resources, modules.InventoryResource{Group: p.Group, Version: p.Version, Resource: p.Resource, Kind: p.Kind})
			}
			ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
			defer cancel()
			report, err := s.checkModuleAccess(ctx, r, c, cache, resources, scope, true)
			if err != nil {
				return err
			}
			for _, row := range report.Resources {
				plan.Dependencies = append(plan.Dependencies, dependency(row))
				label := row.Resource + "." + row.Group + " (all namespaces). "
				if scope != "" {
					label = row.Resource + "." + row.Group + " (" + scope + "). "
				}
				switch row.State {
				case "incompatible":
					return kube.E(422, label+row.Reason)
				case "allowed":
					continue
				default:
					plan.Warnings = append(plan.Warnings, label+row.Reason)
				}
			}
		}
		hostNS, account := "", ""
		if s.Mode == "managed" {
			hostNS = os.Getenv("CLUSTERDESK_HOST_NAMESPACE")
			account = os.Getenv("CLUSTERDESK_HOST_ACCOUNT")
		}
		if err := viewerAccess(&plan, scope, hostNS, account); err != nil {
			return err
		}
		if audit, ok := w.(*activityWriter); ok {
			if plan.Current != nil {
				audit.resource = plan.Current.Name
			} else if plan.Candidate != nil {
				audit.resource = plan.Candidate.Name
			}
			// Only verified identities and projections belong in Activity. Never persist
			// the request, package files, signatures or exported Kubernetes objects.
			audit.extension = &client.ExtensionReviewRecord{
				Action: plan.Action, Signer: plan.Signer,
				AccessNamespace: plan.AccessNamespace, AccessSubject: plan.AccessSubject, AccessRisk: plan.AccessRisk, BaseRevision: input.Revision, TargetRevision: plan.Revision,
				Current: plan.Current, Candidate: plan.Candidate,
			}
		}
		output(w, http.StatusOK, plan)
		return nil
	}
}

// Package signatures authenticate field declarations, not installation code.
// Only exact APIs in our controller catalog can recommend a setup review.
func dependency(row client.ResourceCapability) client.ApplicationDependency {
	d := client.ApplicationDependency{Group: row.Group, Version: row.Version, Resource: row.Resource, Kind: row.Kind, State: row.State}
	if row.State != "missing" || row.Verb != "list" {
		return d
	}
	switch (modules.InventoryResource{Group: row.Group, Version: row.Version, Resource: row.Resource, Kind: row.Kind}) {
	case modules.InventoryResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates", Kind: "Certificate"},
		modules.InventoryResource{Group: "cert-manager.io", Version: "v1", Resource: "issuers", Kind: "Issuer"}:
		d.Controller = "cert-manager"
	case modules.InventoryResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "gitrepositories", Kind: "GitRepository"},
		modules.InventoryResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "ocirepositories", Kind: "OCIRepository"},
		modules.InventoryResource{Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations", Kind: "Kustomization"},
		modules.InventoryResource{Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases", Kind: "HelmRelease"}:
		d.Controller = "flux"
	}
	return d
}
