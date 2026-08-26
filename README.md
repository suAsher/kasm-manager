# Kasm Manager

Kasm Manager is an administrator-only control plane for running Kasm-style
browser and desktop workspaces on Kubernetes. It combines a Kubebuilder
controller, custom resources, a management API, and a React console so an
operator can create, inspect, operate, and adopt workspaces without hand-writing
Deployment, Service, PVC, Secret, and Ingress manifests.

The project is designed for Kubernetes and VKE environments, but the core
operator uses standard Kubernetes APIs.

## Highlights

- Manage `KasmWorkspace` resources through a web console or Kubernetes CRs.
- Render and apply the Kubernetes objects required by each workspace:
  `Secret`, `PersistentVolumeClaim`, `Deployment`, `Service`, and optional
  `Ingress`.
- Support `Portal`, `NodePort`, `LoadBalancer`, and `Ingress` workspace access
  modes. `Portal` reverse-proxies every session through the manager so
  workspaces stay on a `ClusterIP` instead of consuming one published node port
  each.
- Issue signed, workspace-scoped access links with an expiry, so an end user
  needs no account and never sees the VNC credentials.
- Hold a desktop for one viewer at a time using a lease that expires on its own,
  and show live occupancy in the console.
- Drain in-flight desktop streams during a rolling update, so a deploy does not
  disconnect people who are working.
- Configure CPU, memory, GPU, storage class, disk size, runtime class, node
  selectors, tolerations, affinity, environment variables, and image pull
  secrets.
- Share one physical GPU across many sessions with mGPU (compute percentage plus
  a memory slice), alongside the exclusive `nvidia.com/gpu` mode.
- Generate per-workspace VNC credentials and keep them out of CRD status and
  audit summaries.
- Preserve workspace PVCs by default when a workspace is deleted.
- Provide lifecycle actions such as start, stop, restart, rebuild, delete, and
  password reset.
- Discover existing Kasm-like Deployments and create an adoption plan before
  writing changes.
- Include a Helm chart, Kubebuilder manifests, unit tests, integration tests,
  and Playwright-based E2E scaffolding.

## Architecture

```text
api/v1alpha1/            Kubernetes API types and validation
cmd/                     Manager entrypoint and embedded web assets
internal/controller/     KasmWorkspace reconciliation logic
internal/builders/       Kubernetes object builders for workspace resources
internal/platform/       Kubernetes-backed service layer
internal/server/         Management API, auth, CSRF, middleware, static assets
internal/security/       Password hashing, sessions, CSRF, rate limiting
internal/discovery/      Existing workspace discovery and adoption helpers
internal/metrics/        API and runtime metrics
web/                     React management console
charts/kasm-manager/     Helm chart and CRDs
config/                  Kubebuilder Kustomize manifests and samples
images/kasm-standard/    Optional standard image overlay and health contract
test/e2e/                Kind and Playwright E2E test setup
docs/                    Deployment and operations notes
```

## Custom Resources

Kasm Manager defines the API group `kasm.wellspiking.ai/v1alpha1`.

| Kind | Scope | Purpose |
| --- | --- | --- |
| `KasmWorkspace` | Namespaced | Desired and observed state for one workspace instance. |
| `KasmImageTemplate` | Cluster | Reusable image, resource, storage, health, and override defaults. |
| `KasmClusterConfig` | Cluster | Cluster-wide defaults, limits, NodePort range, GPU settings, and discovery rules. |
| `KasmAuditEvent` | Cluster | Immutable-style audit records for administrative actions. |

Example workspace:

```yaml
apiVersion: kasm.wellspiking.ai/v1alpha1
kind: KasmWorkspace
metadata:
  name: chromium-sample
spec:
  displayName: Chromium Sample
  image:
    repository: harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2
    pullPolicy: IfNotPresent
  desiredState: Running
  resources:
    cpuRequest: "500m"
    cpuLimit: "2"
    memoryRequest: "1Gi"
    memoryLimit: "4Gi"
  storage:
    enabled: true
    storageClassName: ebs-ssd
    size: 20Gi
  access:
    type: NodePort
    port: 6901
  healthMode: Compatible
```

More samples are available under `config/samples/`.

## Requirements

For local development:

- Go `1.25.7`
- Node.js and npm compatible with the Vite/React toolchain in `web/package.json`
- Docker or another OCI-compatible container tool
- `make`

For Kubernetes deployment:

- Kubernetes cluster access through `kubectl`
- Helm 3
- A default or configured `StorageClass` for workspace PVCs
- Optional GPU device plugin and `RuntimeClass` if GPU workspaces are used
- Optional Ingress controller and TLS Secret if Ingress access is used

