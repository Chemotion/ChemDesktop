#!/usr/bin/env bash
set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

default_version() {
  local v
  v="$(sed -nE 's/^var appVersion = "([^"]+)"/\1/p' "${REPO_ROOT}/main.go" | head -n1 || true)"
  echo "${v:-0.1.0}"
}

VERSION=""
TARGET_ARCH="$(go env GOARCH)"
BINARY_PATH=""
OUT_DIR="dist"
APP_ONLY=0

usage() {
  cat <<EOF
Usage: $0 [--version <ver>] [--arch <arm64|amd64>] [--binary <path>] [--out <dir>] [--app-only]

Builds a macOS ChemDesktop.app bundle and compressed .dmg disk image.
Set APPLE_SIGNING_IDENTITY (and optionally APPLE_NOTARY_KEY_PATH,
APPLE_NOTARY_KEY_ID, APPLE_NOTARY_ISSUER_ID) to sign and notarize on macOS.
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
    --app-only)
      APP_ONLY=1
      shift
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
  arm64|amd64) ;;
  *)
    echo "Error: unsupported --arch '${TARGET_ARCH}' (expected arm64 or amd64)." >&2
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
trap 'rm -rf "${TMP_DIR}"' EXIT

cd "${REPO_ROOT}"

BIN="${BINARY_PATH}"
if [[ -z "${BIN}" ]]; then
  BIN="${TMP_DIR}/chemdesktop-darwin-${TARGET_ARCH}"
  if [[ "$(uname -s)" == "Darwin" ]]; then
    echo "==> Building native macOS binary with tray (darwin/${TARGET_ARCH}, CGO_ENABLED=1, version ${VERSION})"
    CGO_ENABLED=1 GOOS=darwin GOARCH="${TARGET_ARCH}" \
      go build -trimpath -ldflags "-s -w -X main.appVersion=${VERSION}" -o "${BIN}" .
  else
    echo "==> Cross-building trayless macOS binary (darwin/${TARGET_ARCH}, CGO_ENABLED=0, version ${VERSION})"
    CGO_ENABLED=0 GOOS=darwin GOARCH="${TARGET_ARCH}" \
      go build -trimpath -ldflags "-s -w -X main.appVersion=${VERSION}" -o "${BIN}" .
  fi
fi

if (( APP_ONLY )); then
  APP_DIR="${OUT_DIR}/ChemDesktop.app"
  rm -rf "${APP_DIR}"
else
  APP_DIR="${TMP_DIR}/dmg-stage/ChemDesktop.app"
fi

mkdir -p "${APP_DIR}/Contents/MacOS" "${APP_DIR}/Contents/Resources"
install -m 0755 "${BIN}" "${APP_DIR}/Contents/MacOS/chemdesktop"

PLIST_CONTENT="$(< packaging/macos/Info.plist.tmpl)"
PLIST_CONTENT="${PLIST_CONTENT//__VERSION__/${VERSION}}"
printf '%s\n' "${PLIST_CONTENT}" > "${APP_DIR}/Contents/Info.plist"
chmod 0644 "${APP_DIR}/Contents/Info.plist"

if command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
  ICONSET_DIR="${TMP_DIR}/AppIcon.iconset"
  mkdir -p "${ICONSET_DIR}"
  for sz in 16 32 128 256 512; do
    sips -z "${sz}" "${sz}" assets/icon.png --out "${ICONSET_DIR}/icon_${sz}x${sz}.png" >/dev/null
    sz2=$((sz * 2))
    sips -z "${sz2}" "${sz2}" assets/icon.png --out "${ICONSET_DIR}/icon_${sz}x${sz}@2x.png" >/dev/null
  done
  iconutil -c icns "${ICONSET_DIR}" -o "${APP_DIR}/Contents/Resources/AppIcon.icns"
else
  echo "Note: sips/iconutil not available on $(uname -s); skipping AppIcon.icns generation."
fi

if [[ -n "${APPLE_SIGNING_IDENTITY:-}" ]]; then
  echo "==> Code-signing ${APP_DIR}"
  codesign --force --deep --options runtime --timestamp \
    --entitlements packaging/macos/entitlements.plist \
    --sign "${APPLE_SIGNING_IDENTITY}" \
    "${APP_DIR}"
  codesign --verify --deep --strict --verbose=2 "${APP_DIR}"
fi

if (( APP_ONLY )); then
  echo "Done. macOS app bundle written to ${APP_DIR}"
  exit 0
fi

command -v hdiutil >/dev/null 2>&1 || {
  echo "Error: hdiutil is required to build a .dmg (run on macOS, or pass --app-only)." >&2
  exit 2
}

STAGE_DIR="${TMP_DIR}/dmg-stage"
ln -s /Applications "${STAGE_DIR}/Applications"
install -m 0644 LICENSE "${STAGE_DIR}/LICENSE.txt"

DMG_OUT="${OUT_DIR}/chemdesktop_${VERSION}_${TARGET_ARCH}.dmg"
rm -f "${DMG_OUT}"
echo "==> Creating disk image ${DMG_OUT}"
hdiutil create \
  -volname "ChemDesktop ${VERSION}" \
  -srcfolder "${STAGE_DIR}" \
  -ov -format UDZO \
  "${DMG_OUT}"

if [[ -n "${APPLE_SIGNING_IDENTITY:-}" ]]; then
  echo "==> Code-signing ${DMG_OUT}"
  codesign --force --timestamp --sign "${APPLE_SIGNING_IDENTITY}" "${DMG_OUT}"

  if [[ -n "${APPLE_NOTARY_KEY_PATH:-}" && -n "${APPLE_NOTARY_KEY_ID:-}" && -n "${APPLE_NOTARY_ISSUER_ID:-}" ]]; then
    echo "==> Notarizing ${DMG_OUT} with Apple notarytool"
    xcrun notarytool submit "${DMG_OUT}" \
      --key "${APPLE_NOTARY_KEY_PATH}" \
      --key-id "${APPLE_NOTARY_KEY_ID}" \
      --issuer "${APPLE_NOTARY_ISSUER_ID}" \
      --wait
    xcrun stapler staple "${DMG_OUT}"
    xcrun stapler validate "${DMG_OUT}"
  fi
fi

echo "Done. macOS DMG written to ${DMG_OUT}"
