#!/usr/bin/env bash
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ARTIFACT_DIR="${ROOT_DIR}/test-results/e2e"
CLUSTER_NAME="${KASM_E2E_KIND_CLUSTER:-kasm-manager-e2e}"
MANAGER_NAMESPACE="${KASM_E2E_MANAGER_NAMESPACE:-kasm-manager-system}"
WORKSPACE_NAMESPACE="${KASM_E2E_NAMESPACE:-kasm-e2e}"
RELEASE_NAME="${KASM_E2E_RELEASE:-kasm-manager}"
MANAGER_IMAGE="${KASM_E2E_MANAGER_IMAGE:-kasm-manager:e2e}"
FAKE_KASM_IMAGE="${KASM_E2E_KASM_IMAGE:-kasm/fake:dev}"
ADMIN_USERNAME="${KASM_E2E_ADMIN_USERNAME:-admin}"
ADMIN_SECRET="${KASM_E2E_ADMIN_SECRET:-}"
SESSION_SIGNING_KEY="${KASM_E2E_SESSION_SIGNING_KEY:-}"
PORT_FORWARD_PORT="${KASM_E2E_PORT_FORWARD_PORT:-18080}"

required_commands=(docker go helm kind kubectl openssl)

for command_name in "${required_commands[@]}"; do
  if ! command -v "${command_name}" >/dev/null 2>&1; then
    echo "missing required command: ${command_name}" >&2
    exit 127
  fi
done

mkdir -p "${ARTIFACT_DIR}"
chmod 700 "${ARTIFACT_DIR}"

if [[ -z "${ADMIN_SECRET}" ]]; then
  ADMIN_SECRET="$(openssl rand -base64 24)"
  {
    printf 'export KASM_E2E_ADMIN_USERNAME=%q\n' "${ADMIN_USERNAME}"
    printf 'export KASM_E2E_ADMIN_SECRET=%q\n' "${ADMIN_SECRET}"
    printf 'export KASM_E2E_KASM_IMAGE=%q\n' "${FAKE_KASM_IMAGE}"
    printf 'export KASM_E2E_NAMESPACE=%q\n' "${WORKSPACE_NAMESPACE}"
  } > "${ARTIFACT_DIR}/browser-env.sh"
  chmod 600 "${ARTIFACT_DIR}/browser-env.sh"
  echo "generated browser E2E environment file: ${ARTIFACT_DIR}/browser-env.sh"
fi

if [[ -z "${SESSION_SIGNING_KEY}" ]]; then
  SESSION_SIGNING_KEY="$(openssl rand -base64 48)"
fi

hash_program_dir="$(mktemp -d "${ARTIFACT_DIR}/hash.XXXXXX")"
cleanup_hash_program() {
  rm -rf "${hash_program_dir}"
}
trap cleanup_hash_program EXIT

hash_program="${hash_program_dir}/main.go"
cat > "${hash_program}" <<'GO'
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"wellspiking.ai/platform/kasm-manager/internal/security"
)

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		panic(err)
	}
	secret := strings.TrimSpace(string(raw))
	hash, err := security.HashPassword(secret)
	if err != nil {
		panic(err)
	}
	fmt.Print(hash)
}
GO

ADMIN_HASH="$(printf '%s' "${ADMIN_SECRET}" | (cd "${ROOT_DIR}" && go run "${hash_program}"))"

if ! kind get clusters | grep -Fxq "${CLUSTER_NAME}"; then
  kind create cluster \
    --name "${CLUSTER_NAME}" \
    --config "${ROOT_DIR}/test/e2e/kind-config.yaml"
fi
kubectl config use-context "kind-${CLUSTER_NAME}" >/dev/null

docker build -t "${MANAGER_IMAGE}" "${ROOT_DIR}"
docker build -t "${FAKE_KASM_IMAGE}" "${ROOT_DIR}/test/e2e/fixtures/fake-kasm"
kind load docker-image --name "${CLUSTER_NAME}" "${MANAGER_IMAGE}" "${FAKE_KASM_IMAGE}"

kubectl create namespace "${MANAGER_NAMESPACE}" --dry-run=client -o yaml | kubectl apply -f -
kubectl create namespace "${WORKSPACE_NAMESPACE}" --dry-run=client -o yaml | kubectl apply -f -

