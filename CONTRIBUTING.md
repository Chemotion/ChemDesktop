# Contributing to ChemDesktop

Welcome! **ChemDesktop** is licensed under the **MIT License** ([`LICENSE`](LICENSE)). By submitting a pull request, you agree that your contributions are licensed under the MIT License.

---

## Branching & Pull Request Workflow

- **Feature & integration PRs**: Open all pull requests against the active release development branch (currently **`v0.3`**), not `main`.
- **Protected `main`**: `main` requires passing CI (`ubuntu-latest`, `macos-latest`, `windows-latest`) and `CODEOWNERS` review (`@harivyasi`, `@StarmanMartin`). The active release branch is merged into `main` when ready to cut a release.
- **Releases**: GitHub Releases are created **only** from `v*` tags pointing to commits on `main` (enforced by [`.github/workflows/release.yml`](.github/workflows/release.yml)).
- **Before every release**, upgrade fully on the release branch: Go in `go.mod` to the latest patch release, all dependencies (`go get -u ./...` then `go mod tidy`) and the GitHub Actions used in the workflows. Then `govulncheck ./...` must report no vulnerabilities affecting the code, and the full test suite must pass.

---

## Modular Architecture

ChemDesktop compiles functional modules into a single cross-platform binary managed by `core.Host`:

- `core/` — Shared BFF server (`127.0.0.1:24363`), per-run pairing auth (`session.token` + `HttpOnly; SameSite=Strict` cookie), CSRF guard, custom institutional CA TLS transport, Viper/Cobra/Charm CLI & logging, system tray, and update checker.
- `core/config/` — Atomic `config.json` (`schemaVersion: 1`), `GetModuleDataDir(id)` (`<AppDataDir>/modules/<id>`), open per-module config (`LoadModuleConfig` / `SaveModuleConfig` / `IsModuleEnabled` / `SetModuleEnabled`), shared `ELNProfile` registry, and `0600` isolated `TokenStore` (`secrets.json`).
- `modules/locallink/` — Chemotion ELN file download/upload & SHA-256 edit monitor.
- `modules/notifications/` — Stateless HTTPS notification polling & coalesced desktop notifications.

### Adding a New Module

Implement `core.Module` (and optionally `core.SubcommandModule` and `core.UIModule`):

1. **Per-module config & state**: Use `config.LoadModuleConfig(id, &cfg)` / `config.SaveModuleConfig(id, cfg)` and `host.ModuleDataDir(id)` (`<AppDataDir>/modules/<id>`) without modifying `core/config` structs.
2. **Shared ELN profiles**: Read/register ELN connections through `config.LoadELNProfiles()` / `config.UpsertELNProfile(...)`.
3. **CLI subcommands**: Implement `core.SubcommandModule` (`Commands() []*cobra.Command`) to mount headless CLI subcommands directly onto `chemdesktop`.
4. **Frontend UI & streaming**: Implement `core.UIModule` (`FrontendFS() (fs.FS, error)`) and advertise `ScriptURL: "/modules/<id>/..."` in `ModuleMeta` using zero-build vanilla JS with **zero `innerHTML`**; `PUT`/`PATCH` and SSE (`http.Flusher`) work out of the box behind `WithCSRFGuard`.

---

## Preferred Go Libraries & Guardrails

- **CLI**: [`github.com/spf13/cobra`](https://github.com/spf13/cobra)
- **Configuration / Env layering**: [`github.com/spf13/viper`](https://github.com/spf13/viper) (use `core/config` atomic save helpers for persisting `config.json`)
- **Terminal styling, logging & interactive TUI**: [`charm.sh`](https://charm.sh) (`lipgloss`, `log`, `bubbletea`, `huh`)
- **Pure Go (`CGO_ENABLED=0`)**: Default builds on Linux and Windows must stay pure Go (`CGO_ENABLED=0`). Gate OS-specific CGO code with build tags.
- **`os/exec` allowlist**: Subprocess execution outside explicitly reviewed host/launcher packages is flagged by CI (`.github/workflows/ci.yml`). Explain any new external process invocation in your PR description.

---

## Local Verification Checklist

Run before opening a PR:

```bash
go mod verify
test -z "$(gofmt -l .)"
go vet ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
go test -count=1 -race ./...
node --check frontend/helpers.js frontend/shell.js frontend/modules/locallink.js frontend/modules/notifications.js
node --test tests/frontend/helpers.test.mjs
```
