package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var proposalID = regexp.MustCompile("^[A-Za-z0-9_-]+$")

func automationPath(ns string) (string, error) {
	if !label.MatchString(ns) || len(ns) > 63 {
		return "", errors.New("invalid namespace")
	}
	return "/api/v1/namespaces/" + ns + "/", nil
}

func (c *Client) ReviewWorkloadProposal(ctx context.Context, ns string, req WorkloadProposalRequest) (WorkloadProposal, error) {
	path, e := automationPath(ns)
	if e != nil {
		return WorkloadProposal{}, e
	}
	return imageChange[WorkloadProposal](ctx, c, path+"workload-proposals/review", req)
}
func (c *Client) ApplyWorkloadProposal(ctx context.Context, ns string, req WorkloadProposalRequest) (WorkloadProposal, error) {
	path, e := automationPath(ns)
	if e != nil {
		return WorkloadProposal{}, e
	}
	return imageChange[WorkloadProposal](ctx, c, path+"workload-proposals/apply", req)
}
func (c *Client) WorkloadProposal(ctx context.Context, ns, id string) (WorkloadProposal, error) {
	path, e := automationPath(ns)
	if e != nil {
		return WorkloadProposal{}, e
	}
	if len(id) == 0 || len(id) > 5000 || !proposalID.MatchString(id) {
		return WorkloadProposal{}, errors.New("invalid proposal ID")
	}
	return requestExtensionJSON[WorkloadProposal](ctx, c, http.MethodGet, path+"workload-proposals/"+id, nil)
}

func deploymentPath(ns, name string) (string, error) {
	if len(name) > 253 {
		return "", errors.New("invalid deployment")
	}
	for _, part := range strings.Split(name, ".") {
		if len(part) > 63 || !label.MatchString(part) {
			return "", errors.New("invalid deployment")
		}
	}
	return automationPath(ns)
}

func (c *Client) Autoscalers(ctx context.Context, ns, deployment string) (HorizontalReport, error) {
	path, e := deploymentPath(ns, deployment)
	if e != nil {
		return HorizontalReport{}, e
	}
	return requestExtensionJSON[HorizontalReport](ctx, c, http.MethodGet, path+"autoscalers?deployment="+url.QueryEscape(deployment), nil)
}
func (c *Client) ReviewAutoscaler(ctx context.Context, ns string, req HorizontalChange) (HorizontalReport, error) {
	path, e := deploymentPath(ns, req.Target.Name)
	if e != nil {
		return HorizontalReport{}, e
	}
	return imageChange[HorizontalReport](ctx, c, path+"autoscalers/review", req)
}
func (c *Client) ApplyAutoscaler(ctx context.Context, ns string, req HorizontalChange) (HorizontalReport, error) {
	path, e := deploymentPath(ns, req.Target.Name)
	if e != nil {
		return HorizontalReport{}, e
	}
	return imageChange[HorizontalReport](ctx, c, path+"autoscalers/apply", req)
}

func (c *Client) WorkloadPublishing(ctx context.Context, ns, name, uid string) (WorkloadPublishing, error) {
	path, e := deploymentPath(ns, name)
	if e != nil {
		return WorkloadPublishing{}, e
	}
	if uid == "" {
		return WorkloadPublishing{}, errors.New("expected deployment UID")
	}
	return requestExtensionJSON[WorkloadPublishing](ctx, c, http.MethodGet, path+"workload-publishing/"+name+"?uid="+url.QueryEscape(uid), nil)
}
