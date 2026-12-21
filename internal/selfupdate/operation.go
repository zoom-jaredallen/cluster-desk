package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type Plan struct {
	DeploymentUID, ClaimUID                               string
	NamespaceUID, Release, Namespace, Installed, Identity string
	Revision                                              int
}
type Request struct {
	ID, Binding, Actor, Target, Chart, Index string
	Plan                                     Plan
	FeedRevision                             int
	Expires                                  time.Time
	Backup, Running                          string
}
type Status struct {
	Plan      Plan
	Observed  time.Time
	ID, Phase string
	Floor     int
}

func (s Status) Active(r Request) bool {
	if r.ID == "" {
		return false
	}
	if s.ID != r.ID {
		return true
	}
	switch s.Phase {
	case "complete", "restored", "blocked":
		return false
	}
	return true
}

type Maps interface {
	Get(context.Context, string, meta.GetOptions) (*core.ConfigMap, error)
	Update(context.Context, *core.ConfigMap, meta.UpdateOptions) (*core.ConfigMap, error)
}
type Store struct {
	Client Maps
	Name   string
}
type Record struct {
	Request         Request
	Status          Status
	request, status *core.ConfigMap
}

func (s Store) Read(ctx context.Context) (Record, error) {
	var r Record
	var err error
	for _, item := range []struct {
		suffix string
		dest   any
		cm     **core.ConfigMap
	}{{"-request", &r.Request, &r.request}, {"-status", &r.Status, &r.status}} {
		cm, e := s.Client.Get(ctx, s.Name+item.suffix, meta.GetOptions{})
		if e != nil {
			return r, e
		}
		if raw := cm.Data["record"]; raw != "" {
			if err = json.Unmarshal([]byte(raw), item.dest); err != nil {
				return r, err
			}
		}
		*item.cm = cm
	}
	return r, nil
}
func (s Store) write(ctx context.Context, cm *core.ConfigMap, value any) error {
	if cm == nil || cm.ResourceVersion == "" {
		return errors.New("missing operation revision")
	}
	raw, e := json.Marshal(value)
	if e != nil {
		return e
	}
	cp := cm.DeepCopy()
	if cp.Data == nil {
		cp.Data = map[string]string{}
	}
	cp.Data["record"] = string(raw)
	_, e = s.Client.Update(ctx, cp, meta.UpdateOptions{})
	return e
}
func (s Store) Submit(ctx context.Context, r Record) error { return s.write(ctx, r.request, r.Request) }
func (s Store) Report(ctx context.Context, r Record) error { return s.write(ctx, r.status, r.Status) }
