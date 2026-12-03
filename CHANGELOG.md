# Changelog

All notable changes to **ChemDesktop** are documented in this file.

## [0.1.0] - Unreleased (Initial ChemDesktop Modular Release)

### Added
- **Modular ChemDesktop Host (`core/`)**: Single static Go binary (`CGO_ENABLED=0` default) with compile-time modules (`core.Module`, `SubcommandModule`, `UIModule`, `core.HostContext`), `ModuleDataDir` (`<AppDataDir>/modules/<id>`), open `modules.<id>` configuration via Viper, shared `ELNProfile` registry, namespaced `/api/core/*` and `/api/modules/<id>/*` routes (`GET`/`POST`/`PUT`/`PATCH`/`DELETE` + SSE `http.Flusher`), `chemotion://<module>/<action>?...` deep-link router (preserving bare `chemotion://?url=...` compatibility), and pre-allocated system tray actions.
- **Cobra CLI & Charm Styling/Logging**: Root command (`version`, `status`, `update check|disable|enable`, module CLI subcommands), `CHEMDESKTOP_*` environment variable layering, and structured logging via `charmbracelet/log`.
- **Notifications Module (`modules/notifications`)**: Durable stateless HTTPS polling (`If-None-Match` / `304`, offline exponential backoff, `401`/`403` clean pause revealing a pre-allocated **Reconnect** tray slot, 4+ item anti-flood coalescing) paired via `chemotion://notifications/pair` with `0600` isolated token storage (`secrets.json`). Off by default until Chemotion ELN provides its pairing page and feed ([roadmap](docs/roadmap.md)).
- **LocalLink Module (`modules/locallink`)**: Chemotion local file download, SHA-256 edit tracking (`db/` + `monitor/`), custom per-extension handlers, and known-length streamed multipart upload (with permissive unquoted `Content-Disposition` filename handling and path-traversal sanitization).
- **Zero-build Modular Vanilla JS UI (`frontend/`)**: Split into `helpers.js`, `shell.js`, `modules/locallink.js`, and `modules/notifications.js` with dynamic `/modules/<id>/` tab mounts, `#<module>` hash focus, zero `innerHTML`, and `node --test` coverage (`tests/frontend/helpers.test.mjs`).
- **Local BFF Session Auth & Hardened Transport**: Per-run `0600` `session.token` exchanged at `POST /api/core/auth/exchange` (`HttpOnly; SameSite=Strict` `chemdesktop_session` cookie), custom CA PEM support (`--ca-cert`, `CHEMDESKTOP_CA_CERT`, `<AppDataDir>/ca.pem`), JWT/`chemtoken_` secret redaction, rotating `chemdesktop.log` (`0600`), and passive 24h GitHub Releases update indicator (`--disable-update-check` / `--enable-update-check`).
- **Native Installers, Signing & SLSA Provenance**: Linux `.deb`/`.rpm` and Windows `.msi` via nFPM, macOS `.app`/`.dmg` (`ChemDesktop.app`), tag-triggered GitHub Releases (`v*`) supporting unsigned pre-`1.0.0` testing builds and SignPath.io Foundation signing for stable releases, `SHA256SUMS.txt`, and `actions/attest@v4`.
