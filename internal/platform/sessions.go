package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

// Labels identifying a desktop session Lease and the workspace it belongs to.
// The workspace coordinates live in labels rather than in the object name so
// that the name can stay a fixed-length hash: namespace and workspace names are
// each up to 253 characters, and concatenating them would both overflow the
// limit and make "a-b"/"c" indistinguishable from "a"/"b-c".
const (
	SessionLeaseKindLabel     = "kasm.wellspiking.ai/lease"
	SessionLeaseKindValue     = "desktop-session"
	SessionWorkspaceNSLabel   = "kasm.wellspiking.ai/workspace-namespace"
	SessionWorkspaceNameLabel = "kasm.wellspiking.ai/workspace"
	// SessionClientAnnotation records where the viewer connected from. An
	// annotation rather than a label: an address is not a selector, and labels
	// reject the characters an IPv6 address contains.
	SessionClientAnnotation = "kasm.wellspiking.ai/client"
	// SessionTrafficAnnotation records when the stream last carried anything.
	// A held desktop with no traffic behind it looks identical to one somebody
	// is reading quietly, and only one of the two wants intervention.
	SessionTrafficAnnotation   = "kasm.wellspiking.ai/last-traffic"
	defaultSessionLeaseSeconds = 90
)

// DesktopSession records which client currently holds a desktop.
//
// Holder is an opaque per-browser identifier, not a user identity: the portal
// deliberately has no user database. It exists so that the same browser
// reconnecting after a refresh reclaims its own desktop, while a genuinely
// different browser is turned away.
type DesktopSession struct {
	Namespace string
	Name      string
	Holder    string
	// ClientIP is where the viewer connected from, as the manager observed it.
	// Recorded so an operator can tell which colleague is on a desktop instead
	// of having to ask the room.
	ClientIP string
	// LastTrafficAt is when the stream last carried bytes. Zero means nothing
	// has been observed since the session started.
	LastTrafficAt time.Time
	StartedAt     time.Time
	RenewedAt     time.Time
}

// SessionRegistry tracks desktop occupancy in Kubernetes Leases.
//
// Occupancy has to be visible to every manager replica: a desktop stream is
// pinned to whichever replica accepted it, so a second visitor routed elsewhere
// by the load balancer would otherwise see an empty seat. A Lease carries a
// holder and a renew time and is the API server's own primitive for exactly
// this, which also means a replica that dies takes no state with it — the lease
// simply stops being renewed and expires.
type SessionRegistry struct {
	client    client.Client
	namespace string
	ttl       time.Duration
	now       func() time.Time
}

func NewSessionRegistry(
	kubeClient client.Client,
	namespace string,
	ttl time.Duration,
	now func() time.Time,
) *SessionRegistry {
	if ttl <= 0 {
		ttl = defaultSessionLeaseSeconds * time.Second
	}
	if now == nil {
		now = time.Now
	}
	return &SessionRegistry{
		client:    kubeClient,
		namespace: namespace,
		ttl:       ttl,
		now:       now,
	}
}

func (registry *SessionRegistry) TTL() time.Duration {
	return registry.ttl
}

// Claim attempts to take the desktop for holder.
//
// It reports the session that ended up holding the desktop and whether the
// caller is the one holding it. A claim succeeds when the desktop is free, when
// the previous holder's lease has expired, or when the caller already holds it.
func (registry *SessionRegistry) Claim(
	ctx context.Context,
	namespace string,
	name string,
	holder string,
	clientIP string,
) (DesktopSession, bool, error) {
	if holder == "" {
		return DesktopSession{}, false, fmt.Errorf("session holder is required")
	}
	key := types.NamespacedName{
		Namespace: registry.namespace,
		Name:      sessionLeaseName(namespace, name),
	}

	existing := &coordinationv1.Lease{}
	err := registry.client.Get(ctx, key, existing)
	if apierrors.IsNotFound(err) {
		lease := registry.newLease(key.Name, namespace, name, holder, clientIP)
		if err := registry.client.Create(ctx, lease); err != nil {
			if apierrors.IsAlreadyExists(err) {
				// Another replica created it between the Get and the Create.
				// Re-read rather than guess who won.
				return registry.claimExisting(ctx, key, namespace, name, holder, clientIP)
			}
			return DesktopSession{}, false, fmt.Errorf("create session lease: %w", err)
		}
		return sessionFromLease(lease), true, nil
	}
	if err != nil {
		return DesktopSession{}, false, fmt.Errorf("read session lease: %w", err)
	}
	return registry.takeOver(ctx, existing, namespace, name, holder, clientIP)
}

