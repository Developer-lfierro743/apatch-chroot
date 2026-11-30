# APatch Chroot v0.6.0-rc.1 — Native Go CLI preview

**Prerelease for manual testing on rooted arm64 Android.** GitHub's latest
stable release and APatch's stable update channel are not changing.

## What's new

- A compiled `apatch-chroot` command in Termux keeps the existing commands,
  flags, and help. The broker and privileged backend still use Termux Python.
- `login`, `run`, and `desktop` report a dropped connection without a Python
  traceback. The CLI restores the terminal; a normal guest exit returns the
  guest's status. The broker skips stale relays and reports an unavailable core.
- `ports` reads the daemon's response, and flags after `--` go to the guest
  unchanged. The update commands look for stable releases, including the final
  `v0.6.0` once it is released.

## Test status and installation

The Go client, local Unix socket and PTY tests, and the arm64 module ZIP were
verified before publication. Starting the new module and logging in from an
ordinary Termux shell on an Android device are not yet verified. The original
phone-specific reset cause is not confirmed.

For manual testing, download `apatch-chroot.zip` from this release and install
it through APatch Manager. Reboot when ready. From a regular Termux shell
(no `su`), check `apatch-chroot --version`, `apatch-chroot ping`,
`apatch-chroot list`, then `apatch-chroot login ubuntu` (or use your existing
container's name). Report any error rather than reinstalling the container.

The upgrade uses the existing module ID, rootfs location, and saved settings.
You do not need to reinstall, convert, or migrate your Ubuntu container. Do
not remove the container as part of installing or troubleshooting this build.
