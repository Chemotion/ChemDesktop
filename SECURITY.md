# Security Policy

## Supported Versions

| Version | Supported |
| ------- | --------- |
| `0.2.x` | Yes (Pre-1.0 testing release) |
| `0.1.x` | No (please update to 0.2) |
| `1.x`   | Future stable release line |

## Reporting a Vulnerability

Please report security vulnerabilities privately via GitHub Security Advisories at:
<https://github.com/Chemotion/ChemDesktop/security/advisories/new>

Do **not** open public issues for undisclosed security vulnerabilities (authentication bypasses, path traversal, deep-link injection, or TLS verification issues). Maintainers aim to acknowledge reports within 3 business days.

---

## Code Signing Policy

Free code signing provided by SignPath.io, certificate by SignPath Foundation.

### Team Roles

- **Committers, Reviewers, and Approvers**: [`@harivyasi`](https://github.com/harivyasi) and [`@StarmanMartin`](https://github.com/StarmanMartin) (enforced via [`.github/CODEOWNERS`](.github/CODEOWNERS)).
- Pull requests modifying runtime code, workflows, or packaging require review before merging to protected `main`.

### Build Provenance & Pre-1.0 Releases

- Official release artifacts are built exclusively inside GitHub Actions from protected branches and release tags (`v*`), accompanied by `SHA256SUMS.txt` and SLSA Build Provenance attestations (`actions/attest@v4`).
- Pre-`1.0.0` testing releases (`v0.x.y`, such as `v0.2.0`) may be published with unsigned Windows/macOS installers for early testing while Windows Authenticode onboarding completes. Stable major releases (`v1.0.0+`) require signed release artifacts unless explicitly overridden for emergency testing.

### Privacy & Network Policy

- ChemDesktop collects **zero** telemetry, usage analytics, or crash reports.
- Outbound network connections are restricted strictly to:
  1. User-initiated or explicitly paired **Chemotion ELN** instances (`chemotion://` file transfers and HTTPS notification polling).
  2. Optional passive update checks against `https://api.github.com/repos/Chemotion/ChemDesktop/releases/latest` at most once every 24 hours (disable via `--disable-update-check`, `chemdesktop update disable`, or `CHEMDESKTOP_DISABLE_UPDATE_CHECK=1`).
