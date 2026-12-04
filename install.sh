#!/data/data/com.termux/files/usr/bin/bash
# Manual APatch module installation (normally use APatch Manager instead).
# Build as the regular Termux user; only install a trusted module as root.
set -euo pipefail

usage() {
    printf 'usage: bash install.sh [MODULE.zip] | bash install.sh --check MODULE.zip\n' >&2
    exit 2
}

check_only=0
if [[ ${1:-} == --check ]]; then
    [[ $# -eq 2 && -n $2 ]] || usage
    check_only=1
    shift
fi
[[ $# -le 1 && ${1:-} != --* ]] || usage
HERE="$(cd -- "$(dirname -- "$0")" && pwd -P)"
ZIP="${1:-$HERE/apatch-linux.zip}"
[[ "$ZIP" = /* ]] || ZIP="$PWD/$ZIP"
MODDIR=/data/adb/modules/apatch_chroot
if (( ! check_only && EUID != 0 )); then
    echo 'error: build with bash build.sh, then run install.sh as root' >&2
    exit 1
fi

# Identify the two compiled layouts, not the ZIP's authenticity. Only use
# the manual installer with a trusted archive from this project's builds.
if ! unzip -tq "$ZIP"; then
    echo 'error: invalid module ZIP' >&2
    exit 1
fi
if ! client=$(unzip -Z1 "$ZIP" | awk '
    $0 == "client/apatch-linux" { native++ }
    $0 == "client/apatch-chroot" { legacy++ }
    /^uml\// { bundled = 1 }
    { paths[$0]++ }
    END {
        if (bundled || native + legacy != 1 || paths["module.prop"] != 1 ||
            paths["customize.sh"] != 1 || paths["install-client.sh"] != 1 ||
            paths["service.sh"] != 1 || paths["watchdog.sh"] != 1 ||
            paths["daemon/daemon.py"] != 1 || paths["daemon/broker.py"] != 1) exit 1
        print (native ? "apatch-linux" : "apatch-chroot")
    }'); then
    echo 'error: expected one supported APatch compiled client and no bundled UML runtime' >&2
    exit 1
fi
if ! unzip -p "$ZIP" module.prop | awk '/^id=/ { count++ } $0 == "id=apatch_chroot" { expected++ } END { exit !(count == 1 && expected == 1) }'; then
    echo 'error: unexpected module ID' >&2
    exit 1
fi
if ! unzip -p "$ZIP" "client/$client" | (
    LC_ALL=C IFS= read -r -N 4 magic || exit 1
    cat >/dev/null
    [[ "$magic" == $'\x7fELF' ]]
); then
    echo 'error: expected an ELF client' >&2
    exit 1
fi
if (( check_only )); then
    printf 'Module layout OK: %s\n' "$client"
    exit 0
fi
mkdir -p "$MODDIR"
unzip -oq "$ZIP" -d "$MODDIR"
MODPATH="$MODDIR" /system/bin/sh "$MODDIR/customize.sh"
printf 'installed. After reboot, run: %s ping\n' "$client"
