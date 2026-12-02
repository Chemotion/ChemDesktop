# Authenticated Installers & Code Signing Runbook

This guide explains how **ChemDesktop** release artifacts are verified today and how to enable native OS trust (eliminating **Apple Gatekeeper** and **Microsoft Defender SmartScreen** warnings) without requiring a physical Mac.

---

## 1. Current Verification (Zero Cost, Always Enabled)

Every release built by [`.github/workflows/release.yml`](../.github/workflows/release.yml) automatically includes:

- **`SHA256SUMS.txt`** checksum manifest for all `.deb`, `.rpm`, `.msi`, `.dmg`, and raw binaries.
- **GitHub Artifact Attestations (SLSA Build Provenance / Sigstore)** generated via `actions/attest@v4`:

```bash
sha256sum -c SHA256SUMS.txt --ignore-missing
gh attestation verify chemdesktop_0.1.0_amd64.deb --owner Chemotion
gh attestation verify chemdesktop_0.1.0_amd64.msi --owner Chemotion
gh attestation verify chemdesktop_0.1.0_arm64.dmg --owner Chemotion
```

> **Note:** Pre-`1.0.0` releases (`0.x.y`, including `0.1.0`) are published automatically even without code signing certificates so unsigned executables can be downloaded and tested. Stable major releases (`v1.0.0+`) enforce Windows Authenticode signing via SignPath.io Foundation. GitHub Artifact Attestations always prove cryptographic build provenance back to this repository and workflow commit.

---

## 2. macOS Developer ID Signing & Notarization (No Mac Needed)

GitHub Actions already runs the macOS build and `.dmg` packaging on `macos-latest` runners. You do **not** need a physical Mac to generate the signing credentials—everything can be created on Linux using OpenSSL and uploaded as repository secrets. [`packaging/macos/build-dmg.sh`](../packaging/macos/build-dmg.sh) and [`.github/workflows/release.yml`](../.github/workflows/release.yml) automatically detect these secrets and switch from ad-hoc signing to full Developer ID signing + Apple Notarization (`xcrun notarytool`) + ticket stapling.

### Prerequisites

- Enrolled **Apple Developer Program** account (\$99/year).

### Step A: Generate Private Key and CSR on Linux

```bash
# 1. Generate a 2048-bit RSA private key (keep this secret safe!)
openssl genrsa -out apple_dev_id.key 2048

# 2. Generate a Certificate Signing Request (.csr)
openssl req -new -key apple_dev_id.key -out apple_dev_id.csr \
  -subj "/CN=ChemDesktop Signing/emailAddress=maintainer@example.org"
```

### Step B: Issue Developer ID Application Certificate in Apple Developer Portal

1. Open **Certificates, Identifiers & Profiles** → **Certificates** → **+**.
2. Select **Developer ID Application** (choose **G2 Sub-CA** if prompted).
3. Upload `apple_dev_id.csr`.
4. Download the resulting `developerID_application.cer`.
5. Also download Apple's intermediate certificate (`DeveloperIDG2CA.cer`) from Apple PKI (`https://www.apple.com/certificateauthority/`).

### Step C: Bundle into Legacy `.p12` for macOS Keychain Import

> **Important:** Use OpenSSL's `-legacy` flag (or older PBES1/RC2/3DES ciphers) when exporting `.p12` on modern Linux OpenSSL 3.x so `security import` on `macos-latest` accepts it cleanly.

```bash
openssl x509 -in developerID_application.cer -inform DER -out developerID_application.pem
openssl x509 -in DeveloperIDG2CA.cer -inform DER -out DeveloperIDG2CA.pem

openssl pkcs12 -export -legacy \
  -inkey apple_dev_id.key \
  -in developerID_application.pem \
  -certfile DeveloperIDG2CA.pem \
  -out chemdesktop_dev_id.p12

# Find the exact identity CN/OU string for APPLE_SIGNING_IDENTITY:
openssl x509 -in developerID_application.pem -noout -subject
# Example output: Developer ID Application: Your Org Name (TEAMID1234)
```

### Step D: Create App Store Connect API Key (`.p8`) for Notarization

1. In **App Store Connect** → **Users and Access** → **Integrations** → **App Store Connect API** → **Team Keys**, generate a key with **App Manager** or **Developer** access.
2. Note the **Key ID** (`APPLE_NOTARY_KEY_ID`) and **Issuer ID** (`APPLE_NOTARY_ISSUER_ID`).
3. Download the `AuthKey_<KEYID>.p8` private key file.

