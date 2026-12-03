# ChemDesktop User Guide

**ChemDesktop** is your modular desktop companion for **Chemotion ELN**. It gives you a simple local web dashboard and system tray menu with two built-in modules:

1. **Local Files** — Open files from a Chemotion ELN server in your desktop applications, track local edits automatically, and upload changes back.
2. **Notifications** — Pair one or more Chemotion ELN instances to receive reliable desktop notifications even while browser tabs are closed. _Not available yet: this module is off until Chemotion ELN supports it (see [roadmap](roadmap.md))._

For installation and protocol-handler setup, see the [README](../README.md). For architecture and contribution details, see the [Contributing Guide](../CONTRIBUTING.md).

---

## Starting the App

Launch **ChemDesktop** (from your applications menu or by running `chemdesktop`). On start it:

- adds the ChemDesktop icon to your system tray,
- opens `http://127.0.0.1:24363` in your default web browser, and
- listens for `chemotion://` links.

Closing the browser tab does **not** stop ChemDesktop; it continues monitoring files and polling paired ELN notifications in the background. Launching `chemdesktop` again brings the running dashboard back to the front.

### Logging In

Each time ChemDesktop starts it creates a new four-word **access token** (for example `acid-zoom-crane-jolt`). The browser tab ChemDesktop opens for you is logged in automatically. A tab that is not logged in (for example one left open from before a restart, or a bookmark of `http://127.0.0.1:24363`) shows a **Log In** screen instead:

- type the token shown in the terminal ChemDesktop was started from (`Access token for the login screen: …`), or shown by `chemdesktop status`, or stored in `session.token` in the app data folder (on Windows `%APPDATA%\ChemDesktop\session.token`); spaces instead of dashes and capital letters are fine; or
- open ChemDesktop from the tray, or run `chemdesktop` again, which opens a tab that is already logged in.

On Windows, ChemDesktop started by double-click has no terminal; started from PowerShell or cmd it prints its messages there (the prompt comes back right away, so they appear below it).

After 10 failed logins within a minute, logging in pauses for 30 seconds, doubling each time it happens again (up to 15 minutes). While paused, even the correct token is refused, so wait for the countdown. If it keeps happening, close any ChemDesktop tab left open from before a restart. The token is never written to `chemdesktop.log`.

### System Tray Menu

Clicking the tray icon opens ChemDesktop. When something is waiting for you, the icon gets a red dot, and hovering it lists what is waiting (and any upload or download in progress). The menu holds only what needs you now:

| Menu item                                            | What it does                                                                                       |
| ---------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| **Open ChemDesktop**                                 | Open `http://127.0.0.1:24363` in your default browser.                                             |
| **_N_ unread notifications** _(only while unread)_   | Open the Notifications tab.                                                                        |
| **Reconnect …** _(only if a token expired)_          | Re-open pairing for that ELN. With several expired ELNs this is a submenu with one entry per ELN.  |
| **Upload _N_ edited files** _(only while edited)_    | Submenu: upload every edited file to its ELN and **Keep local copies** or **Delete local copies**. Greyed out while a transfer runs. |
| **Quit ChemDesktop**                                 | Stop the local server, drain active tasks, close the database, and quit.                           |

Everything else (syncing notifications now, per-file uploads) is in the app.

On headless machines without a desktop session, pass `--no-tray` or set `CHEMDESKTOP_NO_TRAY=1` (headless Linux without D-Bus/X11/Wayland disables the tray automatically).

---

## Local Files Module

1. **Open a link.** Click a `chemotion://` link in Chemotion ELN. ChemDesktop downloads the file into a per-server folder and opens it in your editor.
2. **Edit.** Save changes in any desktop application. ChemDesktop detects edits every few seconds via SHA-256 checksums.
3. **Upload.** Click **Upload _N_ edited files** at the top (or in the tray menu), or the upload icon on a file, and choose whether to keep or delete the local copies.

