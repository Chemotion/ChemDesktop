#!/usr/bin/env bash
set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
NFPM_VERSION="${NFPM_VERSION:-v2.49.0}"

default_version() {
  local v
  v="$(sed -nE 's/^var appVersion = "([^"]+)"/\1/p' "${REPO_ROOT}/main.go" | head -n1 || true)"
  echo "${v:-0.1.0}"
}

VERSION=""
RELEASE="1"
TARGET_ARCH="all"
BINARY_PATH=""
OUT_DIR="dist"

usage() {
  cat <<EOF
Usage: $0 [--version <ver>] [--release <rel>] [--arch <amd64|arm64|all>] [--binary <path>] [--out <dir>]

Builds Linux .deb and .rpm packages using MIT-licensed nFPM (${NFPM_VERSION}).
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      VERSION="$2"
      shift 2
      ;;
    --release)
      RELEASE="$2"
      shift 2
      ;;
    --arch)
      TARGET_ARCH="$2"
      shift 2
      ;;
    --binary)
      BINARY_PATH="$2"
      shift 2
      ;;
    --out)
      OUT_DIR="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Error: unknown argument '$1'" >&2
      usage >&2
      exit 2
      ;;
  esac
done

VERSION="${VERSION:-$(default_version)}"

abs_path() {
  case "$1" in
    /*) echo "$1" ;;
    *)  echo "$(pwd)/$1" ;;
  esac
}

OUT_DIR="$(abs_path "${OUT_DIR}")"
if [[ -n "${BINARY_PATH}" ]]; then
  BINARY_PATH="$(abs_path "${BINARY_PATH}")"
  if [[ "${TARGET_ARCH}" == "all" ]]; then
    echo "Error: --binary can only be used with a single --arch (amd64 or arm64)." >&2
    exit 2
  fi
  if [[ ! -f "${BINARY_PATH}" ]]; then
    echo "Error: binary not found at '${BINARY_PATH}'." >&2
    exit 2
  fi
fi

ARCHS=()
case "${TARGET_ARCH}" in
  amd64|arm64) ARCHS=("${TARGET_ARCH}") ;;
  all)         ARCHS=("amd64" "arm64") ;;
  *)
    echo "Error: unsupported --arch '${TARGET_ARCH}' (expected amd64, arm64, or all)." >&2
    exit 2
    ;;
esac

mkdir -p "${OUT_DIR}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

run_nfpm() {
  if command -v nfpm >/dev/null 2>&1; then
    nfpm "$@"
  else
    env -u GOOS -u GOARCH go run "github.com/goreleaser/nfpm/v2/cmd/nfpm@${NFPM_VERSION}" "$@"
  fi
}

rpm_arch_for() {
  case "$1" in
    amd64) echo "x86_64" ;;
    arm64) echo "aarch64" ;;
    *)     return 1 ;;
  esac
}

cd "${REPO_ROOT}"

for ARCH in "${ARCHS[@]}"; do
  BIN="${BINARY_PATH}"
  if [[ -z "${BIN}" ]]; then
    BIN="${TMP_DIR}/chemdesktop-linux-${ARCH}"
    echo "==> Building static Linux binary (linux/${ARCH}, version ${VERSION})"
    CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" \
      go build -trimpath -ldflags "-s -w -X main.appVersion=${VERSION}" -o "${BIN}" .
  fi
  chmod 0755 "${BIN}"

  RPM_ARCH="$(rpm_arch_for "${ARCH}")"
  DEB_OUT="${OUT_DIR}/chemdesktop_${VERSION}_${ARCH}.deb"
  RPM_OUT="${OUT_DIR}/chemdesktop-${VERSION}-${RELEASE}.${RPM_ARCH}.rpm"

  echo "==> Packaging ${DEB_OUT}"
  VERSION="${VERSION}" RELEASE="${RELEASE}" PKG_ARCH="${ARCH}" BINARY_PATH="${BIN}" \
    run_nfpm package --config packaging/linux/nfpm.yaml --packager deb --target "${DEB_OUT}"

  echo "==> Packaging ${RPM_OUT}"
  VERSION="${VERSION}" RELEASE="${RELEASE}" PKG_ARCH="${ARCH}" BINARY_PATH="${BIN}" \
    run_nfpm package --config packaging/linux/nfpm.yaml --packager rpm --target "${RPM_OUT}"
done

echo "Done. Linux packages written to ${OUT_DIR}"
