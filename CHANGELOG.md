# Changelog

Highlights per release. Full notes live in the tagged
`RELEASE_NOTES_v*.md` files and on the
[releases page](https://github.com/Developer-lfierro743/apatch-chroot/releases).

## v0.6.0-rc.3 — ARM64 SMP UML trials (versionCode 24)

Manual prerelease. The stable APatch updater is unchanged.

- Add the optional ARM64 SMP kernel and matching bionic stub as a separate
  `~/uml-smp` runtime. Start with two CPUs and require SECCOMP instead of
  silently falling back to one CPU; `--cpus` controls the guest CPU count.
  `--kit "$HOME/uml"` selects the original runtime again. Neither option
  copies or migrates the Ubuntu disk.
- `uml boot --trial` boots Ubuntu's normal init with a disposable copy-on-write
  overlay. The backing image stays read-only and trial writes are discarded.
- Skip ext4 journal replay on read-only UML recovery boots. Recovery still uses
  Bash as PID 1 by default; leaving that shell isn't a normal systemd shutdown.

## v0.6.0-rc.2 — APatch Linux with chroot and UML (versionCode 23)

This source preview is not offered by the stable APatch updater. A live
Termux app-domain install and chroot login are not yet verified.

- Rename the module display and primary command to **APatch Linux** /
  `apatch-linux`. The `apatch-chroot` alias, module ID, chroot data, and update
  URLs stay compatible.
- Add `apatch-linux uml status` and Ubuntu-first `apatch-linux uml boot`.
  The normal boot uses the guest's `/sbin/init`, existing services, and its
  own kernel. It finds `~/uml/ubuntu.ext4` automatically or accepts `--disk`.
  Networking is opt-in. The image boots only when requested, not at Android startup.
- Reuse the entire existing `~/uml` kit without migrating or replacing it.
  `uml status` only checks paths, and `--read-only` attaches the Ubuntu disk
  without permitting guest writes.
- Keep all UML components out of the privileged module installer. Ubuntu
  doesn't require Alpine; `uml boot alpine` remains an explicit diagnostic
  for existing kits. The builder refuses to write into `~/uml` or overwrite
  an existing output file. The manual layout checker accepts both native
  client names without installing the archive.

## v0.6.0-rc.1 — Native Go CLI preview (versionCode 22)

This is a manual-download prerelease. It is not offered by the stable APatch
updater, and live login from Termux on a flashed module is still unverified.

- Ship a compiled arm64 Android `apatch-chroot` command in the module. Existing
  commands, session flags, help topics, and container paths stay the same. The
  privileged backend and Termux broker still use Python.
- `login`, `run`, and `desktop` now wait for the session acknowledgement before
  forwarding input. Interrupted connections produce a readable error and a
  nonzero status, with the original terminal settings restored. Normal PTY
  exits retain the guest's exit status.
- Prevent duplicate broker binds, skip disconnected core relays, and return a
  framed error when the core is unavailable. `ports` now reads the daemon's
  reply, and arguments after `--` reach the guest unchanged.
- Upgrade replaces the Termux launcher and broker files, not the Ubuntu rootfs
  or saved container settings. The Android package and socket behavior are
  verified in local tests; live Termux login on a flashed module is pending.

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