func (registry *SessionRegistry) claimExisting(
	ctx context.Context,
	key types.NamespacedName,
	namespace string,
	name string,
	holder string,
	clientIP string,
) (DesktopSession, bool, error) {
	existing := &coordinationv1.Lease{}
	if err := registry.client.Get(ctx, key, existing); err != nil {
		return DesktopSession{}, false, fmt.Errorf("read session lease: %w", err)
	}
	return registry.takeOver(ctx, existing, namespace, name, holder, clientIP)
}

// takeOver renews the caller's own lease or seizes an expired one, and
// otherwise reports the desktop as busy.
func (registry *SessionRegistry) takeOver(
	ctx context.Context,
	lease *coordinationv1.Lease,
	namespace string,
	name string,
	holder string,
	clientIP string,
) (DesktopSession, bool, error) {
	current := sessionFromLease(lease)
	mine := current.Holder == holder
	if !mine && registry.isLive(current) {
		return current, false, nil
	}

	now := metav1.NewMicroTime(registry.now().UTC())
	updated := lease.DeepCopy()
	updated.Labels = sessionLeaseLabels(namespace, name)
	if updated.Annotations == nil {
		updated.Annotations = map[string]string{}
	}
	updated.Annotations[SessionTrafficAnnotation] = now.UTC().Format(time.RFC3339)
	if clientIP != "" {
		updated.Annotations[SessionClientAnnotation] = clientIP
	}
	updated.Spec.HolderIdentity = &holder
	updated.Spec.LeaseDurationSeconds = registry.leaseSeconds()
	updated.Spec.RenewTime = &now
	if !mine || updated.Spec.AcquireTime == nil {
		updated.Spec.AcquireTime = &now
	}
	// Update carries the resourceVersion, so two replicas racing for the same
	// expired desktop cannot both believe they won: the loser gets a conflict.
	if err := registry.client.Update(ctx, updated); err != nil {
		if apierrors.IsConflict(err) {
			return current, false, nil
		}
		return DesktopSession{}, false, fmt.Errorf("update session lease: %w", err)
	}
	return sessionFromLease(updated), true, nil
}

// Renew extends a lease the caller still holds and records whether the stream
// carried anything since the previous renewal. It reports false when the desktop
// has been taken over, which tells the caller its stream is stale.
func (registry *SessionRegistry) Renew(
	ctx context.Context,
	namespace string,
	name string,
	holder string,
	sawTraffic bool,
) (bool, error) {
	key := types.NamespacedName{
		Namespace: registry.namespace,
		Name:      sessionLeaseName(namespace, name),
	}
	lease := &coordinationv1.Lease{}
	if err := registry.client.Get(ctx, key, lease); err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("read session lease: %w", err)
	}
	if lease.Spec.HolderIdentity == nil || *lease.Spec.HolderIdentity != holder {
		return false, nil
	}
	now := metav1.NewMicroTime(registry.now().UTC())
	lease.Spec.RenewTime = &now
	lease.Spec.LeaseDurationSeconds = registry.leaseSeconds()
	if sawTraffic {
		if lease.Annotations == nil {
			lease.Annotations = map[string]string{}
		}
		lease.Annotations[SessionTrafficAnnotation] = now.UTC().Format(time.RFC3339)
	}
	if err := registry.client.Update(ctx, lease); err != nil {
		if apierrors.IsConflict(err) || apierrors.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("renew session lease: %w", err)
	}
	return true, nil
}