## Configuration

The manager process requires these environment variables:

| Variable | Required | Description |
| --- | --- | --- |
| `ADMIN_USERNAME` | Yes | Administrator login name. |
| `ADMIN_PASSWORD_HASH` | Yes | Argon2id password hash. |
| `SESSION_SIGNING_KEY` | Yes | Session signing secret, at least 32 bytes. |
| `HTTP_BIND_ADDRESS` | No | Management API listen address. Defaults to `:8080`. |
| `COOKIE_SECURE` | No | Set to `false` when serving the console over plain HTTP. Defaults to secure cookies. |
| `INSECURE_COOKIES` | No | Alternative inverse of `COOKIE_SECURE`. |
| `PERMISSION_INIT_IMAGE` | No | Init container image used to repair workspace PVC permissions. |

With the Helm chart, these values are normally sourced from the
`kasm-manager-admin` Secret and `values.yaml`.

Create or update the admin Secret:

```bash
export KASM_MANAGER_NAMESPACE=kasm-manager-system
export KASM_MANAGER_ADMIN_USERNAME=admin

scripts/create-admin-secret.sh
```

The Secret must contain:

- `ADMIN_USERNAME`
- `ADMIN_PASSWORD_HASH`
- `SESSION_SIGNING_KEY`

## Deploy With Helm

Build and push the manager image:

```bash
export IMG=registry.example.com/platform/kasm-manager:v0.1.0

make docker-build IMG="$IMG"
make docker-push IMG="$IMG"
```

Create the admin Secret once:

```bash
export KASM_MANAGER_NAMESPACE=kasm-manager-system
export KASM_MANAGER_ADMIN_USERNAME=admin
scripts/create-admin-secret.sh
```

Create a production values file:

```yaml
image:
  repository: registry.example.com/platform/kasm-manager
  tag: v0.1.0
  pullPolicy: IfNotPresent

admin:
  existingSecret: kasm-manager-admin
  createSecret: false

auth:
  secureCookies: false

service:
  type: NodePort
  port: 80
  nodePort: 30880

workspace:
  permissionInitImage: docker.io/library/busybox:1.36

clusterConfig:
  defaultStorageClass: ebs-ssd
  defaultDiskSize: 20Gi
  defaultShmSize: 1Gi
  externalNodeAddress: "<node-or-load-balancer-address>"
  nodePortMin: 30900
  nodePortMax: 30999
  gpuResourceName: nvidia.com/gpu
  gpuRuntimeClassName: ""

imageTemplates:
  - name: chromium
    description: Chromium workspace
    image:
      repository: harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2
      pullPolicy: IfNotPresent
    healthMode: Compatible
    defaultResources: {}
    defaultStorageSize: 20Gi
```

Install or upgrade:

```bash
kubectl apply -f charts/kasm-manager/crds/

helm upgrade --install kasm-manager charts/kasm-manager \
  --namespace kasm-manager-system \
  --create-namespace \
  --values values.yaml \
  --wait \
  --timeout 5m
```

Check the rollout:

```bash
kubectl -n kasm-manager-system rollout status deploy/kasm-manager --timeout=5m
kubectl -n kasm-manager-system get pod,svc,deploy
kubectl get kasmclusterconfigs.kasm.wellspiking.ai
kubectl get kasmimagetemplates.kasm.wellspiking.ai
```

Open the console:

```text
NodePort:      http://<node-address>:30880
Port-forward:  http://127.0.0.1:18080
```

```bash
kubectl -n kasm-manager-system port-forward svc/kasm-manager 18080:80
```

When the console is exposed over plain HTTP, set `auth.secureCookies=false`;
otherwise browsers will reject the secure session cookies and login will appear
to loop.

## Local Development

Run Go unit tests:

```bash
make test-unit
```

Run controller integration tests:

```bash
make test-integration
```

Run all Kubebuilder checks and tests:

```bash
make test
```

Run the web test suite and build:

```bash
npm --prefix web test -- --run
npm --prefix web run build
```

Build the manager binary:

```bash
make build
```

Run against the current kubeconfig context:

```bash
export ADMIN_USERNAME=admin
export ADMIN_PASSWORD_HASH='<argon2id-hash>'
export SESSION_SIGNING_KEY='01234567890123456789012345678901'
export COOKIE_SECURE=false

make run
```

## Workspace Operations

Typical workflow:

