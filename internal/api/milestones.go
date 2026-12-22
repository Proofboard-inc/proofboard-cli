package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrMilestoneNotFound means the project holds no such milestone. The backend
// answers that with 200 and "data": null rather than a 404 (seen live on
// 22 Dec 2026), so the response body is what tells it apart from success.
var ErrMilestoneNotFound = errors.New("milestone not found in this project")

// milestoneActionResponse is the part of the approve/dismiss answer that says
// whether a cluster was actually changed.
type milestoneActionResponse struct {
	Data json.RawMessage `json:"data"`
}

func (r milestoneActionResponse) changed() bool {
	data := strings.TrimSpace(string(r.Data))
	return data != "" && data != "null"
}

// A milestone bundle on the backend is the MilestoneCluster entity. Both
// actions live under the owning project and accept the CLI token
// (proofboard-backend issue #61):
//
//	PATCH /api/v1/projects/:id/clusters/:clusterId/approve  {"outcomeSummary"?}
//	PATCH /api/v1/projects/:id/clusters/:clusterId/dismiss
//
// Both answer 404 when the caller does not own the project, and 200 with
// "data": null when the cluster is not in it (ErrMilestoneNotFound).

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
	var response milestoneActionResponse
	if err := c.patchJSON(ctx, path, token, body, &response); err != nil {
		return err
	}
	if !response.changed() {
		return ErrMilestoneNotFound
	}
	return nil
}

// DismissMilestoneCluster dismisses a detected milestone without publishing it.
func (c Client) DismissMilestoneCluster(ctx context.Context, token, projectID, clusterID string) error {
	path, err := milestoneClusterPath(projectID, clusterID, "dismiss")
	if err != nil {
		return fmt.Errorf("dismiss milestone: %w", err)
	}
	var response milestoneActionResponse
	if err := c.patchJSON(ctx, path, token, nil, &response); err != nil {
		return err
	}
	if !response.changed() {
		return ErrMilestoneNotFound
	}
	return nil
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