// Release frees a desktop the caller holds. Releasing a desktop somebody else
// has since taken over is a no-op rather than an error: a stream that ends
// after being displaced must not evict its successor.
func (registry *SessionRegistry) Release(
	ctx context.Context,
	namespace string,
	name string,
	holder string,
) error {
	key := types.NamespacedName{
		Namespace: registry.namespace,
		Name:      sessionLeaseName(namespace, name),
	}
	lease := &coordinationv1.Lease{}
	if err := registry.client.Get(ctx, key, lease); err != nil {
		return client.IgnoreNotFound(err)
	}
	if lease.Spec.HolderIdentity == nil || *lease.Spec.HolderIdentity != holder {
		return nil
	}
	if err := registry.client.Delete(ctx, lease, client.Preconditions{
		UID:             &lease.UID,
		ResourceVersion: &lease.ResourceVersion,
	}); err != nil {
		return client.IgnoreNotFound(err)
	}
	return nil
}

// Peek reports who currently holds a desktop without taking or disturbing it.
//
// The page load needs this: claiming there would take the seat from whoever is
// actually connected, and not checking at all leaves the visitor to discover the
// refusal at the WebSocket handshake, where a browser does not expose the status
// code to the page and every failure looks the same.
func (registry *SessionRegistry) Peek(
	ctx context.Context,
	namespace string,
	name string,
) (DesktopSession, bool, error) {
	key := types.NamespacedName{
		Namespace: registry.namespace,
		Name:      sessionLeaseName(namespace, name),
	}
	lease := &coordinationv1.Lease{}
	if err := registry.client.Get(ctx, key, lease); err != nil {
		if apierrors.IsNotFound(err) {
			return DesktopSession{}, false, nil
		}
		return DesktopSession{}, false, fmt.Errorf("read session lease: %w", err)
	}
	session := sessionFromLease(lease)
	return session, registry.isLive(session), nil
}

// List returns the live sessions keyed by "namespace/name". Expired leases are
// omitted so that callers never render a desktop as occupied by a client that
// has gone away.
func (registry *SessionRegistry) List(ctx context.Context) (map[string]DesktopSession, error) {
	leases := &coordinationv1.LeaseList{}
	if err := registry.client.List(
		ctx,
		leases,
		client.InNamespace(registry.namespace),
		client.MatchingLabels{SessionLeaseKindLabel: SessionLeaseKindValue},
	); err != nil {
		return nil, fmt.Errorf("list session leases: %w", err)
	}
	sessions := make(map[string]DesktopSession, len(leases.Items))
	for index := range leases.Items {
		session := sessionFromLease(&leases.Items[index])
		if session.Name == "" || !registry.isLive(session) {
			continue
		}
		sessions[session.Namespace+"/"+session.Name] = session
	}
	return sessions, nil
}

func (registry *SessionRegistry) isLive(session DesktopSession) bool {
	if session.Holder == "" || session.RenewedAt.IsZero() {
		return false
	}
	return registry.now().UTC().Before(session.RenewedAt.Add(registry.ttl))
}

func (registry *SessionRegistry) leaseSeconds() *int32 {
	seconds := int32(registry.ttl / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return &seconds
}

func (registry *SessionRegistry) newLease(
	leaseName string,
	namespace string,
	name string,
	holder string,
	clientIP string,
) *coordinationv1.Lease {
	now := metav1.NewMicroTime(registry.now().UTC())
	annotations := map[string]string{
		SessionTrafficAnnotation: registry.now().UTC().Format(time.RFC3339),
	}
	if clientIP != "" {
		annotations[SessionClientAnnotation] = clientIP
	}
	return &coordinationv1.Lease{
		ObjectMeta: metav1.ObjectMeta{
			Name:        leaseName,
			Namespace:   registry.namespace,
			Labels:      sessionLeaseLabels(namespace, name),
			Annotations: annotations,
		},
		Spec: coordinationv1.LeaseSpec{
			HolderIdentity:       &holder,
			LeaseDurationSeconds: registry.leaseSeconds(),
			AcquireTime:          &now,
			RenewTime:            &now,
		},
	}
}

func sessionLeaseLabels(namespace, name string) map[string]string {
	return map[string]string{
		SessionLeaseKindLabel:     SessionLeaseKindValue,
		SessionWorkspaceNSLabel:   namespace,
		SessionWorkspaceNameLabel: name,
	}
}

func sessionFromLease(lease *coordinationv1.Lease) DesktopSession {
	session := DesktopSession{
		Namespace: lease.Labels[SessionWorkspaceNSLabel],
		Name:      lease.Labels[SessionWorkspaceNameLabel],
		ClientIP:  lease.Annotations[SessionClientAnnotation],
	}
	if lease.Spec.HolderIdentity != nil {
		session.Holder = *lease.Spec.HolderIdentity
	}
	if lease.Spec.AcquireTime != nil {
		session.StartedAt = lease.Spec.AcquireTime.Time.UTC()
	}
	if lease.Spec.RenewTime != nil {
		session.RenewedAt = lease.Spec.RenewTime.Time.UTC()
	}
	if raw := lease.Annotations[SessionTrafficAnnotation]; raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			session.LastTrafficAt = parsed.UTC()
		}
	}
	return session
}

