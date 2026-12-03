# Changelog

All notable changes to **ChemDesktop** are documented in this file.

## [0.2.0] - Unreleased

Coming from 0.1? Remove it and its settings folder, then install 0.2: see [Installation](docs/installation.md#coming-from-version-01).

### Added
- **Installation Guide** ([docs/installation.md](docs/installation.md)): downloading, installing on Windows, macOS and Linux, getting past the warnings for unsigned testing releases, updating and uninstalling.
- **Login screen.** ChemDesktop's page is protected by a four-word access token (for example `acid-zoom-crane-jolt`). The tab ChemDesktop opens is logged in automatically, and any other tab asks for the token. A tab left open from before a restart no longer locks you out.
- **Settings dialog** (gear icon): Light, Dark or Match system theme (the default, which follows your operating system), and Copy/Paste Settings.
- **Clearer upload errors.** When Chemotion ELN refuses an upload, ChemDesktop says why: for example, that ELN no longer has the file or no longer accepts its link, and that reopening the file from ELN fixes it.
- `chemotion://` links are registered automatically on Windows and Linux when ChemDesktop starts.

### Changed
- **Local Files, redesigned.** One **Upload _N_ edited files** button (keep or delete the local copies), one status per file (Edited, New file, Unchanged, Uploaded, Link expired), servers and folders that fold away, and a ⋮ menu or right-click for each file. Files whose upload link has expired are marked, with an explanation of how to get your changes into ELN. Deleting a file or clearing all asks first when changes are not yet in ELN.
- **Tray menu, shortened.** It shows Open ChemDesktop, **Upload _N_ edited files** only while there are some, and Quit. Clicking the icon opens ChemDesktop. A red dot on the icon and its tooltip show what is waiting.
- ChemDesktop's page moved to `http://127.0.0.1:24363`.
- **Notifications is switched off** until Chemotion ELN supports it.

### Fixed
- **Windows:** double-clicking ChemDesktop now starts it (before, nothing happened).
- **Linux:** ChemDesktop keeps running without a tray icon on desktops that have no tray (such as WSL, or GNOME without the AppIndicator extension).
- Pasting an application path copied with **Copy as path** in Windows Explorer works (the quotes are removed).

## [0.1.0] - 2026-12-02 (Initial ChemDesktop Modular Release)

### Added
- **Modular ChemDesktop Host (`core/`)**: Single static Go binary (`CGO_ENABLED=0` default) with compile-time modules (`core.Module`, `SubcommandModule`, `UIModule`, `core.HostContext`), `ModuleDataDir` (`<AppDataDir>/modules/<id>`), open `modules.<id>` configuration via Viper, shared `ELNProfile` registry, namespaced `/api/core/*` and `/api/modules/<id>/*` routes (`GET`/`POST`/`PUT`/`PATCH`/`DELETE` + SSE `http.Flusher`), `chemotion://<module>/<action>?...` deep-link router (preserving bare `chemotion://?url=...` compatibility), and pre-allocated system tray actions.
- **Cobra CLI & Charm Styling/Logging**: Root command (`version`, `status`, `update check|disable|enable`, module CLI subcommands), `CHEMDESKTOP_*` environment variable layering, and structured logging via `charmbracelet/log`.
- **Notifications Module (`modules/notifications`)**: Durable stateless HTTPS polling (`If-None-Match` / `304`, offline exponential backoff, `401`/`403` clean pause revealing a pre-allocated **Reconnect** tray slot, 4+ item anti-flood coalescing) paired via `chemotion://notifications/pair` with `0600` isolated token storage (`secrets.json`). Off by default until Chemotion ELN provides its pairing page and feed.
- **LocalLink Module (`modules/locallink`)**: Chemotion local file download, SHA-256 edit tracking (`db/` + `monitor/`), custom per-extension handlers, and known-length streamed multipart upload (with permissive unquoted `Content-Disposition` filename handling and path-traversal sanitization).
- **Zero-build Modular Vanilla JS UI (`frontend/`)**: Split into `helpers.js`, `shell.js`, `modules/locallink.js`, and `modules/notifications.js` with dynamic `/modules/<id>/` tab mounts, `#<module>` hash focus, zero `innerHTML`, and `node --test` coverage (`tests/frontend/helpers.test.mjs`).
- **Local BFF Session Auth & Hardened Transport**: Per-run `0600` `session.token` exchanged at `POST /api/core/auth/exchange` (`HttpOnly; SameSite=Strict` `chemdesktop_session` cookie), custom CA PEM support (`--ca-cert`, `CHEMDESKTOP_CA_CERT`, `<AppDataDir>/ca.pem`), JWT/`chemtoken_` secret redaction, rotating `chemdesktop.log` (`0600`), and passive 24h GitHub Releases update indicator (`--disable-update-check` / `--enable-update-check`).
- **Native Installers, Signing & SLSA Provenance**: Linux `.deb`/`.rpm` and Windows `.msi` via nFPM, macOS `.app`/`.dmg` (`ChemDesktop.app`), tag-triggered GitHub Releases (`v*`) supporting unsigned pre-`1.0.0` testing builds and SignPath.io Foundation signing for stable releases, `SHA256SUMS.txt`, and `actions/attest@v4`.
