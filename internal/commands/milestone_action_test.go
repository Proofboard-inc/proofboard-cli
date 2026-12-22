package commands

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	pbauth "github.com/proofboard/proofboard/internal/auth"
	"github.com/proofboard/proofboard/internal/model"
	"github.com/proofboard/proofboard/internal/state"
)

// clusterServer answers PATCH /api/v1/projects/:id/clusters/:clusterId/
// approve|dismiss for the one project that owns the cluster and 404s for
// every other project, as the backend does (issue #61).
type clusterServer struct {
	mu        sync.Mutex
	owner     string
	clusterID string
	calls     []string
}

func (s *clusterServer) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.calls = append(s.calls, r.Method+" "+r.URL.Path)
		s.mu.Unlock()
		for _, action := range []string{"approve", "dismiss"} {
			if r.Method == http.MethodPatch && r.URL.Path == "/api/v1/projects/"+s.owner+"/clusters/"+s.clusterID+"/"+action {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"success":true,"data":{"_id":"x"}}`))
				return
			}
		}
		// What the real backend does for a cluster that is not in the
		// project: 200 with no data (22 Dec 2026). A 404 is handled the same.
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/v1/projects/404-") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Project not found"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":null}`))
	}
}

func setupMilestoneTest(t *testing.T, server *clusterServer, linkedProjects ...string) {
	t.Helper()
	homeDir := t.TempDir()
	setTestHome(t, homeDir)
	httpServer := httptest.NewServer(server.handler(t))
	t.Cleanup(httpServer.Close)
	t.Setenv("PROOFBOARD_API_BASE_URL", httpServer.URL)
	if err := pbauth.NewCredentialStore(homeDir).Save(context.Background(), model.Credentials{Token: "token"}); err != nil {
		t.Fatalf("save credentials: %v", err)
	}
	linked := map[string]model.LinkedRepoState{}
	for i, projectID := range linkedProjects {
		repoHash := "repo-" + string(rune('a'+i))
		linked[repoHash] = model.LinkedRepoState{RepoHash: repoHash, ProjectID: projectID}
	}
	if err := state.NewStore(homeDir).Save(context.Background(), model.State{LinkedRepos: linked}); err != nil {
		t.Fatalf("save state: %v", err)
	}
	// Run outside any git repository so the current-repo shortcut does not
	// apply and the linked-project search is what is under test.
	previousDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(homeDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(previousDir) })
}

func TestMilestoneActionPublishesClusterInItsLinkedProject(t *testing.T) {
	server := &clusterServer{owner: "project-2", clusterID: "cluster-1"}
	setupMilestoneTest(t, server, "404-project", "project-1", "project-2")

	var out bytes.Buffer
	cmd := newMilestoneActionCommand(context.Background(), &out)
	cmd.SetArgs([]string{"publish", "cluster-1"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("milestone publish: %v", err)
	}
	want := "PATCH /api/v1/projects/project-2/clusters/cluster-1/approve"
	if last := server.calls[len(server.calls)-1]; last != want {
		t.Fatalf("last call = %q, want %q (all: %v)", last, want, server.calls)
	}
	for _, call := range server.calls {
		if strings.Contains(call, "milestone-bundles") {
			t.Fatalf("old milestone-bundles route still called: %v", server.calls)
		}
	}
}

func TestMilestoneSkipDismissesClusterForGivenProject(t *testing.T) {
	server := &clusterServer{owner: "project-9", clusterID: "cluster-7"}
	setupMilestoneTest(t, server, "project-1")

	var out bytes.Buffer
	cmd := newMilestoneCommand(context.Background(), &out)
	cmd.SetArgs([]string{"skip", "cluster-7", "--project", "project-9"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("milestone skip: %v", err)
	}
	if len(server.calls) != 1 || server.calls[0] != "PATCH /api/v1/projects/project-9/clusters/cluster-7/dismiss" {
		t.Fatalf("calls = %v, want only the dismiss on project-9", server.calls)
	}
	if !strings.Contains(out.String(), "Milestone skipped.") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestMilestonePublishSendsSummary(t *testing.T) {
	server := &clusterServer{owner: "project-1", clusterID: "cluster-1"}
	setupMilestoneTest(t, server, "project-1")

	var out bytes.Buffer
	cmd := newMilestoneCommand(context.Background(), &out)
	cmd.SetArgs([]string{"publish", "cluster-1", "--summary", "Shipped billing"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("milestone publish: %v", err)
	}
	if !strings.Contains(out.String(), "Milestone published.") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestMilestoneActionReportsClusterNotInAnyLinkedProject(t *testing.T) {
	server := &clusterServer{owner: "someone-else", clusterID: "cluster-1"}
	setupMilestoneTest(t, server, "project-1", "project-2")

	var out bytes.Buffer
	cmd := newMilestoneActionCommand(context.Background(), &out)
	cmd.SetArgs([]string{"publish", "cluster-1"})
	err := cmd.ExecuteContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "--project") {
		t.Fatalf("error = %v, want a not-found error that mentions --project", err)
	}
}

func TestMilestoneActionWithoutLinkedProjectAsksForProject(t *testing.T) {
	server := &clusterServer{owner: "project-1", clusterID: "cluster-1"}
	setupMilestoneTest(t, server)

	var out bytes.Buffer
	cmd := newMilestoneActionCommand(context.Background(), &out)
	cmd.SetArgs([]string{"ignore", "cluster-1"})
	err := cmd.ExecuteContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "--project") {
		t.Fatalf("error = %v, want a hint to pass --project", err)
	}
	if len(server.calls) != 0 {
		t.Fatalf("calls = %v, want none", server.calls)
	}
}
