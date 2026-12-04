---
title: Home
nav_order: 1
layout: home
permalink: /docs/
---

# APatch Linux

Run Linux on Android with either **chroot** (existing APatch containers) or
**User-Mode Linux** (an unprivileged guest with its own kernel). Both backends
use the `apatch-linux` command; `apatch-chroot` stays available for compatibility.

The chroot backend uses the existing **privileged APatch daemon** and
**Termux-uid broker**. UML boots directly from Termux and doesn't use the daemon.

## Start here

- **[Architecture](architecture.md)** — the three-process design and the two Android walls. Read this first.
- **[Safety](safety.md)** — how a container runs without touching the Android host (audio, mounts). Why this tool exists.

## Topics

- **[UML](uml.md)** — boot a pre-existing `~/uml/ubuntu.ext4` disk with its own Linux kernel.
- **[Services](services.md)** — mini-systemd init, the `systemctl` shim, managing services from the host.
- **[Display](display.md)** — GUI apps via Termux:X11 (`--shared-display`).
- **[LXQt desktop](desktop.md)** — run a lean desktop with private D-Bus and a RAM startup check.
- **[Electron apps](electron.md)** — VSCode / Chromium (`--no-sandbox`).
- **[Storage](storage.md)** — install vs convert vs `--move`, and disk-space math.
- **[box64](box64.md)** — optional x86_64 emulation.
- **[Protocol](protocol.md)** — the wire protocol between client, broker, and core.

## Quick reference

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
apatch-linux uml status                 # show detected UML kernel and disk (preview)
apatch-linux uml boot                   # start the existing Ubuntu guest (preview)
```

## Requirements

- Rooted Android (APatch, or Magisk/KernelSU with path tweaks)
- Termux (F-Droid build recommended)
- Python 3.10+ in Termux for the broker and core daemon
- arm64 Android (x86_64 guest software is opt-in via [Box64](box64.md))

The Go CLI is bundled in the module; Go is only needed for source builds.

## Get it

The [latest stable release](https://github.com/Developer-lfierro743/apatch-chroot/releases/latest)
uses the `apatch-chroot` command. To try `apatch-linux`, build the preview
module using the [repository's build instructions](https://github.com/Developer-lfierro743/apatch-chroot#install).
Installing the preview is manual and doesn't change the stable update feed.

> ⚠️ This runs a **root daemon** — read the [safety notes](safety.md) before installing.
