#!/usr/bin/env bash
set -Eeuo pipefail

root_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${root_dir}"

image_repository="${IMAGE_REPOSITORY:-registry.cn-shanghai.aliyuncs.com/ashersu/kasm-manager}"
tag="${TAG:-$(date +%Y%m%d%H%M%S)}"
image="${image_repository}:${tag}"

docker_cmd="${DOCKER:-docker}"
platform="${PLATFORM:-linux/amd64}"
push_latest="${PUSH_LATEST:-false}"
dry_run="${DRY_RUN:-false}"
no_cache="${NO_CACHE:-false}"

node_image="${NODE_IMAGE:-swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io/library/node:24-alpine}"
go_image="${GO_IMAGE:-swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io/library/golang:1.25}"
distroless_image="${DISTROLESS_IMAGE:-swr.cn-north-4.myhuaweicloud.com/ddn-k8s/gcr.io/distroless/static-debian12:nonroot}"
go_proxy="${GOPROXY:-https://repo.huaweicloud.com/repository/goproxy/,https://goproxy.cn,direct}"
go_sumdb="${GOSUMDB:-sum.golang.org}"
npm_registry="${NPM_REGISTRY:-https://repo.huaweicloud.com/repository/npm/}"
helm_release="${HELM_RELEASE:-kasm-manager}"
helm_namespace="${HELM_NAMESPACE:-kasm-manager-system}"
helm_values="${HELM_VALUES:-values-vke.yaml}"

usage() {
  cat <<'USAGE'
Build and push the Kasm Manager image.

Environment variables:
  IMAGE_REPOSITORY   Target repository. Default: registry.cn-shanghai.aliyuncs.com/ashersu/kasm-manager
  TAG                Image tag. Default: current timestamp, for example 20260628123045
  PLATFORM           Docker build platform. Default: linux/amd64
  PUSH_LATEST        Also tag and push :latest when true. Default: false
  NO_CACHE           Disable Docker build cache when true. Default: false
  DRY_RUN            Print commands without running them when true. Default: false
  NODE_IMAGE         Node builder image. Default: Huawei SWR docker.io/library/node mirror
  GO_IMAGE           Go builder image. Default: Huawei SWR docker.io/library/golang mirror
  DISTROLESS_IMAGE   Runtime image. Default: Huawei SWR gcr.io/distroless mirror
  GOPROXY            Go module proxy. Default: Huawei Go proxy, goproxy.cn, direct
  NPM_REGISTRY       npm registry. Default: Huawei npm mirror

Examples:
  TAG=v0.1.5 scripts/build-and-push.sh
  TAG=v0.1.5 PUSH_LATEST=true scripts/build-and-push.sh
  TAG=v0.1.5 PLATFORM=linux/arm64 scripts/build-and-push.sh
USAGE
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  usage
  exit 0
fi

run() {
  if [[ "${dry_run}" == "true" ]]; then
    printf '+'
    printf ' %q' "$@"
    printf '\n'
    return 0
  fi
  "$@"
}

require_command() {
  local command_name="$1"
  if [[ "${dry_run}" == "true" ]]; then
    return 0
  fi
  if ! command -v "${command_name}" >/dev/null 2>&1; then
    echo "missing required command: ${command_name}" >&2
    exit 127
  fi
}

if [[ ! -f Dockerfile || ! -f go.mod || ! -f web/package-lock.json || ! -d charts/kasm-manager ]]; then
  echo "must run from a complete kasm-manager project checkout" >&2
  exit 1
fi

require_command "${docker_cmd}"

build_args=(
  build
  --pull
  --platform "${platform}"
  --build-arg "NODE_IMAGE=${node_image}"
  --build-arg "GO_IMAGE=${go_image}"
  --build-arg "DISTROLESS_IMAGE=${distroless_image}"
  --build-arg "GOPROXY=${go_proxy}"
  --build-arg "GOSUMDB=${go_sumdb}"
  --build-arg "NPM_REGISTRY=${npm_registry}"
  -t "${image}"
)

if [[ "${no_cache}" == "true" ]]; then
  build_args+=(--no-cache)
fi
build_args+=(.)

echo "Building image: ${image}"
echo "Base images:"
echo "  node:      ${node_image}"
echo "  go:        ${go_image}"
echo "  runtime:   ${distroless_image}"
echo "Module sources:"
echo "  GOPROXY:   ${go_proxy}"
echo "  npm:       ${npm_registry}"

run "${docker_cmd}" "${build_args[@]}"
run "${docker_cmd}" push "${image}"

if [[ "${push_latest}" == "true" && "${tag}" != "latest" ]]; then
  latest_image="${image_repository}:latest"
  run "${docker_cmd}" tag "${image}" "${latest_image}"
  run "${docker_cmd}" push "${latest_image}"
fi

cat <<EOF

构建并推送完成: ${image}

部署命令:
helm upgrade --install ${helm_release} charts/kasm-manager \\
  -n ${helm_namespace} --create-namespace \\
  -f ${helm_values} \\
  --set image.repository=${image_repository} \\
  --set image.tag=${tag}

如果部署目录没有 ${helm_values}，先把你的 values 文件同步到部署机器，或把 -f ${helm_values} 去掉后改用 --set 参数。
EOF
