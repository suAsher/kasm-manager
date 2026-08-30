package controller

import (
	"context"
	"log/slog"
	"time"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
)

// IdleWorkspaceLister is the slice of the workspace service the reaper reads.
type IdleWorkspaceLister interface {
	List(ctx context.Context, filter platform.WorkspaceFilter) ([]platform.WorkspaceSummary, error)
	Action(ctx context.Context, namespace, name string, request platform.ActionRequest) (*platform.ActionResult, error)
	RecordSessionEnd(ctx context.Context, namespace, name string, endedAt time.Time) error
}

// IdleSessionLister reports which desktops currently have somebody on them.
type IdleSessionLister interface {
	List(ctx context.Context) (map[string]platform.DesktopSession, error)
}

// IdleStopper stops desktops nobody has used for a while.
//
// A running desktop costs about 2.4 GiB whether or not anybody is connected to
// it, so a hundred of them fill three nodes and the cluster starts evicting
// pods — which the people using the other desktops experience as being
// disconnected at random. Stopping the unused ones is the only way the memory
// tracks what is actually being used rather than what has been provisioned.
//
// It is only safe because the portal starts a stopped desktop again the moment
// somebody opens their link. Without that half, this would just be a way to
// break people's bookmarks.
type IdleStopper struct {
	Workspaces IdleWorkspaceLister
	Sessions   IdleSessionLister
	// After is how long a desktop must go unused before it is stopped. Zero
	// disables the whole thing.
	After    time.Duration
	Interval time.Duration
	Now      func() time.Time
}

const (
	defaultIdleSweepInterval = 5 * time.Minute
	// minIdleStopAfter guards against a threshold so short that people are
	// stopped while stepping away from their desk. Stopping discards whatever
	// was open on the desktop, which no amount of fast restarting gives back.
	minIdleStopAfter = 30 * time.Minute
)

// Start runs the sweep until the context ends.
func (stopper *IdleStopper) Start(ctx context.Context) error {
	if !stopper.enabled() {
		return nil
	}
	ticker := time.NewTicker(stopper.interval())
	defer ticker.Stop()
	slog.Info(
		"idle desktops will be stopped",
		"after", stopper.After.String(),
		"every", stopper.interval().String(),
	)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := stopper.Sweep(ctx); err != nil {
				slog.Warn("idle sweep failed", "error", err)
			}
		}
	}
}

// NeedLeaderElection keeps one replica doing this. Three replicas racing to stop
// the same desktop would each write the same change, but they would also each
// emit an audit event and a log line for it.
func (stopper *IdleStopper) NeedLeaderElection() bool {
	return true
}

// Sweep stops every desktop that has gone unused for long enough, and reports
// how many it stopped.
func (stopper *IdleStopper) Sweep(ctx context.Context) error {
	if !stopper.enabled() {
		return nil
	}
	workspaces, err := stopper.Workspaces.List(ctx, platform.WorkspaceFilter{})
	if err != nil {
		return err
	}
	live := map[string]platform.DesktopSession{}
	if stopper.Sessions != nil {
		live, err = stopper.Sessions.List(ctx)
		if err != nil {
			// Without this the sweep cannot tell an unused desktop from one
			// somebody is working on. Stopping is not worth guessing about.
			return err
		}
	}

	now := stopper.now()
	for _, workspace := range workspaces {
		stopper.considerOne(ctx, workspace, live, now)
	}
	return nil
}

func (stopper *IdleStopper) considerOne(
	ctx context.Context,
	workspace platform.WorkspaceSummary,
	live map[string]platform.DesktopSession,
	now time.Time,
) {
	key := workspace.Namespace + "/" + workspace.Name
	if workspace.Phase != kasmv1alpha1.WorkspacePhaseRunning {
		return
	}
	if _, occupied := live[key]; occupied {
		return
	}
	if workspace.LastSessionAt.IsZero() {
		// No record yet. Start its clock rather than assume it has been unused
		// since it was created: the mark is only written when a session ends, so
		// every desktop that predates this feature has none, and treating that
		// as "never used" would stop desktops people were working on an hour ago.
		if err := stopper.Workspaces.RecordSessionEnd(ctx, workspace.Namespace, workspace.Name, now); err != nil {
			slog.Warn("could not start the idle clock", "workspace", key, "error", err)
		}
		return
	}
	idleFor := now.Sub(workspace.LastSessionAt)
	if idleFor < stopper.After {
		return
	}
	if _, err := stopper.Workspaces.Action(ctx, workspace.Namespace, workspace.Name, platform.ActionRequest{
		Action: "stop",
	}); err != nil {
		slog.Warn("could not stop an idle desktop", "workspace", key, "error", err)
		return
	}
	slog.Info(
		"stopped an idle desktop",
		"workspace", key,
		"idleHours", int(idleFor.Hours()),
	)
}

func (stopper *IdleStopper) enabled() bool {
	return stopper.Workspaces != nil && stopper.After >= minIdleStopAfter
}

func (stopper *IdleStopper) interval() time.Duration {
	if stopper.Interval <= 0 {
		return defaultIdleSweepInterval
	}
	return stopper.Interval
}

func (stopper *IdleStopper) now() time.Time {
	if stopper.Now == nil {
		return time.Now().UTC()
	}
	return stopper.Now().UTC()
}
