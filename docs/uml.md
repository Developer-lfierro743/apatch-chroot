---
title: User-Mode Linux
nav_order: 11
---

# User-Mode Linux on Android

UML runs an ARM64 Linux kernel as a regular Termux process. It doesn't use
APatch chroot's root daemon, Android `/dev/kvm`, or Android host mounts. A chroot
named `ubuntu` and a UML disk named `ubuntu.ext4` are independent guests.

From an ordinary Termux shell, **not inside a chroot and not under `su`**:

```sh
apatch-linux uml status
apatch-linux uml boot
apatch-linux uml boot --read-only
apatch-linux uml boot --memory 768M --network
```

- `boot` (or `boot ubuntu`) finds the existing `~/uml/ubuntu.ext4`, attaches it
  as `/dev/ubda`, and starts Ubuntu's `/sbin/init`. Use the guest's own login
  and service configuration. Running the command starts the guest; Android
  startup does not. If the disk is absent, the command reports an error.
- Use `--disk /absolute/path.ext4` for another existing raw disk. Normal boots
  are read-write; `--read-only` attaches the disk read-only and uses `/bin/bash`
  for recovery by default. `--init /PATH` overrides the guest init. Don't boot
  the same writable disk from two commands. Shut down a normal boot with
  `sudo poweroff` **inside Ubuntu**, or use your existing UML shutdown
  procedure. Don't close Termux or exit a PID 1 shell as a substitute.
- Alpine is only an explicit diagnostic (`uml boot alpine`) when the chosen
  kit already contains `initramfs-alpine.cpio.gz`. It never attaches the Ubuntu
  disk. Ubuntu does not need that file.
- Defaults: 256 MiB for Alpine and 512 MiB for Ubuntu. `--memory` also accepts
  sizes such as `1G`; startup checks that at least 256 MiB remains available
  on the Android host. This check is not a guarantee against Android LMKD.
- `--network` uses `umnet` and `passt` for opt-in userspace networking; the
  guest may still need network setup. It does not configure Android bridges or
  change host routes. Without the flag, networking helpers aren't started.

## Containers in the Ubuntu guest

Docker, Podman, and LXC installed inside Ubuntu use the UML kernel's features,
not Android's or the chroot backend's. The launcher neither installs nor
configures these engines. A normal boot lets Ubuntu start the services
already enabled on its image. Use `--network` for pulls if the guest is
configured for UML networking.

## Where the files live

APatch Linux looks in `~/uml` by default. Use `--kit DIR` to select another
runtime directory; that does not change the default disk path. Keep the whole
existing directory where it is:

```text
RUN.md                           passt
SHA256SUMS                       stub_exe
initramfs-alpine.cpio.gz           ubuntu-base-24.04.4-base-arm64.tar.gz
linux                            ubuntu.ext4
mconsole.py                      umnet
```

No import, move, or conversion is needed. The installer does not read or copy
UML kit files. `uml status` only inspects them. A read-only boot attaches the
original disk without permitting guest writes; a normal boot lets Ubuntu update
that same disk. The module ZIP is not a backup of the kit or disk.

## Get the runtime if you don't already have a kit

Get `linux` and `stub_exe` from the upstream
[`prebuilt-20260816` release](https://github.com/zalexdev/linux-um-arm64/releases/tag/prebuilt-20260816).
Add `umnet` and `passt` only if you want networking. Verify the upstream
checksums and keep those files in a new Termux-owned directory selected by
`--kit DIR`. The APatch module does not redistribute these binaries or
install them as root. If you already have a working kit, download nothing.
