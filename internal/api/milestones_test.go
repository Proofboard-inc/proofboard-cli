package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The backend's milestone bundle is the MilestoneCluster entity, acted on
// through PATCH /projects/:id/clusters/:clusterId/approve|dismiss
// (proofboard-backend issue #61). The old POST .../milestone-bundles/:id/
// approve|decline routes never existed on the server.
func TestMilestoneClusterAPI(t *testing.T) {
	var approveBody, dismissBody []byte
	approveCalled, dismissCalled := false, false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer token" {
			t.Errorf("authorization = %q", got)
		}
		switch r.URL.Path {
		case "/api/v1/projects/project-1/clusters/cluster-1/approve":
			if r.Method != http.MethodPatch {
				t.Errorf("approve method = %s, want PATCH", r.Method)
			}
			approveCalled = true
			approveBody, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"success":true,"data":{"_id":"cluster-1","status":"approved"}}`))
		case "/api/v1/projects/project-1/clusters/cluster-1/dismiss":
			if r.Method != http.MethodPatch {
				t.Errorf("dismiss method = %s, want PATCH", r.Method)
			}
			dismissCalled = true
			dismissBody, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"success":true,"data":{"_id":"cluster-1","status":"dismissed"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client := NewClient(server.URL, "", "", "")

	if err := client.ApproveMilestoneCluster(context.Background(), "token", "project-1", "cluster-1", "Shipped the billing page"); err != nil {
		t.Fatalf("ApproveMilestoneCluster() error: %v", err)
	}
	if !approveCalled {
		t.Fatal("approve endpoint not called")
	}
	var payload map[string]string
	if err := json.Unmarshal(approveBody, &payload); err != nil {
		t.Fatalf("approve body %q: %v", approveBody, err)
	}
	if payload["outcomeSummary"] != "Shipped the billing page" {
		t.Fatalf("approve outcomeSummary = %q", payload["outcomeSummary"])
	}

	if err := client.DismissMilestoneCluster(context.Background(), "token", "project-1", "cluster-1"); err != nil {
		t.Fatalf("DismissMilestoneCluster() error: %v", err)
	}
	if !dismissCalled {
		t.Fatal("dismiss endpoint not called")
	}
	if len(dismissBody) != 0 {
		t.Fatalf("dismiss body = %q, want none", dismissBody)
	}
}

func TestMilestoneClusterApproveWithoutSummarySendsNoSummary(t *testing.T) {
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"success":true,"data":{"_id":"c"}}`))
	}))
	t.Cleanup(server.Close)
	client := NewClient(server.URL, "", "", "")
	if err := client.ApproveMilestoneCluster(context.Background(), "token", "p", "c", ""); err != nil {
		t.Fatalf("ApproveMilestoneCluster() error: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("approve body %q: %v", body, err)
	}
	if _, present := payload["outcomeSummary"]; present {
		t.Fatalf("empty summary was sent: %s", body)
	}
}

func TestMilestoneClusterRequiresIDs(t *testing.T) {
	client := NewClient("http://127.0.0.1:1", "", "", "")
	if err := client.ApproveMilestoneCluster(context.Background(), "token", "", "c", ""); err == nil {
		t.Fatal("approve without project id should fail")
	}
	if err := client.DismissMilestoneCluster(context.Background(), "token", "p", ""); err == nil {
		t.Fatal("dismiss without cluster id should fail")
	}
}

// The backend answers 200 with "data": null when the cluster is not in the
// project it was addressed through (seen live on 22 Dec 2026), so an empty
// result must not read as success.
func TestMilestoneClusterNotInProjectIsNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"message":"Cluster dismissed","data":null}`))
	}))
	t.Cleanup(server.Close)
	client := NewClient(server.URL, "", "", "")
	if err := client.DismissMilestoneCluster(context.Background(), "token", "p", "c"); !errors.Is(err, ErrMilestoneNotFound) {
		t.Fatalf("dismiss error = %v, want ErrMilestoneNotFound", err)
	}
	if err := client.ApproveMilestoneCluster(context.Background(), "token", "p", "c", ""); !errors.Is(err, ErrMilestoneNotFound) {
		t.Fatalf("approve error = %v, want ErrMilestoneNotFound", err)
	}
}
