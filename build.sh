#!/data/data/com.termux/files/usr/bin/bash
# Build a flashable arm64 Android APatch module. Python is still used by the
# broker and privileged core; only the standalone Termux CLI is compiled.
set -euo pipefail

HERE="$(cd -- "$(dirname -- "$0")" && pwd -P)"
if [[ $# -gt 1 || ${1:-apatch-linux.zip} != *.zip ]]; then
    printf 'usage: bash build.sh [NEW_MODULE.zip]\n' >&2
    exit 2
fi
if [[ -n "${APATCH_UML_KIT:-}" ]]; then
    printf 'UML is no longer bundled. Unset APATCH_UML_KIT to build; use ~/uml or apatch-linux uml boot --kit DIR.\n' >&2
    exit 2
fi
OUT="${1:-$HERE/apatch-linux.zip}"
[[ "$OUT" = /* ]] || OUT="$PWD/$OUT"
DESTDIR="$(cd -- "$(dirname -- "$OUT")" && pwd -P)"
OUT="${DESTDIR%/}/${OUT##*/}"
UML_HOME="$(realpath -m -- "${HOME:?set HOME to the build user home}/uml")"
case "$OUT" in
    "$UML_HOME"|"${UML_HOME%/}/"*) printf 'Refusing to write a module ZIP inside the existing UML kit.\n' >&2; exit 1 ;;
esac
if [[ -e "$OUT" || -L "$OUT" ]]; then
    printf 'Output already exists: %s\n' "$OUT" >&2
    exit 1
fi

STAGE="$(mktemp -d)"
ZIP_STAGE=
cleanup() {
    rm -rf -- "$STAGE"
    if [[ -n "$ZIP_STAGE" ]]; then
        rm -rf -- "$ZIP_STAGE"
    fi
}
trap cleanup EXIT

for script in module.prop service.sh customize.sh watchdog.sh install-client.sh; do
    cp "$HERE/module/$script" "$STAGE/"
done

mkdir -p "$STAGE/daemon" "$STAGE/client" "$STAGE/systemd/examples"
version=$(sed -n 's/^version=//p' "$HERE/module/module.prop")
if [[ ! "$version" =~ ^v[0-9]+(\.[0-9]+){2,3}(-rc\.[1-9][0-9]*)?$ ]]; then
    printf 'invalid module version: %s\n' "$version" >&2
    exit 1
fi
# RCs are manual downloads. Don't bundle the manifest for the stable channel.
if [[ "$version" != *-rc.* ]] && [ -f "$HERE/update.json" ]; then
    cp "$HERE/update.json" "$STAGE/"
fi
(
    cd "$HERE"
    GOOS=android GOARCH=arm64 CGO_ENABLED=0 GOTOOLCHAIN=local go build \
        -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$version" \
        -o "$STAGE/client/apatch-linux" ./client
)

cp "$HERE/daemon/"*.py "$HERE/daemon/"*.sh "$HERE/daemon/default-bashrc" "$STAGE/daemon/"
cp "$HERE/systemd/"*.py "$HERE/systemd/README.md" "$STAGE/systemd/"
for f in "$HERE"/systemd/examples/*; do
    [ -f "$f" ] && cp "$f" "$STAGE/systemd/examples/"
done
mkdir -p "$STAGE/scripts"
for f in "$HERE"/scripts/*; do
    [ -f "$f" ] && cp "$f" "$STAGE/scripts/"
done

# Publish atomically without replacing an existing path, even if it was
# created after the initial check. The temporary ZIP is on the same filesystem.
ZIP_STAGE=$(mktemp -d -- "$DESTDIR/.apatch-linux-build.XXXXXXXX")
ARCHIVE="$ZIP_STAGE/module.zip"
(cd "$STAGE" && zip -q -r -X "$ARCHIVE" . -x '*.pyc' '*__pycache__*')
if ! ln -T -- "$ARCHIVE" "$OUT"; then
    printf 'Cannot write a new ZIP at %s; choose an unused path on a filesystem that supports hard links.\n' "$OUT" >&2
    exit 1
fi
printf 'built: %s\n' "$OUT"
