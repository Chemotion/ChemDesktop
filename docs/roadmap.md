# Roadmap

## Notifications module: waiting for Chemotion ELN support

The Notifications module (`modules/notifications`) is built and tested, but **off by
default** (`DefaultOff` in `modules/notifications/module.go`): it needs two
endpoints that no Chemotion ELN release provides yet. Neither `main` nor the
`chemolocallinkv2` branch of ComPlat/chemotion_ELN has them (checked 2026-12-03).
ELN's existing messages API (`/api/v1/messages`) works only with a browser
login, so a desktop app cannot use it.

**What it does once enabled:** it polls each paired ELN (several ELNs, and several
accounts per ELN) for that user's ELN messages, shows desktop notifications even
with no ELN tab open, keeps a history with unread state in the Notifications tab
and the tray, opens a message's ELN page on click, and asks the user to reconnect
when a token expires.

**To try it now** against a test server, set in `config.json`:

```json
{ "modules": { "notifications": { "enabled": true } } }
```

### What the ELN has to provide

1. **Pairing page** `GET <origin>/services/notifications/pair[?account=<login>]`
   The logged-in user approves ChemDesktop; the ELN issues a read-only token for
   that user's notifications and opens
   `chemotion://notifications/pair?origin=<origin>&token=<token>[&name=<ELN name>][&account=<login>]`.
   ChemDesktop opens this page again (with `?account=`) to reconnect an expired token.

2. **Feed** `GET <origin>/services/api/notifications[?after=<cursor>]`
   with `Authorization: Bearer <token>` and, when ChemDesktop has one, `If-None-Match: <etag>`.
   - `200` with `{"items": [...], "nextCursor": "<cursor>"}` (or a bare array; the
     cursor then defaults to the last item's `id`). Each item:
     `{"id": "<string or number>", "title": "...", "body": "...", "url": "<same-origin link>", "createdAt": "<RFC 3339>"}`.
     Only items after `after` should be returned.
   - `304` when nothing changed (send an `ETag` with `200`).
   - `401`/`403` when the token is revoked or expired: ChemDesktop stops polling
     that ELN and shows **Reconnect**.

### Before turning it on by default

- Agree on the two endpoints above with the ELN maintainers, and land them in an ELN release.
- Test pairing, polling, expiry and reconnect against that release.
- Remove `DefaultOff` from the module (or make it detect ELN support).
