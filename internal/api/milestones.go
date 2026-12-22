package api

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// A milestone bundle on the backend is the MilestoneCluster entity. Both
// actions live under the owning project and accept the CLI token
// (proofboard-backend issue #61):
//
//	PATCH /api/v1/projects/:id/clusters/:clusterId/approve  {"outcomeSummary"?}
//	PATCH /api/v1/projects/:id/clusters/:clusterId/dismiss
//
// Both answer 404 when the cluster is not in that project or the caller does
// not own the project.

// ApproveMilestoneCluster publishes a detected milestone. outcomeSummary is
// optional (the backend accepts up to 1000 characters) and is omitted when
// empty.
func (c Client) ApproveMilestoneCluster(ctx context.Context, token, projectID, clusterID, outcomeSummary string) error {
	path, err := milestoneClusterPath(projectID, clusterID, "approve")
	if err != nil {
		return fmt.Errorf("approve milestone: %w", err)
	}
	body := map[string]string{}
	if summary := strings.TrimSpace(outcomeSummary); summary != "" {
		body["outcomeSummary"] = summary
	}
	return c.patchJSON(ctx, path, token, body, nil)
}

// DismissMilestoneCluster dismisses a detected milestone without publishing it.
func (c Client) DismissMilestoneCluster(ctx context.Context, token, projectID, clusterID string) error {
	path, err := milestoneClusterPath(projectID, clusterID, "dismiss")
	if err != nil {
		return fmt.Errorf("dismiss milestone: %w", err)
	}
	return c.patchJSON(ctx, path, token, nil, nil)
}

func milestoneClusterPath(projectID, clusterID, action string) (string, error) {
	projectID = strings.TrimSpace(projectID)
	clusterID = strings.TrimSpace(clusterID)
	if projectID == "" {
		return "", fmt.Errorf("project id is required")
	}
	if clusterID == "" {
		return "", fmt.Errorf("milestone id is required")
	}
	return fmt.Sprintf("/api/v1/projects/%s/clusters/%s/%s",
		url.PathEscape(projectID), url.PathEscape(clusterID), action), nil
}
