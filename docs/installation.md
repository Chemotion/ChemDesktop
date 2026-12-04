# Installing ChemDesktop

ChemDesktop runs on your own computer and opens files from Chemotion ELN in your desktop applications. This page covers downloading, installing, starting, updating and removing it. To learn how to use it, see the [User Guide](user-guide.md).

---

## 1. Download

Open the [latest release](https://github.com/Chemotion/ChemDesktop/releases/latest) and download the file for your computer from **Assets**:

| Your computer | Download |
| --- | --- |
| Windows (64-bit) | `chemdesktop_<version>_amd64.msi` |
| macOS, Apple silicon (M1 and later) | `chemdesktop_<version>_arm64.dmg` |
| macOS, Intel | `chemdesktop_<version>_amd64.dmg` |
| Ubuntu, Debian and similar | `chemdesktop_<version>_amd64.deb` (`arm64.deb` on ARM) |
| Fedora, RHEL, openSUSE and similar | `chemdesktop-<version>-1.x86_64.rpm` (`aarch64.rpm` on ARM) |

Not sure which Mac you have? Open the Apple menu → **About This Mac**: "Chip: Apple M…" means Apple silicon, "Processor: Intel…" means Intel.

The files named just `chemdesktop-<version>-<system>-<arch>` are the bare program without an installer. Use the installers above unless you know you need them.

---

## 2. Install

> **Testing releases are not yet code-signed.** Until version 1.0, Windows and macOS warn that the app comes from an unknown or unverified developer. The steps below show how to continue. To check that a download is genuine, see [Checking a download](#checking-a-download-optional).

### Windows

1. If your browser warns that the file is not commonly downloaded, choose **Keep** (in Edge: **…** → **Keep** → **Show more** → **Keep anyway**).
2. Double-click the `.msi` file.
3. If **Windows protected your PC** appears, click **More info** → **Run anyway**.

ChemDesktop installs for your user account only, so you don't need administrator rights. It adds **ChemDesktop** to the Start menu.

### macOS

1. Open the `.dmg` file and drag **ChemDesktop** onto **Applications**.
2. Open ChemDesktop from Applications. macOS refuses the first time because Apple cannot check the app. Click **Done** (or **OK**).
3. Open **System Settings** → **Privacy & Security**, scroll down to the message about ChemDesktop and click **Open Anyway**. Confirm with your password.

You only need to do this once per installed version. ChemDesktop has no Dock icon: it lives in the menu bar at the top of the screen. macOS 12 (Monterey) or later is required.

### Linux

Install the package with your package manager, which also installs what it depends on:

```bash
# Ubuntu, Debian and similar
sudo apt install ./chemdesktop_<version>_amd64.deb

# Fedora, RHEL and similar
sudo dnf install ./chemdesktop-<version>-1.x86_64.rpm
```

ChemDesktop then appears in your applications menu.

---

## 3. First start

Start **ChemDesktop** from the Start menu, Applications folder or applications menu. It:

- puts its icon in the system tray (macOS: the menu bar), and
- opens its page, `http://127.0.0.1:24363`, in your web browser. You are logged in already.

Nothing needs setting up. In Chemotion ELN, click the ChemDesktop link of a file. The first time, your browser asks whether to open ChemDesktop: allow it, and tick **Always allow** if offered. The file downloads and opens in your desktop application. If ChemDesktop isn't running, the link starts it.

Closing the browser tab does not stop ChemDesktop: reopen its page from the tray icon. To stop it, use **Quit ChemDesktop** in the tray menu.

**No tray icon on Linux?** Some desktops, such as GNOME without the "AppIndicator" extension, have no tray. ChemDesktop then runs without one. Start it again from the applications menu to bring its page back.

---

## 4. Updating

When a newer version exists, the version label at the top of ChemDesktop's page turns yellow or red. To update:

1. Upload any edited files that are still waiting (see the [User Guide](user-guide.md)).
2. Quit ChemDesktop (tray menu → **Quit ChemDesktop**).
3. Download and install the new version as in [step 2](#2-install). It replaces the old one and keeps your settings and file list.

### Coming from version 0.1

Version 0.2 changes a lot, so start fresh instead of updating in place:

1. Upload any edited files that are still waiting, then quit ChemDesktop 0.1.
2. Remove version 0.1 as described in [Uninstalling](#5-uninstalling), including its settings folder. If you ran the bare program file, just delete that file.
3. Install version 0.2 as in [step 2](#2-install).

Bookmarks to ChemDesktop's page from 0.1 don't work anymore. Its address is now `http://127.0.0.1:24363`, or simply open it from the tray icon.

---

## 5. Uninstalling

First upload any edited files you want to keep in Chemotion ELN, then quit ChemDesktop.

- **Windows:** **Settings** → **Apps** → **Installed apps** → **ChemDesktop** → **Uninstall**.
- **macOS:** drag **ChemDesktop** from Applications to the Bin.
- **Linux:** `sudo apt remove chemdesktop` or `sudo dnf remove chemdesktop`.

This removes the program. To remove everything, also delete these two folders:

- **Your settings and file list:**
  - Windows: `%APPDATA%\ChemDesktop` (paste this into the File Explorer address bar)
  - macOS: `~/Library/Application Support/ChemDesktop` (in Finder: **Go** → **Go to Folder…**)
  - Linux: `~/.config/ChemDesktop`
- **Downloaded files:** `ChemDesktop` in your Documents folder (on Linux `~/ChemDesktop` if there is no Documents folder). Check first that nothing in it is still needed.

---

## Checking a download (optional)

Each release lists `SHA256SUMS.txt` with a checksum for every file. To compare, put it in the same folder as your download and run:

- **Linux and macOS:** `shasum -a 256 -c SHA256SUMS.txt --ignore-missing` (on Linux `sha256sum` also works), which should print `OK` for your file.
- **Windows (PowerShell):** `Get-FileHash .\chemdesktop_<version>_amd64.msi`, then check that the hash matches the line for that file in `SHA256SUMS.txt`.

Every release file also carries a GitHub build attestation that proves it was built from this repository. With the GitHub CLI installed, check it with `gh attestation verify <file> --owner Chemotion`.
