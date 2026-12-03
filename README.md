# ChemDesktop

[![License](https://img.shields.io/badge/License-MIT-blue.svg)](https://opensource.org/licenses/MIT)

**ChemDesktop** is a modular, single-binary cross-platform desktop companion for **Chemotion ELN** built in **Go** using a Backend-for-Frontend (BFF) architecture. It combines a shared `core/` host runtime with pluggable desktop modules:

1. **Local Files (`locallink`)** — Download Chemotion ELN files locally, open them in custom per-extension tools, monitor edits every 5 seconds via SHA-256 checksums, and upload changes back.
2. **Notifications (`notifications`)** — Pair one or more Chemotion ELN instances (`chemotion://notifications/pair`) and receive durable desktop notifications via stateless HTTPS polling (with `ETag` / `304`, offline backoff, clean `401` reconnect prompts, and anti-flood coalescing). _Off by default until Chemotion ELN provides the endpoints it needs._

📖 **Documentation:** [Installation](docs/installation.md) · [User Guide](docs/user-guide.md) · [Code Signing](docs/code-signing.md) · [Contributing](CONTRIBUTING.md) · [Security Policy](SECURITY.md) · [Changelog](CHANGELOG.md)

---

## Get ChemDesktop

Download the installer for Windows, macOS or Linux from the [latest release](https://github.com/Chemotion/ChemDesktop/releases/latest) and follow the [Installation Guide](docs/installation.md). It also covers updating, moving from version 0.1, and uninstalling. Then see the [User Guide](docs/user-guide.md).

---

## Key Features
- **Modular Host Architecture**: Compile-time Go modules (`modules/locallink`, `modules/notifications`) registered on a shared `core.Host` (`127.0.0.1:24363`), toggled cleanly via open `modules.<id>.enabled` config in `config.json`.
- **Cobra CLI + Viper Config + Charm.sh UI**: Clean subcommands (`version`, `status`, `update check|disable|enable`, plus module `SubcommandModule` commands), `CHEMDESKTOP_*` environment layering, and structured logs/styling.
- **Unified `chemotion://` Deep-Link Router**: Routes `chemotion://<module>/<action>?...` to the owning module while preserving bare `chemotion://?url=...` compatibility for unmodified Chemotion ELN servers.
- **Hardened Local BFF & Security**: Per-run `0600` `session.token` exchanged at `POST /api/core/auth/exchange` into an `HttpOnly; SameSite=Strict` cookie (`chemdesktop_session`), DNS-rebinding `Host`/`Origin` CSRF guard (`GET`/`POST`/`PUT`/`PATCH`/`DELETE` + SSE `http.Flusher`), custom institutional CA PEM support (`--ca-cert`, `CHEMDESKTOP_CA_CERT`, or `<AppDataDir>/ca.pem`), `0600` isolated notification secret storage (`secrets.json`), and JWT/`chemtoken_` log/error redaction.
- **Zero-Build Vanilla JS UI**: Embedded SPA (`frontend/shell.js`, `frontend/modules/*.js`) with dynamic `/modules/<id>/` tab mounts, `#<module>` deep tab focus, zero `innerHTML`, and `node --test` coverage (`tests/frontend/helpers.test.mjs`).
- **Portable Settings**: Export/import theme, module enable flags, file handlers, and poll interval via clipboard JSON (`schemaVersion: 1`) without machine paths or ELN tokens.
- **Passive Update Indicator**: Checks GitHub Releases once every 24h (`--disable-update-check` / `--enable-update-check` / `CHEMDESKTOP_DISABLE_UPDATE_CHECK=1`) and colors the header version pill **red** (major/minor behind) or **yellow** (patch behind).
- **System Tray & Native Packaging**: System tray with an alert dot and a tooltip listing what is waiting, and a short menu (`Open ChemDesktop`; **_N_ unread notifications**, **Reconnect \<ELN\>** and **Upload _N_ edited files** only when needed; **Quit ChemDesktop**); modules add entries via `TrayActions` and raise items with `SetAttention`, `--no-tray` / `CHEMDESKTOP_NO_TRAY=1`, plus Linux `.deb`/`.rpm`, Windows `.msi`, and macOS `.app`/`.dmg`.

---

## Building from Source & Testing

```bash
# Pure-Go static binary (default on Linux & Windows; trayless fallback on macOS)
CGO_ENABLED=0 go build -ldflags "-s -w" -o chemdesktop .

# macOS with native AppKit tray & Apple Event URL handler
CGO_ENABLED=1 go build -ldflags "-s -w" -o chemdesktop .

# Windows GUI binary (hides console window)
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "-H=windowsgui -s -w" -o chemdesktop.exe .

# Run verification suite
go vet ./...
go test -race -v ./...
node --test tests/frontend/helpers.test.mjs
```

---

## Data Directory Layout

Platform config root (`os.UserConfigDir()/ChemDesktop`):
- **Linux**: `~/.config/ChemDesktop/`
- **macOS**: `~/Library/Application Support/ChemDesktop/`
- **Windows**: `%APPDATA%\ChemDesktop\`

Files inside `<AppDataDir>`:
- `config.json` — Atomic configuration (`schemaVersion: 1`, `theme`, `customCACertPath`, `update`, shared `profiles`, open `modules.<id>`).
- `modules/<id>/` — Module-private persistent data directories (`host.ModuleDataDir(id)`).
- `secrets.json` — `0600` isolated `TokenStore` holding paired ELN notification tokens.
- `notifications.json` — `0600` cached notification feed (capped at 200 recent items).
- `downloads.db` — SQLite WAL history for `locallink` local files.
- `session.token` — Ephemeral `0600` per-run four-word access token (also shown on the console and by `chemdesktop status`, never in the log).
- `chemdesktop.log` — `0600` rotating diagnostic log (5 MiB `.1`).
- `ca.pem` — Optional custom institutional CA bundle (auto-loaded if present).

---

## Security & Code Signing

See [`SECURITY.md`](SECURITY.md) for vulnerability reporting and our release signing policy.
Free code signing provided by SignPath.io, certificate by SignPath Foundation.

---

## License
MIT License — see [`LICENSE`](LICENSE) for details.

Access tokens are drawn from the [EFF Short Wordlist 1](https://www.eff.org/dice) by the Electronic Frontier Foundation, licensed under [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). Modified: `core/wordlist.txt` drops the dice numbers and the one hyphenated word, `yo-yo`.