kubectl -n "${MANAGER_NAMESPACE}" create secret generic kasm-manager-admin \
  --from-literal=ADMIN_USERNAME="${ADMIN_USERNAME}" \
  --from-literal=ADMIN_PASSWORD_HASH="${ADMIN_HASH}" \
  --from-literal=SESSION_SIGNING_KEY="${SESSION_SIGNING_KEY}" \
  --dry-run=client -o yaml | kubectl apply -f -

values_file="${ARTIFACT_DIR}/values.yaml"
manager_repository="${MANAGER_IMAGE%:*}"
manager_tag="${MANAGER_IMAGE##*:}"
cat > "${values_file}" <<VALUES
image:
  repository: ${manager_repository}
  tag: ${manager_tag}
  pullPolicy: IfNotPresent
admin:
  existingSecret: kasm-manager-admin
  createSecret: false
clusterConfig:
  defaultStorageClass: standard
  nodePortMin: 30900
  nodePortMax: 30909
  discoveryImagePrefixes:
    - kasm/
imageTemplates:
  - name: fake-kasm
    description: Local HTTPS fixture for browser E2E tests.
    image:
      repository: ${FAKE_KASM_IMAGE}
      pullPolicy: IfNotPresent
    healthMode: Compatible
    defaultResources:
      cpuRequest: 100m
      cpuLimit: 500m
      memoryRequest: 128Mi
      memoryLimit: 512Mi
    defaultStorageSize: 1Gi
VALUES

helm upgrade --install "${RELEASE_NAME}" "${ROOT_DIR}/charts/kasm-manager" \
  --namespace "${MANAGER_NAMESPACE}" \
  --values "${values_file}" \
  --wait \
  --timeout 5m

kubectl -n "${MANAGER_NAMESPACE}" rollout status "deployment/${RELEASE_NAME}" --timeout=180s

kubectl -n "${WORKSPACE_NAMESPACE}" apply -f - <<YAML
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: fixture-kasm-data
spec:
  accessModes:
    - ReadWriteOnce
  storageClassName: standard
  resources:
    requests:
      storage: 1Gi
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: fixture-kasm
  labels:
    app: fixture-kasm
spec:
  replicas: 1
  selector:
    matchLabels:
      app: fixture-kasm
  template:
    metadata:
      labels:
        app: fixture-kasm
    spec:
      containers:
        - name: kasm
          image: ${FAKE_KASM_IMAGE}
          imagePullPolicy: IfNotPresent
          ports:
            - name: https
              containerPort: 6901
          volumeMounts:
            - name: home
              mountPath: /home/kasm-user
      volumes:
        - name: home
          persistentVolumeClaim:
            claimName: fixture-kasm-data
---
apiVersion: v1
kind: Service
metadata:
  name: fixture-kasm
spec:
  type: NodePort
  selector:
    app: fixture-kasm
  ports:
    - name: https
      port: 6901
      targetPort: 6901
      nodePort: 30909
YAML

kubectl -n "${WORKSPACE_NAMESPACE}" rollout status deployment/fixture-kasm --timeout=180s

if [[ -f "${ARTIFACT_DIR}/port-forward.pid" ]]; then
  existing_pid="$(cat "${ARTIFACT_DIR}/port-forward.pid")"
  if kill -0 "${existing_pid}" >/dev/null 2>&1; then
    kill "${existing_pid}"
  fi
fi

kubectl -n "${MANAGER_NAMESPACE}" port-forward "svc/${RELEASE_NAME}" \
  "${PORT_FORWARD_PORT}:80" > "${ARTIFACT_DIR}/port-forward.log" 2>&1 &
echo "$!" > "${ARTIFACT_DIR}/port-forward.pid"

for _ in {1..60}; do
  if curl -fsS "http://127.0.0.1:${PORT_FORWARD_PORT}/readyz" >/dev/null 2>&1; then
    echo "Kasm Manager is ready at http://127.0.0.1:${PORT_FORWARD_PORT}"
    echo "Run: source ${ARTIFACT_DIR}/browser-env.sh 2>/dev/null || true"
    echo "Run: cd web && npm exec playwright test -- -c ../test/e2e/playwright.config.ts"
    exit 0
  fi
  sleep 2
done

echo "manager port-forward did not become ready; see ${ARTIFACT_DIR}/port-forward.log" >&2
exit 1
