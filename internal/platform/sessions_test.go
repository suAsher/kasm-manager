package platform

import (
	"context"
	"testing"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

const testSessionTTL = 90 * time.Second

func newSessionRegistry(t *testing.T, clock *time.Time) (*SessionRegistry, client.Client) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := coordinationv1.AddToScheme(scheme); err != nil {
		t.Fatalf("add coordination scheme: %v", err)
	}
	kubeClient := fake.NewClientBuilder().WithScheme(scheme).Build()
	registry := NewSessionRegistry(kubeClient, "kasm-manager-system", testSessionTTL, func() time.Time {
		return *clock
	})
	return registry, kubeClient
}

func TestClaimTakesAFreeDesktop(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)

	// Act
	session, acquired, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a")

	// Assert
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if !acquired {
		t.Fatal("expected the first claim on a free desktop to succeed")
	}
	if session.Holder != "browser-a" {
		t.Fatalf("holder = %q, want browser-a", session.Holder)
	}
	if session.Namespace != "default" || session.Name != "lowlat-01" {
		t.Fatalf("session identifies %s/%s, want default/lowlat-01", session.Namespace, session.Name)
	}
}

func TestClaimRejectsASecondBrowserWhileTheFirstIsLive(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)
	if _, _, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a"); err != nil {
		t.Fatalf("first claim: %v", err)
	}

	// Act: well inside the lease lifetime
	clock = clock.Add(30 * time.Second)
	session, acquired, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-b")

	// Assert
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if acquired {
		t.Fatal("a second browser must not take a desktop that is in use")
	}
	if session.Holder != "browser-a" {
		t.Fatalf("holder = %q, want the incumbent browser-a", session.Holder)
	}
}

func TestClaimIsIdempotentForTheSameBrowser(t *testing.T) {
	// Arrange: a refresh reconnects the same browser
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)
	first, _, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a")
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}

	// Act
	clock = clock.Add(20 * time.Second)
	second, acquired, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a")

	// Assert
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if !acquired {
		t.Fatal("a browser must be able to reclaim its own desktop after a refresh")
	}
	if !second.StartedAt.Equal(first.StartedAt) {
		t.Fatalf("reclaim reset StartedAt from %s to %s", first.StartedAt, second.StartedAt)
	}
}

func TestClaimSeizesAnExpiredDesktop(t *testing.T) {
	// Arrange: this is the anti-zombie property. A holder that vanishes without
	// releasing must not hold the desktop forever.
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)
	if _, _, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a"); err != nil {
		t.Fatalf("first claim: %v", err)
	}

	// Act
	clock = clock.Add(testSessionTTL + time.Second)
	session, acquired, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-b")

	// Assert
	if err != nil {
		t.Fatalf("claim after expiry: %v", err)
	}
	if !acquired {
		t.Fatal("an expired desktop must be claimable by the next browser")
	}
	if session.Holder != "browser-b" {
		t.Fatalf("holder = %q, want browser-b", session.Holder)
	}
}

func TestRenewFailsAfterBeingDisplaced(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)
	if _, _, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a"); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	clock = clock.Add(testSessionTTL + time.Second)
	if _, acquired, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-b"); err != nil || !acquired {
		t.Fatalf("takeover: acquired=%v err=%v", acquired, err)
	}

	// Act
	renewed, err := registry.Renew(context.Background(), "default", "lowlat-01", "browser-a")

	// Assert
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if renewed {
		t.Fatal("a displaced holder must not be able to renew")
	}
}

func TestReleaseByADisplacedHolderKeepsTheSuccessor(t *testing.T) {
	// Arrange: the stale stream finally notices it is dead and tears down. It
	// must not evict the browser that has since taken the desktop.
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)
	if _, _, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a"); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	clock = clock.Add(testSessionTTL + time.Second)
	if _, _, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-b"); err != nil {
		t.Fatalf("takeover: %v", err)
	}

	// Act
	if err := registry.Release(context.Background(), "default", "lowlat-01", "browser-a"); err != nil {
		t.Fatalf("release: %v", err)
	}

	// Assert
	sessions, err := registry.List(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	session, ok := sessions["default/lowlat-01"]
	if !ok {
		t.Fatal("the successor's session was removed by the displaced holder")
	}
	if session.Holder != "browser-b" {
		t.Fatalf("holder = %q, want browser-b", session.Holder)
	}
}

func TestReleaseFreesTheDesktopImmediately(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)
	if _, _, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a"); err != nil {
		t.Fatalf("claim: %v", err)
	}

	// Act
	if err := registry.Release(context.Background(), "default", "lowlat-01", "browser-a"); err != nil {
		t.Fatalf("release: %v", err)
	}

	// Assert: the next browser gets in without waiting out the lease
	clock = clock.Add(time.Second)
	_, acquired, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-b")
	if err != nil {
		t.Fatalf("claim after release: %v", err)
	}
	if !acquired {
		t.Fatal("a released desktop must be immediately claimable")
	}
}

func TestListOmitsExpiredSessions(t *testing.T) {
	// Arrange
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)
	if _, _, err := registry.Claim(context.Background(), "default", "lowlat-01", "browser-a"); err != nil {
		t.Fatalf("claim: %v", err)
	}

	// Act
	clock = clock.Add(testSessionTTL + time.Second)
	sessions, err := registry.List(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("expired session still listed: %+v", sessions)
	}
}

func TestDistinctWorkspacesDoNotShareALease(t *testing.T) {
	// Arrange: "a-b"/"c" and "a"/"b-c" must not collide into one lease name.
	clock := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	registry, _ := newSessionRegistry(t, &clock)

	// Act
	if _, acquired, err := registry.Claim(context.Background(), "a-b", "c", "browser-a"); err != nil || !acquired {
		t.Fatalf("claim a-b/c: acquired=%v err=%v", acquired, err)
	}
	_, acquired, err := registry.Claim(context.Background(), "a", "b-c", "browser-b")

	// Assert
	if err != nil {
		t.Fatalf("claim a/b-c: %v", err)
	}
	if !acquired {
		t.Fatal("a different workspace was reported busy, so their leases collided")
	}
}
