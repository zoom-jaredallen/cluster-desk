package app

import (
	"net/http"
	"os"
	"strconv"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func lhCommandInput(key string, in client.LonghornIntent) (client.LonghornCommand, map[string]any, error) {
	var cmd client.LonghornCommand
	for _, c := range lhCommands(key) {
		if c.Action == in.Action {
			cmd = c
			break
		}
	}
	if cmd.Action == "" {
		return cmd, nil, kube.E(403, "This Longhorn operation is disabled.")
	}
	if !lhValidName(key, in.Name) || cmd.Create && (in.UID != "" || in.Revision != "") {
		return cmd, nil, kube.E(400, "Invalid Longhorn identity.")
	}
	body, err := lhValues(cmd, in.Values)
	return cmd, body, err
}

// Both preview and apply re-read ownership and revision before resolving the
// requested action. Creation instead depends on the target still being absent.
func (p *lhPlan) bindTarget(key string, in client.LonghornIntent, cmd client.LonghornCommand) (*u.Unstructured, error) {
	if cmd.Create {
		if in.Manifest != "" {
			return nil, storageStaleReview
		}
		if cmd.Action == "create" {
			if _, err := p.get(key, in.Name, true); err != nil {
				return nil, err
			}
			p.body["name"] = in.Name
		} else if in.Name != key {
			return nil, kube.E(400, "Invalid generated resource target.")
		}
		return nil, nil
	}
	obj, e := p.get(key, in.Name, false)
	if e != nil {
		return nil, e
	}
	if string(obj.GetUID()) != in.UID || obj.GetResourceVersion() != in.Revision {
		return nil, storageStaleReview
	}

	p.managed = lhManaged(obj) || key == "settings" && lhChartKey(in.Name) != "" && os.Getenv("CLUSTERDESK_LONGHORN_FLUX_RELEASE") != ""
	if p.managed && (!lhDesired(in.Action) || in.Manifest == "") {
		return nil, kube.E(409, "Change this resource at its verified management source.")
	}
	if !p.managed && in.Manifest != "" {
		return nil, storageStaleReview
	}
	p.owner = lhProject(key, obj).Fields["ownerName"]
	if key == "backupbackingimages" {
		p.owner = longhornString(obj.Object, "spec", "backingImage")
	}
	p.lastSync = longhornString(obj.Object, "status", "lastSyncedAt")
	p.path += "/" + in.Name + "?action=" + in.Action
	return obj, p.resolve(key, in, obj)
}

// Restore and clone resolve to a new volume. Validate the destination after
// binding the source so the same placement policy also applies to them.
func (p *lhPlan) prepareDestination(key string, in client.LonghornIntent, cmd client.LonghornCommand) error {
	body := p.body
	if key == "backuptargets" && body["pollInterval"] != nil {
		d, _ := time.ParseDuration(in.Values["pollInterval"])
		if d%time.Second != 0 {
			return kube.E(400, "Use whole seconds.")
		}
		body["pollInterval"] = strconv.FormatInt(int64(d/time.Second), 10)
	}
	if p.path == "volumes" {
		if body["dataLocality"] == "strict-local" && body["numberOfReplicas"] != int64(1) || body["dataEngine"] == "v1" && body["frontend"] == "ublk" || body["dataEngine"] == "v2" && body["frontend"] == "iscsi" {
			return kube.E(400, "Incompatible volume placement or frontend.")
		}
		if cmd.Action != "create" {
			if _, err := p.get("volumes", in.Values["name"], true); err != nil {
				return err
			}
		}
	}

	return nil
}

func checkJobParameters(parameters map[string]string) error {
	for k, v := range parameters {
		if k == "full-backup-interval" {
			if n, e := strconv.Atoi(v); e == nil && n >= 0 {
				continue
			}
		}
		if k == "volume-backup-policy" && (v == "if-not-present" || v == "always" || v == "disabled") {
			continue
		}
		return kube.E(400, "Check the recurring job policy and full backup interval.")
	}

	return nil
}

func (p *lhPlan) checkSetting(s *Server, h *http.Client, in client.LonghornIntent) error {
	var live struct {
		Name, Value string
		Definition  map[string]any
	}
	if err := s.lhManager(p.longhornRequest, h, "GET", "settings/"+in.Name, nil, &live); err != nil {
		return err
	}
	if live.Name != in.Name || live.Definition["readOnly"] != false || live.Definition["required"] == true && p.body["value"] == "" {
		return kube.E(409, "This setting is read-only or requires a value.")
	}
	if err := lhSetting(live.Definition, live.Value, in.Values["value"]); err != nil {
		return err
	}
	p.versions = append(p.versions, signReview(live))
	return nil
}

func (p *lhPlan) checkProvider(s *Server, h *http.Client, key string, in client.LonghornIntent, bundleKey func(string) string) error {
	if key == "supportbundles" && in.Action == "download" {
		node := lhBundleAccess(bundleKey(in.UID), "")
		if node == "" {
			return kube.E(403, "Only the requesting operator can download a bundle within 30 minutes of generation on this host.")
		}
		p.path = "supportbundles/" + node + "/" + in.Name + "/download"
		p.method = "GET"
	}
	if key == "backingimages" && in.Action == "create" {
		return p.imageSource()
	}
	if key == "recurringjobs" && p.body["parameters"] != nil {
		return checkJobParameters(p.body["parameters"].(map[string]string))
	}
	if key == "settings" {
		return p.checkSetting(s, h, in)
	}

	return nil
}
