#!/data/data/com.termux/files/usr/bin/bash
# Manual APatch module installation (normally use APatch Manager instead).
# Build as the regular Termux user; only install the prepared module as root.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ZIP="${1:-$HERE/apatch-chroot.zip}"
MODDIR=/data/adb/modules/apatch_chroot
if [ "$(id -u)" -ne 0 ]; then
    echo "error: build with bash build.sh, then run install.sh as root" >&2
    exit 1
fi

# Use the same complete layout as APatch Manager (daemon, broker, watchdog,
# desktop tools, guest init, etc.). Never run a build from the root context.
if ! unzip -tq "$ZIP"; then
    echo "error: build the module ZIP as the regular Termux user first" >&2
    exit 1
fi
if ! unzip -Z1 "$ZIP" | awk '$0 == "client/apatch-chroot" { found=1 } END { exit !found }'; then
    echo "error: this ZIP does not contain the compiled Go client" >&2
    exit 1
fi
mkdir -p "$MODDIR"
unzip -oq "$ZIP" -d "$MODDIR"
MODPATH="$MODDIR" /system/bin/sh "$MODDIR/customize.sh"
echo "installed. After reboot, run: apatch-chroot ping"
