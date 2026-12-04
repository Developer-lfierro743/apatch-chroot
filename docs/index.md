---
title: Home
nav_order: 1
layout: home
permalink: /docs/
---

# APatch Chroot

Run Ubuntu, Debian, or Alpine on rooted Android. The stable chroot backend
shares Android's kernel and uses private mounts and an optional service
supervisor. The APatch Linux preview adds a separate way to boot Ubuntu:
**User-Mode Linux (UML)** runs its own kernel from Termux.

For chroot, a **privileged APatch daemon** performs the mounts and a
**Termux-uid broker** relays requests. This keeps privileged syscalls out of
the Termux app and gives it a socket that SELinux lets it reach.

## Start here

- **[Architecture](architecture.md)** — how the chroot daemon, broker, and CLI fit together.
- **[Safety](safety.md)** — how chroot mount and audio isolation protects Android, and what it doesn't isolate.
- **[User-Mode Linux (UML)](uml.md)** — what UML runs, how it differs from chroot, and how to boot your existing Ubuntu disk with the RC2 preview.

## Topics

- **[Services](services.md)** — mini-systemd init, the `systemctl` shim, managing services from the host.
- **[Display](display.md)** — GUI apps via Termux:X11 (`--shared-display`).
- **[LXQt desktop](desktop.md)** — run a lean desktop with private D-Bus and a RAM startup check.
- **[Electron apps](electron.md)** — VSCode / Chromium (`--no-sandbox`).
- **[Storage](storage.md)** — install vs convert vs `--move`, and disk-space math.
- **[box64](box64.md)** — optional x86_64 emulation.
- **[Protocol](protocol.md)** — the wire protocol between client, broker, and core.

## Quick reference

For the chroot backend:

```sh
apatch-chroot info                      # device capabilities
apatch-chroot check-update              # is a newer release out?
apatch-chroot install ubuntu            # pull from Docker Hub
apatch-chroot login ubuntu              # interactive shell
apatch-chroot login ubuntu --init       # + service manager
apatch-chroot service ubuntu start sshd # manage services from host
apatch-chroot convert ubuntu --move     # import from chroot-distro (no copy)
apatch-chroot desktop ubuntu --check    # LXQt preflight (v0.5.6+)
apatch-chroot --help                    # all commands
```

## Requirements

- Rooted Android (APatch, or Magisk/KernelSU with path tweaks)
- Termux (F-Droid build recommended)
- Python 3.10+ in Termux for the broker and core daemon
- arm64 Android (x86_64 guest software is opt-in via [Box64](box64.md))

Go is needed only for source builds. For the separate UML runtime and Ubuntu
disk requirements, see the [UML guide](uml.md).

## Get it

- **Stable chroot:** Flash `apatch-chroot.zip` from the [latest stable release](https://github.com/Developer-lfierro743/apatch-chroot/releases/latest) in APatch → Modules → Install from storage, then reboot.
- **UML preview:** [APatch Linux `v0.6.0-rc.2`](https://github.com/Developer-lfierro743/apatch-chroot/releases/tag/v0.6.0-rc.2) is a manual prerelease, not a stable-channel update.

> ⚠️ This runs a **root daemon** — read the [safety notes](safety.md) before installing.
