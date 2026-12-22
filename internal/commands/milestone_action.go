package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/proofboard/proofboard/internal/api"
	pbgit "github.com/proofboard/proofboard/internal/git"
	"github.com/spf13/cobra"
)

// milestoneActionOptions carries what a milestone action needs besides the
// verb and the milestone id. A milestone (the backend's MilestoneCluster) is
// addressed through its project, so the project id is needed too.
type milestoneActionOptions struct {
	// projectID, when set, is the only project tried. Otherwise the project
	// is found among the linked repositories (see milestoneProjectCandidates).
	projectID string
	// outcomeSummary is sent with "publish" when set.
	outcomeSummary string
}

// newMilestoneActionCommand stays hidden: it's now reached only via the
// notification-activation callback path (notify-activate ->
// ActivateWorkspaceAction -> runMilestoneAction in
// internal/notifications/workspace.go), which remains available for the
// `proofboard notify --kind milestone` manual/test path even though nothing
// automatically raises an OS-level milestone notification anymore. The
// user-facing equivalent is the `proofboard milestone publish|skip`
// subcommands in milestone.go, which call the same executeMilestoneBundleAction
// below.
func newMilestoneActionCommand(ctx context.Context, out io.Writer) *cobra.Command {
	var options milestoneActionOptions
	cmd := &cobra.Command{
		Use:    "milestone-action publish|ignore bundle-id",
		Short:  "Handle a Career Agent milestone action",
		Hidden: true,
		Args:   cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeMilestoneBundleAction(ctx, out, args[0], args[1], options)
		},
	}
	cmd.Flags().StringVar(&options.projectID, "project", "", "id of the project the milestone belongs to")
	cmd.SetOut(out)
	return cmd
}

// executeMilestoneBundleAction publishes ("publish") or dismisses ("ignore")
// a milestone through PATCH /api/v1/projects/:id/clusters/:clusterId/
// approve|dismiss. Shared by the hidden milestone-action command above and
// the friendly `proofboard milestone publish|skip` subcommands in
// milestone.go.
//
// The milestone id printed by the CLI does not carry its project, so unless
// --project is given each linked project is tried in turn, the current
// repository's first. The backend answers 404 for a project that does not
// hold the milestone (or 200 with no data, which is what it really sends),
// which changes nothing, so trying the next one is safe.
func executeMilestoneBundleAction(ctx context.Context, out io.Writer, action, bundleID string, options milestoneActionOptions) error {
	if action != "publish" && action != "ignore" {
		return fmt.Errorf("unsupported milestone action %q", action)
	}
	runtime, err := loadRuntime(ctx)
	if err != nil {
		return fmt.Errorf("milestone action: %w", err)
	}
	projectIDs, err := milestoneProjectCandidates(ctx, runtime, options.projectID)
	if err != nil {
		return err
	}
	if _, err := loadOrAuthCredentials(ctx, out, runtime); err != nil {
		return fmt.Errorf("milestone action authenticate: %w", err)
	}
	return retryAfterAuth(ctx, out, "milestone action", func() error {
		credentials, loadErr := runtime.credentials.Load(ctx)
		if loadErr != nil {
			return fmt.Errorf("load milestone credentials: %w", loadErr)
		}
		for _, projectID := range projectIDs {
			var actionErr error
			if action == "publish" {
				actionErr = runtime.api.ApproveMilestoneCluster(ctx, credentials.Token, projectID, bundleID, options.outcomeSummary)
			} else {
				actionErr = runtime.api.DismissMilestoneCluster(ctx, credentials.Token, projectID, bundleID)
			}
			if !isNotFound(actionErr) {
				return actionErr
			}
		}
		if options.projectID != "" {
			return fmt.Errorf("milestone %s was not found in project %s (check the ids, or that you own the project)", bundleID, options.projectID)
		}
		return fmt.Errorf("milestone %s was not found in any of your linked projects; pass --project <project-id>", bundleID)
	})
}

// milestoneProjectCandidates lists the projects to try, in order: the given
// one alone; otherwise the current repository's linked project, then every
// other linked project.
func milestoneProjectCandidates(ctx context.Context, runtime runtimeContext, explicit string) ([]string, error) {
	if explicit = strings.TrimSpace(explicit); explicit != "" {
		return []string{explicit}, nil
	}
	current, err := runtime.state.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("load linked projects: %w", err)
	}
	var ordered []string
	seen := map[string]bool{}
	add := func(projectID string) {
		projectID = strings.TrimSpace(projectID)
		if projectID != "" && !seen[projectID] {
			seen[projectID] = true
			ordered = append(ordered, projectID)
		}
	}
	if repoHash := currentRepoHash(ctx, runtime.workingDir); repoHash != "" {
		add(current.LinkedRepos[repoHash].ProjectID)
	}
	repoHashes := make([]string, 0, len(current.LinkedRepos))
	for repoHash := range current.LinkedRepos {
		repoHashes = append(repoHashes, repoHash)
	}
	sort.Strings(repoHashes)
	for _, repoHash := range repoHashes {
		add(current.LinkedRepos[repoHash].ProjectID)
	}
	if len(ordered) == 0 {
		return nil, errors.New("no linked project found for this milestone; run it inside a linked repository or pass --project <project-id>")
	}
	return ordered, nil
}

// currentRepoHash identifies the repository the command runs in, or returns
// "" outside a repository or one without an origin remote.
func currentRepoHash(ctx context.Context, workingDir string) string {
	repo, err := pbgit.Discover(ctx, workingDir)
	if err != nil {
		return ""
	}
	remoteURL, err := pbgit.OriginURL(ctx, repo)
	if err != nil {
		return ""
	}
	identity, err := pbgit.ParseRemote(remoteURL)
	if err != nil {
		return ""
	}
	return identity.RepoHash
}

func isNotFound(err error) bool {
	var apiErr *api.Error
	if errors.Is(err, api.ErrMilestoneNotFound) {
		return true
	}
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}
