package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"

	"clusterdesk.local/clusterdesk/internal/modules"
)

func loadModules(mode string) (*modules.Registry, error) {
	dir, key := os.Getenv("CLUSTERDESK_MODULE_DIR"), os.Getenv("CLUSTERDESK_MODULE_PUBLIC_KEY")
	policy, repos := os.Getenv("CLUSTERDESK_PUBLISHER_POLICY"), os.Getenv("CLUSTERDESK_REPOSITORY_DIR")
	if policy != "" {
		return modules.NewWithPublishers(dir, key, policy, repos)
	}
	if repos != "" {
		return nil, errors.New("repository snapshots require a separate publisher policy")
	}
	if key != "" {
		return modules.NewVerified(dir, key)
	}
	if dir != "" && mode != "local" && os.Getenv("CLUSTERDESK_ALLOW_UNSIGNED_V1") != "true" {
		return nil, errors.New("configure CLUSTERDESK_MODULE_PUBLIC_KEY for external viewers or explicitly allow legacy unsigned v1 with CLUSTERDESK_ALLOW_UNSIGNED_V1=true")
	}
	return modules.New(dir)
}

// Git authorizes a rollout separately from a preview. Log the loaded identities
// and read projections even when the change was made outside Cluster Desk.
func logLoadedExtensions(reg *modules.Registry) {
	snapshot := reg.Extensions(true)
	log.Printf("viewer snapshot revision=%s signer=%s count=%d", snapshot.Revision, snapshot.Signer, len(snapshot.Items))
	for _, item := range snapshot.Items {
		data, _ := json.Marshal(item)
		log.Printf("loaded viewer %s", data)
	}
}