Each file shows one status: **Edited** or **New file** (ready to upload, with the time left on its upload link), **Unchanged**, **Uploaded** (uploaded and kept here; later changes are not uploaded), or **Link expired**. Click a file's name to open it; the ⋮ button or a right-click has the other actions. Servers and folders fold away with the arrow in front of them.

### When an upload link expires

ELN's upload link for a file is only valid for a while. Once it has expired, the file's changes can no longer be uploaded: the file is marked **Link expired**, a notice above the list says so, and the tray tooltip mentions it. To get your changes into ELN, open the file again from Chemotion ELN: a fresh copy with a new link is downloaded next to the old one (which stays, so nothing is lost). Copy your changes into the new copy, then upload it.

The same applies when an upload fails because Chemotion ELN no longer has the file (it was deleted or replaced there) or no longer accepts its link: the message says so, and reopening the file from ELN is the way out. Other failures name ELN's answer; details are in `chemdesktop.log`.

### Custom Default Applications (e.g. OpenOffice for `.docx`)

Open **Settings → Default applications → Manage…** (also in the ⋯ menu, and on a file's ⋮ menu as **Set default application…**) to map a file extension (`.docx`, `.dx`, `.mol`) to a local executable and optional arguments (`{file}` marks where the file path is inserted).

### Scan and clear (⋯ menu)

- **Scan download folder for new files** links new files you placed manually alongside downloaded files and prunes records for files deleted from disk.
- **Clear all…** removes all tracked local files and history; it warns first if any file has changes not yet in ELN.

---

## Notifications Module

> **Not available yet.** This module is off by default because Chemotion ELN does not yet provide the pairing page and feed it needs. See [roadmap](roadmap.md) for what is missing and how to switch it on for testing.

1. Switch to the **Notifications** tab in ChemDesktop or click a **Connect to ChemDesktop** (`chemotion://notifications/pair`) link in your Chemotion ELN.
2. ChemDesktop stores the ELN access token securely inside `secrets.json` (`0600`) and polls your paired ELN(s) over HTTPS at a configurable interval (default 45s).
3. When multiple notifications arrive while your computer was asleep or offline, ChemDesktop summarizes batches of 4 or more into a single desktop notification to avoid notification spam.
4. Click any notification card in the dashboard to mark it read and open its Chemotion ELN page. If a token expires (`401`), polling pauses cleanly and **Reconnect** appears in both the dashboard and system tray.

**Several ELNs and accounts.** Pair as many ELNs as you like; they are checked in parallel (up to 4 at a time), so a slow or unreachable ELN does not delay the others. To pair more than one account on the same ELN, give each an **Account** (for example your ELN login or e-mail) in the Pair dialog, or use a pairing link that includes `account=`. Pairing the same ELN and account again replaces its token; without an account, each ELN has a single pairing as before.

---

## Settings Portability & Updates

- **Settings (gear icon, top right)**: Choose a **Light**, **Dark** or **Match system** theme (the default, which follows your operating system). **Copy Settings** / **Paste Settings** export and import `schemaVersion: 1` JSON containing theme, module preferences, custom file handlers, and notification polling interval — never download histories, local machine paths, or ELN tokens.
- **Passive Update Indicator**: Click the header version pill (`v0.1.0`, yellow for patch updates, red for minor/major updates) to check manually or disable auto-checks (`--disable-update-check` / `CHEMDESKTOP_DISABLE_UPDATE_CHECK=1`).

---

## Data & File Locations

- **Downloaded files**: `~/Documents/ChemDesktop/` (`~/ChemDesktop/` on Linux if `Documents` does not exist), organized by server hostname, so files from several ELNs (even with the same name) never collide and each uploads back to its own ELN.
- **App data**:
  - Linux: `~/.config/ChemDesktop/`
  - macOS: `~/Library/Application Support/ChemDesktop/`
  - Windows: `%APPDATA%\ChemDesktop\`
    Contains `config.json`, `secrets.json`, `notifications.json`, `downloads.db`, `session.token`, `chemdesktop.log`, and optional `ca.pem` for institutional CA certificates.
