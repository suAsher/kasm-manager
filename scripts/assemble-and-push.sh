#!/usr/bin/env bash
#
# Assemble the manager image from a prebuilt binary, without a container build.
#
# Why this exists alongside build-and-push.sh: the Dockerfile route needs a
# builder daemon plus the golang and node images, which is a poor fit for the
# only host we can currently build on — a GPU node that is also serving live
# desktops. The manager image is a distroless base plus one static binary, so it
# can be assembled by appending a single layer, which pulls a couple of
# megabytes instead of a gigabyte.
#
# The base is always the distroless image, never the previously published tag:
# appending onto the last release would stack a new copy of the binary on every
# build and grow the image without bound.
#
# Usage:
#   TAG=v0.4.0 MANAGER_BINARY=/tmp/manager-linux scripts/assemble-and-push.sh
#   TAG=v0.4.0 OUTPUT=/tmp/image.tar scripts/assemble-and-push.sh   # no push
set -euo pipefail

tag="${TAG:?TAG is required, for example TAG=v0.4.0}"
image_repository="${IMAGE_REPOSITORY:-registry.cn-shanghai.aliyuncs.com/ashersu/kasm-manager}"
distroless_image="${DISTROLESS_IMAGE:-swr.cn-north-4.myhuaweicloud.com/ddn-k8s/gcr.io/distroless/static-debian12:nonroot}"
manager_binary="${MANAGER_BINARY:-/tmp/manager-linux}"
output="${OUTPUT:-}"

# Must match the Dockerfile's runtime stage, because nothing else sets them.
entrypoint="/manager"
run_as_user="65532:65532"

if [[ ! -f "${manager_binary}" ]]; then
  echo "manager binary not found: ${manager_binary}" >&2
  echo "build it with: CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o ${manager_binary} ./cmd" >&2
  exit 1
fi
if ! file "${manager_binary}" | grep -q "ELF 64-bit.*x86-64"; then
  echo "manager binary is not a linux/amd64 ELF executable: $(file -b "${manager_binary}")" >&2
  exit 1
fi

workdir="$(mktemp -d)"
trap 'rm -rf "${workdir}"' EXIT

install -m 0755 "${manager_binary}" "${workdir}/manager"
layer="${workdir}/layer.tar"
tar --format=ustar -cf "${layer}" -C "${workdir}" manager

target="${image_repository}:${tag}"

if [[ -n "${output}" ]]; then
  # Assemble locally so the result can be inspected before anything is
  # published. Writing a tarball needs no registry credentials; the tag is only
  # the name recorded inside it, but crane requires it either way.
  crane append -b "${distroless_image}" -f "${layer}" -t "${target}" -o "${output}"
  echo "wrote ${output}"
  exit 0
fi

crane append -b "${distroless_image}" -f "${layer}" -t "${target}"
crane mutate "${target}" \
  --entrypoint "${entrypoint}" \
  --user "${run_as_user}" \
  --exposed-ports 8080/tcp \
  --exposed-ports 8081/tcp \
  -t "${target}"

echo "pushed ${target}"
crane digest "${target}"
