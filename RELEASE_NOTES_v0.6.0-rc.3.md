# APatch Linux v0.6.0-rc.3 — ARM64 SMP UML trials

**Manual prerelease.** The stable APatch release and update feed are unchanged.
The module ID remains `apatch_chroot`, and the installed `apatch-chroot` alias
still works. No migration of the chroot store or `~/uml/ubuntu.ext4` is required.

## What changed

- The optional ARM64 SMP kit is picked up in `~/uml-smp`. It uses the matched
  bionic kernel and stub and requires SECCOMP; no quiet one-CPU ptrace fallback.
  The launcher defaults to two guest CPUs on a multi-CPU host. Use `--cpus 1`
  for comparison or `--kit "$HOME/uml"` for the original runtime.
- `uml boot --trial` starts normal Ubuntu on a temporary copy-on-write overlay.
  The backing image is read-only and trial writes disappear when the launcher
  exits. A normal boot without `--trial` still persists changes.
- `--read-only` skips ext4 journal replay and is for recovery. Its default Bash
  runs as PID 1; exiting it is not how to shut down a normal Ubuntu VM.

## Downloads

| Asset | Use it for |
|---|---|
| `apatch-linux.zip` | Flashable APatch module with the RC3 CLI. No UML kernel or guest data is included. |
| `apatch-linux-uml-smp-arm64.zip` | Optional standalone Termux kit: the same RC3 CLI, matched ARM64 kernel and stub, build config, and hashes. No APatch flash needed for UML. |
| `SHA256SUMS` | Verify the two ZIP files before opening them. |

Start from [the RC3 SMP guide](https://github.com/Developer-lfierro743/apatch-chroot/blob/v0.6.0-rc.3/docs/uml-smp.md).
The short version, after staging the optional kit in Termux home:

```sh
~/uml-smp/apatch-linux uml boot --trial --cpus 2
```

Use trusted guest software only in UML SECCOMP mode. The kit does not include
an Ubuntu image, Alpine initramfs, or networking helpers. Keep the original
`~/uml` kit for rollback.

## Verification

The bundled kernel/stub passed the [ARM64 CI boot checks](https://github.com/Developer-lfierro743/linux-um-arm64/actions/runs/47275892877)
at 1, 2 and 4 CPUs. In an isolated ARM64 test as a non-root UID, the RC3 Android
binary booted disposable Ubuntu 24.04.4 LTS with systemd and two CPUs. After
idle, work ran on both CPUs and `systemctl poweroff` stopped the guest. The
launcher removed the overlay, and the backing image's SHA-256 did not change.
Go tests, vet, and module layout checks passed. A flashed upgrade and a full
boot from the Termux app sandbox still need a device trial.

The kit's `KERNEL-SOURCE.txt` identifies the corresponding source and exact CI
build. RC3 names the APatch release; the guest kernel is `7.2.0-rc4-gd59c9ce45857`.

See [the changelog](https://github.com/Developer-lfierro743/apatch-chroot/blob/v0.6.0-rc.3/CHANGELOG.md).
