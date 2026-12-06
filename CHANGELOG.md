# Changelog

Highlights per release. Full notes live in the tagged
`RELEASE_NOTES_v*.md` files and on the
[releases page](https://github.com/Developer-lfierro743/apatch-chroot/releases).

## v0.5.7 — proc compat mode (versionCode 22)

- **New `--proc compat`** session flag for `run`/`login`/`exec`/`desktop`.
  `subset=pid` (the hardened default) hides ALL non-process `/proc` entries
  on modern kernels — `/proc/version`, `cpuinfo`, `meminfo`, `uptime`,
  `loadavg`, `stat`, even `/proc/sys` (verified on 5.10.240-android12) —
  which Chromium/Electron apps (VSCode) read at startup. `compat` mounts
  `/proc` with `hidepid=2` first instead: those global files exist, and
  non-root guests still see only their own processes. Trade-off: a root
  guest can see host PIDs. The default stays `hardened`.
- Daemon plumbing: `run`/`exec`/`desktop` forward the mode to
  `mounts.setup_mounts` / `mounts.setup_desktop_mounts` (ladder per mode:
  hardened = subset=pid → hidepid=2 → plain; compat = hidepid=2 → plain).
- 8 new stdlib-unittest tests (`test_proc_modes.py`): ladder selection and
  fallbacks per mode, the desktop ladder, the daemon pass-through
  (exec → setup_mounts kwargs), and CLI flag parsing.

## v0.5.6 — LXQt desktop (versionCode 21)

- `apatch-chroot desktop NAME` reuses Termux:X11 and optionally PulseAudio. The
  guest gets private D-Bus and shared memory without raw Android audio devices.
- Startup checks refuse low-memory launches (768 MiB available by default).
  This is not a hard RAM cap and does not change Android's LMKD.
- Direct `run` and `exec` preserve the requested display and audio environment.
- [Updated docs homepage](https://developer-lfierro743.github.io/apatch-chroot/docs/)
  and [LXQt setup guide](https://developer-lfierro743.github.io/apatch-chroot/docs/desktop.html).
- LXQt and Openbox were smoke-tested with Xvfb. The live Termux:X11 and
  PulseAudio paths on Android are not yet verified for this release.

## v0.5.4 — Modified systemd: journal + first service (versionCode 19)

- **Modified systemd suite** now lives in `systemd/` (component map in its README)
- **journald.py / journalctl**: service logs + lifecycle events merged into a
  queryable journal (`-u -f -n -r -S -U`)
- **RestartSec=** support (pending-restart queue in the supervisor)
- `systemd/examples/hermes-gateway.service` — the Hermes Agent gateway as a real unit
- Help **page 2** (`--help --page 2`); client VERSION unfrozen (was stuck at v0.4.0.8)
- Packaging fix: `systemd/` ships in the zip + deploys at boot

## v0.5.3 — loginctl (versionCode 18)

- `loginctl`: session registry, list/show/terminate/kill, **linger** (services
  survive logout), auto-prune of dead sessions
- Init supervisor registers its login session; honors linger

## v0.5.2 — hotfixes + new README (versionCode 17)

- Test harnesses: fixed stale deploy paths; list-units fallback de-duplicated
- README rewritten (fortress, doors, honest release status)

## v0.5.1 — the init that never was (versionCode 16)

- **Fixed: `--init` never actually worked** — staging ran after `chroot()`, so
  the init supervisor + systemctl shim were never installed; the guest's real
  systemctl answered "Running in chroot, ignoring command"
- Own **Python systemctl replacement** (unit files, dependency order,
  Type/User/Environment/Restart, control socket), sh suite kept as fallback
- 11 new tests

## v0.5.0 — fortress + doors (versionCode 15)

- **Hardening (default ON):** `/proc subset=pid`, read-only `/sys`,
  `/dev/block` + `/dev/socket` masks, ~20 host-dangerous capability drops
  (`--no-harden` / `--keep-sysadmin` escape hatches)
- `--shared-storage` (Android storage at `/mnt/sdcard`)
- Container-owned DNS (Google + Cloudflare, marker-based)
- `ports` — LAN IP + listening sockets (chroot webapps, no forwarding)
- Broker SIGTERM cleanup; orphaned-pid reaping

## v0.5.5 — first test run fixes (versionCode 20)

- **hermes-gateway unit: real paths** — the gateway lives at
  `/root/.local/bin/hermes` (pipx/user install), not the venv layout the
  example assumed; PATH + WorkingDirectory fixed (verified live: the
  supervisor's ENOENT told us exactly where)
- **fork() DeprecationWarning gone** — the session child is forked BEFORE
  the control-socket thread starts (single-threaded fork)
- **`systemctl daemon-reload`** — re-read unit files without restarting
  the init (systemd parity)
- 32/32 tests green
