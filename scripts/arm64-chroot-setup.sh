#!/bin/sh
# Make VSCode (and other Electron apps) stable inside an arm64 chroot on
# Android (APatch chroot, proot, etc.). Idempotent — safe to re-run.
#
# What it fixes:
# 1. /proc mounted with subset=pid hides /proc/version and /proc/cpuinfo;
#    Chromium reads both at startup. Remounting a full proc removes the
#    warnings and some renderer flakiness.
# 2. Running as root: Electron's setuid sandbox cannot work, so VSCode
#    demands --no-sandbox plus a separate --user-data-dir.
# 3. chroots have no DRM/GPU: --disable-gpu avoids renderer crashes.
#
# GUI note: point DISPLAY at your X server (Termux:X11 / RenderServer) —
# the CLI and extension management work without any display.
set -eu

# 1. full /proc (idempotent: a second mount would stack, so check first)
if [ ! -e /proc/version ]; then
    mount -t proc proc /proc
    echo "/proc remounted (full) — /proc/version visible"
else
    echo "/proc already full — ok"
fi

# 2+3. wrapper that always passes the chroot-stability flags
WRAPPER=/usr/local/bin/code
REAL=/usr/bin/code
if [ -x "$REAL" ] && [ ! -f "$WRAPPER" ]; then
    printf '%s\n' \
'#!/bin/sh' \
'# VSCode launcher for root-only arm64 chroots (added by arm64-chroot-setup.sh).' \
'exec /usr/bin/code \' \
'    --no-sandbox \' \
'    --user-data-dir=/root/.vscode-data \' \
'    --disable-gpu \' \
'    "$@"' > "$WRAPPER"
    chmod +x "$WRAPPER"
    echo "wrapper installed: $WRAPPER (execs $REAL with chroot flags)"
else
    echo "wrapper already present at $WRAPPER — ok"
fi

echo "done. plain 'code .' now works in this chroot."