### Step E: Configure GitHub Repository Secrets

Base64-encode `.p12` and `.p8` without line wrapping (`base64 -w0` on Linux, `base64 -i ...` on macOS):

```bash
base64 -w0 chemdesktop_dev_id.p12
base64 -w0 AuthKey_<KEYID>.p8
```

Add these 6 secrets in GitHub (**Settings → Secrets and variables → Actions**):

| Secret Name               | Value                                                                     |
| ------------------------- | ------------------------------------------------------------------------- |
| `MACOS_CERT_P12_BASE64`   | Base64 string of `chemdesktop_dev_id.p12`                                 |
| `MACOS_CERT_PASSWORD`     | Password entered during `openssl pkcs12 -export`                          |
| `APPLE_SIGNING_IDENTITY`  | Exact identity string, e.g. `Developer ID Application: Your Org (TEAMID)` |
| `APPLE_NOTARY_KEY_BASE64` | Base64 string of `AuthKey_<KEYID>.p8`                                     |
| `APPLE_NOTARY_KEY_ID`     | App Store Connect Key ID                                                  |
| `APPLE_NOTARY_ISSUER_ID`  | App Store Connect Issuer UUID                                             |

Once configured, CI releases sign `ChemDesktop.app` with Hardened Runtime ([`packaging/macos/entitlements.plist`](../packaging/macos/entitlements.plist)), sign `chemdesktop_*.dmg`, submit it via `xcrun notarytool submit --wait`, and staple the ticket (`xcrun stapler staple`).

---

## 3. Windows Authenticode Signing (`.exe` and `.msi`)

Without an Authenticode signature, Windows Defender SmartScreen displays _"Windows protected your PC"_ until the binary accumulates reputation or the user installs via CLI/unblock.

### SignPath.io Foundation Setup Checklist (Open Source MIT)

Free code signing provided by SignPath.io, certificate by SignPath Foundation.

1. Apply for an open-source **SignPath Foundation** project at <https://about.signpath.io/product/open-source> referencing `https://github.com/Chemotion/ChemDesktop` (`MIT` license, public policy in [`SECURITY.md`](../SECURITY.md)).
2. Create an **Artifact Configuration** in SignPath covering `*.exe` and `*.msi`, and link your GitHub repository + protected `main` / `v*` tag origin policy.
3. Configure GitHub **Settings → Secrets and variables → Actions**:
   - **Repository Variable**: `SIGNPATH_ENABLED` = `true` (leave unset or `false` during pre-`1.0.0` unsigned testing releases)
   - **Repository Secrets**:
     - `SIGNPATH_API_TOKEN`
     - `SIGNPATH_ORGANIZATION_ID`
     - `SIGNPATH_PROJECT_SLUG`
     - `SIGNPATH_SIGNING_POLICY_SLUG`
     - `SIGNPATH_ARTIFACT_CONFIGURATION_SLUG`
4. Once `SIGNPATH_ENABLED=true`, [`.github/workflows/release.yml`](../.github/workflows/release.yml) automatically submits the Windows `.exe` + `.msi` artifact via `signpath/github-action-submit-signing-request@v3`, replaces the unsigned Windows binaries with the signed outputs before SLSA attestation, and enforces signing on `v1.0.0+` major releases.

### Local / Custom `.pfx` Signing (Alternative)

[`packaging/windows/nfpm.yaml`](../packaging/windows/nfpm.yaml) and [`packaging/windows/build-msi.sh`](../packaging/windows/build-msi.sh) also support **nFPM's native MIT-licensed MSI Authenticode signing** via `NFPM_MSI_PFX_FILE`, `NFPM_MSI_PASSPHRASE`, and `NFPM_MSI_TIMESTAMP_URL`.

---

## 4. Linux Packages (`.deb` and `.rpm`)

Standard desktop installations via `sudo apt install ./chemdesktop_*.deb` or `sudo dnf install ./chemdesktop-*.rpm` do not require paid developer certificates, and SLSA build provenance (`gh attestation verify`) + `SHA256SUMS.txt` already authenticate downloads from GitHub Releases.

If you later publish an `apt` or `dnf` repository:

- Generate an Ed25519/RSA release signing GPG key.
- Export the armored public key alongside releases (`chemdesktop-archive-keyring.gpg`) and sign repository metadata (`Release.gpg`) and RPM headers (`NFPM_RPM_SIGNATURE_KEY_FILE`).
