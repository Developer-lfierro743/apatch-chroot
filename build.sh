#!/data/data/com.termux/files/usr/bin/bash
# Build a flashable arm64 Android APatch module. Python is still used by the
# broker and privileged core; only the standalone Termux CLI is compiled.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
OUT="${1:-$HERE/apatch-chroot.zip}"
[[ "$OUT" = /* ]] || OUT="$PWD/$OUT"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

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
        -o "$STAGE/client/apatch-chroot" ./client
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

# Write the archive outside the input tree so a failed build never produces a
# partial installer at the requested path. Keep the ZIP separate from the Git tree.
ARCHIVE=$(mktemp "${OUT}.XXXXXXXX")
trap 'rm -rf "$STAGE"; rm -f "$ARCHIVE"' EXIT
rm -f "$ARCHIVE"
(cd "$STAGE" && zip -q -r -X "$ARCHIVE" . -x '*.pyc' '*__pycache__*')
mv -fT "$ARCHIVE" "$OUT"
echo "built: $OUT"
