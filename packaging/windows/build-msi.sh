#!/usr/bin/env bash
set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
NFPM_VERSION="${NFPM_VERSION:-v2.49.0}"
WINRES_VERSION="${WINRES_VERSION:-v0.3.3}"

default_version() {
  local v
  v="$(sed -nE 's/^var appVersion = "([^"]+)"/\1/p' "${REPO_ROOT}/main.go" | head -n1 || true)"
  echo "${v:-0.1.0}"
}

VERSION=""
TARGET_ARCH="amd64"
BINARY_PATH=""
OUT_DIR="dist"

usage() {
  cat <<EOF
Usage: $0 [--version <ver>] [--arch <amd64>] [--binary <path>] [--out <dir>]

Builds Windows .msi installers using MIT-licensed nFPM (${NFPM_VERSION}).
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      VERSION="$2"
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

case "${TARGET_ARCH}" in
  amd64) ;;
  *)
    echo "Error: unsupported --arch '${TARGET_ARCH}' (expected amd64)." >&2
    exit 2
    ;;
esac

abs_path() {
  case "$1" in
    /*) echo "$1" ;;
    *)  echo "$(pwd)/$1" ;;
  esac
}

OUT_DIR="$(abs_path "${OUT_DIR}")"
if [[ -n "${BINARY_PATH}" ]]; then
  BINARY_PATH="$(abs_path "${BINARY_PATH}")"
  if [[ ! -f "${BINARY_PATH}" ]]; then
    echo "Error: binary not found at '${BINARY_PATH}'." >&2
    exit 2
  fi
fi

mkdir -p "${OUT_DIR}"
TMP_DIR="$(mktemp -d)"
GEN_SYSO=""
cleanup() {
  rm -rf "${TMP_DIR}"
  if [[ -n "${GEN_SYSO}" ]]; then
    rm -f "${GEN_SYSO}"
  fi
}
trap cleanup EXIT

run_nfpm() {
  if command -v nfpm >/dev/null 2>&1; then
    nfpm "$@"
  else
    env -u GOOS -u GOARCH go run "github.com/goreleaser/nfpm/v2/cmd/nfpm@${NFPM_VERSION}" "$@"
  fi
}

cd "${REPO_ROOT}"

CORE_VER="${VERSION#v}"
CORE_VER="${CORE_VER%%[-+]*}"
IFS='.' read -r _maj _min _pat _ <<< "${CORE_VER}.0.0"
MSI_FILE_VERSION="${_maj:-0}.${_min:-0}.${_pat:-0}.0"

BIN="${BINARY_PATH}"
if [[ -z "${BIN}" ]]; then
  if [[ ! -f "${REPO_ROOT}/rsrc_windows_${TARGET_ARCH}.syso" ]]; then
    echo "==> Generating Windows PE resources (winres/${WINRES_VERSION}, arch ${TARGET_ARCH}, version ${MSI_FILE_VERSION})"
    env -u GOOS -u GOARCH go run "github.com/tc-hib/go-winres@${WINRES_VERSION}" make \
      --in winres/winres.json --out rsrc --arch "${TARGET_ARCH}" \
      --product-version "${MSI_FILE_VERSION}" --file-version "${MSI_FILE_VERSION}"
    GEN_SYSO="${REPO_ROOT}/rsrc_windows_${TARGET_ARCH}.syso"
  fi
  BIN="${TMP_DIR}/chemdesktop-windows-${TARGET_ARCH}.exe"
  echo "==> Building static Windows binary (windows/${TARGET_ARCH}, version ${VERSION})"
  CGO_ENABLED=0 GOOS=windows GOARCH="${TARGET_ARCH}" \
    go build -trimpath -ldflags "-H=windowsgui -s -w -X main.appVersion=${VERSION}" -o "${BIN}" .
fi

MSI_OUT="${OUT_DIR}/chemdesktop_${VERSION}_${TARGET_ARCH}.msi"
echo "==> Packaging ${MSI_OUT}"
VERSION="${VERSION}" MSI_FILE_VERSION="${MSI_FILE_VERSION}" PKG_ARCH="${TARGET_ARCH}" BINARY_PATH="${BIN}" \
  NFPM_MSI_PFX_FILE="${NFPM_MSI_PFX_FILE:-}" \
  NFPM_MSI_TIMESTAMP_URL="${NFPM_MSI_TIMESTAMP_URL:-}" \
  run_nfpm package --config packaging/windows/nfpm.yaml --packager msi --target "${MSI_OUT}"

echo "Done. Windows MSI written to ${MSI_OUT}"
