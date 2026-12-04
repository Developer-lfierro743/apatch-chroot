#!/system/bin/sh
# Shared by flash-time installation and the boot watchdog. Never access the
# chroot store or Termux home. UML runtime setup stays with the Termux user.
set -eu
source_dir=$1
prefix=$2
bindir=$prefix/bin
libdir=$prefix/lib/apatch-chroot
[ -d "$bindir" ] && [ -f "$source_dir/client/apatch-linux" ] && [ -f "$source_dir/daemon/broker.py" ] || exit 1

sync_file() (
    src=$1 dest=$2 mode=$3
    temp=$(mktemp "${dest}.XXXXXXXX") || exit 1
    trap 'rm -f "$temp"' EXIT
    cp "$src" "$temp" && chmod "$mode" "$temp" && mv -fT "$temp" "$dest"
)

legacy_alias() (
    dest=$bindir/apatch-chroot
    temp=$(mktemp "${dest}.XXXXXXXX") || exit 1
    trap 'rm -f "$temp"' EXIT
    # A standalone launcher, not a symlink: an old module installer can
    # overwrite its old path without truncating the new apatch-linux binary.
    printf '%s\n' '#!/system/bin/sh' 'exec "${0%/*}/apatch-linux" "$@"' > "$temp" &&
        chmod 755 "$temp" && mv -fT "$temp" "$dest"
)

mkdir -p "$libdir"
sync_file "$source_dir/daemon/broker.py" "$libdir/broker.py" 644
for helper in "$source_dir"/scripts/*; do
    [ -f "$helper" ] || continue
    sync_file "$helper" "$bindir/${helper##*/}" 755
done
sync_file "$source_dir/client/apatch-linux" "$bindir/apatch-linux" 755
legacy_alias
echo "apatch-linux: client installed at $bindir/apatch-linux (apatch-chroot alias retained)"