func sessionLeaseName(namespace, name string) string {
	sum := sha256.Sum256([]byte(namespace + "/" + name))
	return "desktop-" + hex.EncodeToString(sum[:16])
}

// RecordAccessLink stamps a workspace with the expiry of the link just issued
// for it, so the console can report whether an outstanding link is still valid.
//
// A failure is returned but callers are expected to ignore it: an operator who
// asked for a link must receive it even if the bookkeeping write loses a race
// with the reconcile loop.
func (manager *WorkspaceManager) RecordAccessLink(
	ctx context.Context,
	namespace string,
	name string,
	expiresAt time.Time,
) error {
	return manager.stampWorkspace(
		ctx,
		namespace,
		name,
		kasmv1alpha1.AccessLinkExpiresAtAnnotation,
		expiresAt,
	)
}

// RecordSessionEnd stamps a workspace with the moment its last viewer left, so
// the console can say how long a desktop has been sitting idle.
//
// Best-effort in the same way as RecordAccessLink: a viewer disconnecting must
// not be held up, and a lost write only costs one desktop's idle time being
// reported from an older mark than it should be.
func (manager *WorkspaceManager) RecordSessionEnd(
	ctx context.Context,
	namespace string,
	name string,
	endedAt time.Time,
) error {
	return manager.stampWorkspace(
		ctx,
		namespace,
		name,
		kasmv1alpha1.LastSessionAtAnnotation,
		endedAt,
	)
}

func (manager *WorkspaceManager) stampWorkspace(
	ctx context.Context,
	namespace string,
	name string,
	annotation string,
	at time.Time,
) error {
	workspace := &kasmv1alpha1.KasmWorkspace{}
	key := types.NamespacedName{Namespace: namespace, Name: name}
	if err := manager.Client.Get(ctx, key, workspace); err != nil {
		return mapClientError(err)
	}
	updated := workspace.DeepCopy()
	if updated.Annotations == nil {
		updated.Annotations = map[string]string{}
	}
	updated.Annotations[annotation] = at.UTC().Format(time.RFC3339)
	if err := manager.Client.Patch(ctx, updated, client.MergeFrom(workspace)); err != nil {
		return mapClientError(err)
	}
	return nil
}

// ReleaseAny frees a desktop regardless of who holds it.
//
// Separate from Release, which is deliberately holder-scoped so a stream that
// ends after being displaced cannot evict its successor. This is the operator's
// override for a seat held by a browser that is no longer there — the remedy
// that used to require restarting the desktop and discarding its contents.
func (registry *SessionRegistry) ReleaseAny(
	ctx context.Context,
	namespace string,
	name string,
) error {
	key := types.NamespacedName{
		Namespace: registry.namespace,
		Name:      sessionLeaseName(namespace, name),
	}
	lease := &coordinationv1.Lease{}
	if err := registry.client.Get(ctx, key, lease); err != nil {
		return client.IgnoreNotFound(err)
	}
	if err := registry.client.Delete(ctx, lease, client.Preconditions{
		UID:             &lease.UID,
		ResourceVersion: &lease.ResourceVersion,
	}); err != nil {
		return client.IgnoreNotFound(err)
	}
	return nil
}
