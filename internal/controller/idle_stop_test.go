package controller

import (
	"context"
	"sync"
	"testing"
	"time"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
)

type fakeIdleService struct {
	mutex    sync.Mutex
	list     []platform.WorkspaceSummary
	stopped  []string
	stamped  []string
	listErr  error
	stopErr  error
	stampErr error
}

func (service *fakeIdleService) List(
	_ context.Context,
	_ platform.WorkspaceFilter,
) ([]platform.WorkspaceSummary, error) {
	return service.list, service.listErr
}

func (service *fakeIdleService) Action(
	_ context.Context,
	namespace, name string,
	request platform.ActionRequest,
) (*platform.ActionResult, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.stopErr != nil {
		return nil, service.stopErr
	}
	service.stopped = append(service.stopped, request.Action+" "+namespace+"/"+name)
	return &platform.ActionResult{}, nil
}

func (service *fakeIdleService) RecordSessionEnd(
	_ context.Context,
	namespace, name string,
	_ time.Time,
) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.stampErr != nil {
		return service.stampErr
	}
	service.stamped = append(service.stamped, namespace+"/"+name)
	return nil
}

func (service *fakeIdleService) actions() []string {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	return append([]string(nil), service.stopped...)
}

func (service *fakeIdleService) stamps() []string {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	return append([]string(nil), service.stamped...)
}

type fakeIdleSessions struct {
	live map[string]platform.DesktopSession
	err  error
}

func (sessions fakeIdleSessions) List(
	_ context.Context,
) (map[string]platform.DesktopSession, error) {
	return sessions.live, sessions.err
}

func runningWorkspace(name string, lastSessionAt time.Time) platform.WorkspaceSummary {
	return platform.WorkspaceSummary{
		Namespace:     "default",
		Name:          name,
		Phase:         kasmv1alpha1.WorkspacePhaseRunning,
		LastSessionAt: lastSessionAt,
	}
}

func idleStopper(service *fakeIdleService, sessions IdleSessionLister, now time.Time) *IdleStopper {
	return &IdleStopper{
		Workspaces: service,
		Sessions:   sessions,
		After:      4 * time.Hour,
		Now:        func() time.Time { return now },
	}
}

func TestSweepStopsDesktopsNobodyHasUsed(t *testing.T) {
	// Arrange
	now := time.Date(2026, 8, 30, 18, 0, 0, 0, time.UTC)
	service := &fakeIdleService{list: []platform.WorkspaceSummary{
		runningWorkspace("long-idle", now.Add(-30*time.Hour)),
		runningWorkspace("just-left", now.Add(-1*time.Hour)),
	}}
	stopper := idleStopper(service, fakeIdleSessions{}, now)

	// Act
	if err := stopper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep() error = %v", err)
	}

	// Assert
	actions := service.actions()
	if len(actions) != 1 || actions[0] != "stop default/long-idle" {
		t.Fatalf("actions = %v, want only the long-idle desktop stopped", actions)
	}
}

func TestSweepLeavesDesktopsSomebodyIsOn(t *testing.T) {
	// Arrange: the idle mark is old precisely because the current session has
	// not ended yet. Stopping on that alone would throw somebody off mid-task.
	now := time.Date(2026, 8, 30, 18, 0, 0, 0, time.UTC)
	service := &fakeIdleService{list: []platform.WorkspaceSummary{
		runningWorkspace("in-use", now.Add(-30*time.Hour)),
	}}
	sessions := fakeIdleSessions{live: map[string]platform.DesktopSession{
		"default/in-use": {Holder: "browser-a"},
	}}
	stopper := idleStopper(service, sessions, now)

	// Act
	if err := stopper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep() error = %v", err)
	}

	// Assert
	if actions := service.actions(); len(actions) != 0 {
		t.Fatalf("actions = %v, want none: somebody is on that desktop", actions)
	}
}

func TestSweepStopsNothingWhenOccupancyCannotBeRead(t *testing.T) {
	// Arrange: without the session list the sweep cannot tell an unused desktop
	// from a busy one, and stopping is not worth guessing about.
	now := time.Date(2026, 8, 30, 18, 0, 0, 0, time.UTC)
	service := &fakeIdleService{list: []platform.WorkspaceSummary{
		runningWorkspace("long-idle", now.Add(-30*time.Hour)),
	}}
	stopper := idleStopper(service, fakeIdleSessions{err: context.DeadlineExceeded}, now)

	// Act
	err := stopper.Sweep(context.Background())

	// Assert
	if err == nil {
		t.Fatal("Sweep() succeeded despite not knowing who was connected")
	}
	if actions := service.actions(); len(actions) != 0 {
		t.Fatalf("actions = %v, want none", actions)
	}
}

func TestSweepStartsTheClockInsteadOfStoppingAnUnrecordedDesktop(t *testing.T) {
	// Arrange: the mark is only written when a session ends, so every desktop
	// that predates the feature has none. Reading that as "never used" would
	// stop desktops people were working on an hour ago.
	now := time.Date(2026, 8, 30, 18, 0, 0, 0, time.UTC)
	service := &fakeIdleService{list: []platform.WorkspaceSummary{
		runningWorkspace("no-record", time.Time{}),
	}}
	stopper := idleStopper(service, fakeIdleSessions{}, now)

	// Act
	if err := stopper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep() error = %v", err)
	}

	// Assert
	if actions := service.actions(); len(actions) != 0 {
		t.Fatalf("actions = %v, want none on the first sighting", actions)
	}
	if stamps := service.stamps(); len(stamps) != 1 || stamps[0] != "default/no-record" {
		t.Fatalf("stamps = %v, want the clock started for that desktop", stamps)
	}
}

func TestSweepIgnoresDesktopsThatAreNotRunning(t *testing.T) {
	// Arrange: stopped and half-built desktops have nothing to reclaim.
	now := time.Date(2026, 8, 30, 18, 0, 0, 0, time.UTC)
	stale := now.Add(-30 * time.Hour)
	service := &fakeIdleService{list: []platform.WorkspaceSummary{
		{Namespace: "default", Name: "already-stopped", Phase: kasmv1alpha1.WorkspacePhaseStopped, LastSessionAt: stale},
		{Namespace: "default", Name: "still-creating", Phase: kasmv1alpha1.WorkspacePhaseCreating, LastSessionAt: stale},
	}}
	stopper := idleStopper(service, fakeIdleSessions{}, now)

	// Act
	if err := stopper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep() error = %v", err)
	}

	// Assert
	if actions := service.actions(); len(actions) != 0 {
		t.Fatalf("actions = %v, want none", actions)
	}
}

func TestSweepIsOffUntilAThresholdIsConfigured(t *testing.T) {
	// Arrange: stopping somebody's desktop should never follow from a missing or
	// carelessly small configuration value.
	now := time.Date(2026, 8, 30, 18, 0, 0, 0, time.UTC)
	for name, after := range map[string]time.Duration{
		"unset":    0,
		"tooShort": time.Minute,
	} {
		service := &fakeIdleService{list: []platform.WorkspaceSummary{
			runningWorkspace("long-idle", now.Add(-30*time.Hour)),
		}}
		stopper := idleStopper(service, fakeIdleSessions{}, now)
		stopper.After = after

		// Act
		if err := stopper.Sweep(context.Background()); err != nil {
			t.Fatalf("%s: Sweep() error = %v", name, err)
		}

		// Assert
		if actions := service.actions(); len(actions) != 0 {
			t.Fatalf("%s: actions = %v, want none", name, actions)
		}
	}
}
