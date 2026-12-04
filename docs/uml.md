---
title: User-Mode Linux (UML)
nav_order: 12
---

# What is User-Mode Linux?

> **Preview:** This guide applies to [APatch Linux `v0.6.0-rc.2`](https://github.com/Developer-lfierro743/apatch-chroot/releases/tag/v0.6.0-rc.2) on ARM64 Android. Install `apatch-linux.zip` manually through APatch Manager if you want to try it. The stable chroot release does not include the UML command.[4]

**UML stands for User-Mode Linux.** Here it's not a diagram format or another
Linux distribution. It's a Linux kernel built to run as a program on a Linux
host.[1] On Android, an ARM64 build of that program runs from Termux. It doesn't
replace Android's kernel and doesn't need `/dev/kvm` or a host kernel module.[2]

## What actually runs?

```text
Android kernel
  Termux → apatch-linux → linux (the UML kernel), with stub_exe
                             ├─ sees ~/uml/ubuntu.ext4 as /dev/ubda
                             └─ starts Ubuntu's /sbin/init → services and login
```

`linux` is the guest kernel. `ubuntu.ext4` is the guest disk: it holds Ubuntu's
files, programs, and settings, not the kernel that boots it. On a normal boot,
Ubuntu's `/sbin/init` starts as **PID 1 inside the guest**. If that image uses
systemd, it's Ubuntu's own systemd, not the chroot's `systemctl` shim or Android's
init. The UML launch itself doesn't talk to the chroot daemon or mount the guest
disk in Android's mount table. Install the APatch module as documented, but run
UML from regular Termux, **not under `su`**.

| | Chroot | User-Mode Linux |
|---|---|---|
| Kernel | Shares Android's kernel. | Boots a separate Linux guest kernel as a host process.[1] |
| Ubuntu files | `/data/apatch-chroot/containers/ubuntu/rootfs` | `~/uml/ubuntu.ext4` by default. |
| Startup | The APatch daemon enters the chroot. `--init` starts the chroot service supervisor. | `apatch-linux uml boot` starts the guest on request, not at Android startup. |

Installing packages in one Ubuntu won't install them in the other. There is no
migration or conversion between the two when you install the preview.[4]

## What is in `~/uml`?

If you already have a working kit, **keep it where it is**. The module ZIP does
not bundle, copy, or replace the runtime or guest disk.[4] It is not a backup.

| File | What it does |
|---|---|
| `linux` | Required executable: the ARM64 UML kernel built for Android.[2] |
| `stub_exe` | Required executable: the helper UML uses to hold guest process memory.[3] |
| `ubuntu.ext4` | The existing raw ext4 disk for your persistent Ubuntu guest. |
| `umnet` and `passt` | Optional helpers for userspace networking; only needed with `--network`.[3] |
| `initramfs-alpine.cpio.gz` | Optional small Alpine filesystem for a diagnostic shell in RAM. Ubuntu doesn't boot from it.[3] |
| `ubuntu-base-24.04.4-base-arm64.tar.gz` | Optional Ubuntu base archive. The launcher doesn't boot the tarball or unpack it over your disk. |
| `RUN.md`, `SHA256SUMS`, `mconsole.py` | Notes, checksums, and an optional local helper. The launcher doesn't execute them. |

No kit yet? Get `linux` and `stub_exe` from the upstream [ARM64 Android UML
release](https://github.com/zalexdev/linux-um-arm64/releases/tag/prebuilt-20260816)
and verify its checksums before running them.[2] Keep both executable in a
Termux-owned directory. You still need an existing ARM64 Ubuntu ext4 image;
the launcher doesn't build or download one for you. Use `--kit DIR` to select
a different runtime directory and `--disk FILE` on `boot` to select a different
existing Ubuntu disk. **`--kit` alone does not change the default disk path.**

## Check, boot, and shut down Ubuntu

Run this first from the normal Termux terminal, **not inside a chroot**:

```sh
apatch-linux uml status
```

It lists the runtime and files it finds. It does not boot anything. If it reports
that `ubuntu.ext4` is missing, the normal Ubuntu boot can't proceed without an
existing image.

### Normal boot: Ubuntu can write to the disk

```sh
apatch-linux uml boot
```

This starts the disk's `/sbin/init` with 512 MiB of guest RAM by default. Use
the guest's configured console login. Changes Ubuntu makes are saved to the
same image. Don't boot the same writable disk from two sessions. To stop it,
run `sudo poweroff` **inside the Ubuntu guest** (or `poweroff` as guest root)
and wait for Termux to return. Don't close Termux to shut down a writable guest.

### Recovery boot: read-only disk

```sh
apatch-linux uml boot --read-only
```

The launcher attaches the disk read-only and starts `/bin/bash` instead of
systemd. Use this to inspect a disk without guest writes. For an Ubuntu image
with systemd installed, shut down from **inside that recovery prompt** with:

```sh
# Recovery Bash is PID 1 inside UML. Do not run these on Android.
test "$$" -eq 1 &&
  mount -t proc proc /proc &&
  mount -t sysfs sysfs /sys &&
  sync && /usr/bin/systemctl --force --force poweroff
```

The `/proc` and `/sys` mounts here are only inside the UML guest; the command
uses `systemctl` without a running systemd manager. Don't `exit` the PID 1 shell
as a substitute for shutdown.

## Networking, RAM, and containers

- **Networking is off by default.** Add `--network` to a boot command to use
  `umnet` and `passt`. These run on the Android side in userspace; APatch Linux
  doesn't set up an Android bridge or change host routes. Ubuntu may still
  need guest-side network setup.[3][4]
- **Memory:** `--memory 768M` or `--memory 1G` overrides guest RAM at boot.
  The startup check reserves some available memory for Android, but Android
  can still stop a guest under memory pressure.
- **Alpine:** `apatch-linux uml boot alpine` is a separate diagnostic if your
  kit has the Alpine initramfs. It doesn't attach `ubuntu.ext4`.
- **Docker, Podman, and LXC** run *inside* Ubuntu if their requirements are
  met. They use the guest kernel's cgroups, namespaces, and filesystems—not
  Android's or the chroot's. The launcher doesn't install those engines or
  guarantee that every configuration works. For example, check PID 1 with
  `cat /proc/1/comm` and cgroup v2 with `stat -fc %T /sys/fs/cgroup` inside the
  normal guest; `cgroup2fs` is the expected filesystem type for cgroup v2.

RC2 booted a disposable Ubuntu 24.04.4 image on ARM64 Android under the non-root
Android shell UID. The smoke test verified systemd, cgroup v2, clean shutdown,
and read-only recovery with identical disk bytes afterward. That is not an
ordinary Termux app-domain test. The preview did not re-test the individual
container engines or opt-in networking.[4]

## Sources

[1] https://docs.kernel.org/virt/uml/user_mode_linux_howto_v2.html — UML HowTo — The Linux Kernel  documentation

[2] https://github.com/zalexdev/linux-um-arm64/releases/tag/prebuilt-20260816 — arm64 UML prebuilt binaries (bionic/Android)

[3] https://github.com/zalexdev/linux-um-arm64/releases/download/prebuilt-20260816/RUN.md — Running the prebuilt arm64 UML kernel

[4] https://github.com/Developer-lfierro743/apatch-chroot/releases/tag/v0.6.0-rc.2 — APatch Linux v0.6.0-rc.2 — Ubuntu-first preview
