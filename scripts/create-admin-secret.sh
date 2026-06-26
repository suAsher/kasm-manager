#!/usr/bin/env bash
set -Eeuo pipefail

namespace="${KASM_MANAGER_NAMESPACE:-kasm-manager-system}"
secret_name="${KASM_MANAGER_ADMIN_SECRET:-kasm-manager-admin}"
admin_username="${KASM_MANAGER_ADMIN_USERNAME:-admin}"
root_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

required_commands=(go kubectl openssl)
for command_name in "${required_commands[@]}"; do
  if ! command -v "${command_name}" >/dev/null 2>&1; then
    echo "missing required command: ${command_name}" >&2
    exit 127
  fi
done

read -rsp "输入 Kasm Manager 管理员登录密码: " admin_secret
echo
if [[ -z "${admin_secret}" ]]; then
  echo "管理员登录密码不能为空" >&2
  exit 1
fi

mkdir -p "${root_dir}/test-results"
tmp_dir="$(mktemp -d "${root_dir}/test-results/admin-secret-hash.XXXXXX")"
cleanup() {
  rm -rf "${tmp_dir}"
}
trap cleanup EXIT

hash_program="${tmp_dir}/main.go"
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
	hash, err := security.HashPassword(strings.TrimSpace(string(raw)))
	if err != nil {
		panic(err)
	}
	fmt.Print(hash)
}
GO

admin_hash="$(printf '%s' "${admin_secret}" | (cd "${root_dir}" && go run "${hash_program}"))"
unset admin_secret
session_key="$(openssl rand -base64 48)"

kubectl create namespace "${namespace}" --dry-run=client -o yaml | kubectl apply -f -
kubectl -n "${namespace}" create secret generic "${secret_name}" \
  --from-literal=ADMIN_USERNAME="${admin_username}" \
  --from-literal=ADMIN_PASSWORD_HASH="${admin_hash}" \
  --from-literal=SESSION_SIGNING_KEY="${session_key}" \
  --dry-run=client -o yaml | kubectl apply -f -

echo "已创建/更新 Secret: ${namespace}/${secret_name}"
