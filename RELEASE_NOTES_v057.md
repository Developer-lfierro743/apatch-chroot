# v0.5.7 — proc compat mode

## New: `--proc compat` (Electron/VSCode-friendly /proc)

The hardened default mounts `/proc` with `subset=pid`, so guests — even root —
can never see host processes. On modern kernels that mount also hides **all**
non-process `/proc` entries: `/proc/version`, `cpuinfo`, `meminfo`, `uptime`,
`loadavg`, `stat`, even `/proc/sys` (verified on kernel
5.10.240-android12). Chromium/Electron apps (VSCode, Chromium itself) read
those files at startup and refuse to run — the classic
`grep: /proc/version: No such file or directory` warning is this exact gap.

`--proc compat` (session flag for `run` / `login` / `exec` / `desktop`)
mounts `/proc` with `hidepid=2` first instead:

| | `hardened` (default, unchanged) | `compat` (opt-in) |
|---|---|---|
| `/proc/version`, `cpuinfo`, `meminfo`, … | hidden | **present** |
| Non-root guest sees other users' processes | no | no |
| Root guest sees host PIDs | never | **yes** (the trade-off) |
| Ladder | subset=pid → hidepid=2 → plain | hidepid=2 → plain |

Run Electron/Chromium apps with compat; keep the default everywhere else.

```
apatch-chroot login ubuntu --proc compat
apatch-chroot run ubuntu --proc compat -- code
apatch-chroot desktop ubuntu --proc compat
```

## Also

- Daemon plumbing: `run`/`exec`/`desktop` forward the mode to the mount
  ladders in `daemon/mounts.py`.
- 9 new stdlib-unittest tests (`test_proc_modes.py`): ladder selection and
  fallbacks per mode, the desktop ladder, the daemon pass-through
  (fork-safe recording), and CLI flag parsing.
- Docs: hardening table + module map updated; help pages show the new flag.

## Notes

- Default behavior is unchanged: containers without `--proc compat` mount
  exactly as v0.5.6 did.
- The running daemon serves the old code until you flash this zip and
  reboot (the normal APatch module flow).
- Early-alpha project: as always, expect churn.
