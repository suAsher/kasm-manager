package platform

import (
	"context"
	"fmt"
)

// WorkspaceRoute is everything the portal proxy needs to reach one workspace:
// where it lives inside the cluster and how to authenticate to it. The password
// is injected by the proxy so end users never handle VNC credentials.
type WorkspaceRoute struct {
	Namespace string
	Name      string
	Host      string
	Port      int32
	Username  string
	Password  string
}

// ResolveRoute looks up the in-cluster endpoint of a workspace. It fails for
// stopped workspaces so the portal can report that plainly instead of surfacing
// a connection error.
func (manager *WorkspaceManager) ResolveRoute(
	ctx context.Context,
	namespace string,
	name string,
) (WorkspaceRoute, error) {
	workspace, err := manager.getWorkspace(ctx, namespace, name)
	if err != nil {
		return WorkspaceRoute{}, err
	}
	if workspace.Spec.DesiredState == "Stopped" {
		return WorkspaceRoute{}, fmt.Errorf("%w: workspace is stopped", ErrInvalid)
	}

	credentials, err := manager.Credentials(ctx, namespace, name)
	if err != nil {
		return WorkspaceRoute{}, err
	}

	// Adopted workspaces keep serving from the Service they arrived with.
	serviceName := workspace.Name
	if workspace.Spec.Adoption != nil && workspace.Spec.Adoption.SourceServiceName != "" {
		serviceName = workspace.Spec.Adoption.SourceServiceName
	}
	port := workspace.Spec.Access.Port
	if port == 0 {
		port = 6901
	}

	return WorkspaceRoute{
		Namespace: namespace,
		Name:      name,
		Host:      fmt.Sprintf("%s.%s.svc.cluster.local", serviceName, namespace),
		Port:      port,
		Username:  credentials.Username,
		Password:  credentials.Password,
	}, nil
}