1. Log in to the management console.
2. Create or select a `KasmImageTemplate`.
3. Create a workspace from a template or direct image reference.
4. Configure compute, storage, access, scheduling, and environment options.
5. Preview the generated Kubernetes resources.
6. Create the workspace and wait for the controller to report a URL.
7. Use lifecycle actions to stop, start, restart, rebuild, reset password, or
   delete the workspace.

PVC behavior:

- Workspace deletion preserves PVCs by default.
- Existing PVCs can be reused by setting `storage.existingClaimName`.
- PVC deletion is treated as a destructive operation and should require
  explicit confirmation in operational workflows.

Access modes:

| Mode | Use when | Notes |
| --- | --- | --- |
| `NodePort` | You want many workspaces with predictable ports. | Requires opening `clusterConfig.nodePortMin` through `clusterConfig.nodePortMax`. |
| `LoadBalancer` | You want a dedicated cloud load balancer per workspace. | Can consume one LB or public address per workspace. |
| `Ingress` | You have DNS, an Ingress controller, and TLS management. | Requires `ingressClassName`, host naming, and optional TLS Secret. |

## Image Health Modes

`healthMode: Compatible` is for upstream or custom Kasm images where the manager
can only validate network availability.

`healthMode: Standard` is for images that implement the standard image contract
in `images/kasm-standard/` and `docs/standard-image-contract.md`. The standard
contract uses `tini`, `supervisord`, and `/opt/kasm/bin/healthcheck.sh` so
Kubernetes probes can detect internal VNC/noVNC failures.

## Release Image Helper

The repository includes a helper for image builds that use domestic mirrors:

```bash
export IMAGE_REPOSITORY=registry.cn-shanghai.aliyuncs.com/ashersu/kasm-manager
export TAG=v0.1.0

make release-image
```

Equivalent script entrypoint:

```bash
TAG=v0.1.0 scripts/build-and-push.sh
```

## E2E Testing

E2E tests are intended to run against an isolated Kind cluster:

```bash
make test-e2e
```

Browser E2E tests require Playwright dependencies and the test environment
created by `test/e2e/install.sh`:

```bash
test/e2e/install.sh
source test-results/e2e/browser-env.sh
cd web
npm exec playwright test -- -c ../test/e2e/playwright.config.ts
```

## Security Notes

- The console supports a single administrator account.
- Write APIs require both an authenticated session and CSRF validation.
- Passwords are stored as Argon2id hashes, not plaintext.
- The session signing key is loaded from Kubernetes Secret data and must be at
  least 32 bytes.
- Workspace VNC credentials are generated per instance and are not written to
  CRD status or audit summaries.
- Discovery is read-only until an administrator confirms adoption.
- Direct Pod, Secret, PVC, Service, and Ingress operations must validate labels,
  namespace, owner references, and adoption state.
- RBAC should stay scoped to the resources the controller and console actually
  manage.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Console login loops or immediately logs out | Set `auth.secureCookies=false` when using HTTP. |
| Manager Pod does not start | Inspect `ADMIN_USERNAME`, `ADMIN_PASSWORD_HASH`, `SESSION_SIGNING_KEY`, and `kubectl logs`. |
| Workspace is stuck Pending | Check PVC binding, node resources, GPU availability, and `RuntimeClass`. |
| Workspace image cannot be pulled | Check image tag/digest, registry credentials, and `imagePullSecrets`. |
| NodePort workspace is unreachable | Check security groups/firewall rules and the configured NodePort range. |
| LoadBalancer stays Pending | Check cloud LB quota, subnet/security-group settings, and service annotations. |
| Ingress workspace is unreachable | Check DNS, IngressClass, generated Ingress, backend Service, and TLS Secret. |
| Standard image health checks fail | Inspect `supervisorctl status`, VNC/noVNC processes, and HTTPS on port `6901`. |

## Portal, Sessions, and GPU Sharing

See [docs/portal-and-gpu-sharing.md](docs/portal-and-gpu-sharing.md) for the
single entry point, signed access links, desktop exclusivity, mGPU slicing, and
capacity arithmetic.

Measured latency work — why the KasmVNC client caps the frame rate regardless of
server settings, and what the patched image changes — is in
[docs/latency-report.md](docs/latency-report.md).

## Related Documentation

- `docs/install-vke.md` - VKE-oriented deployment notes.
- `docs/operations.md` - Day-2 operations and troubleshooting notes.
- `docs/standard-image-contract.md` - Contract for standard managed Kasm images.
- `AGENTS.md` - Development guidance for AI/coding agents working in this repo.
