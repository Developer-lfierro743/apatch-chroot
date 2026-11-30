#!/system/bin/sh
# Shared by flash-time installation and the boot watchdog. Never access the
# rootfs store here. The binary is copied into Termux, not run by the installer.
set -eu
source_dir=$1
prefix=$2
bindir=$prefix/bin
libdir=$prefix/lib/apatch-chroot
[ -d "$bindir" ] && [ -f "$source_dir/client/apatch-chroot" ] && [ -f "$source_dir/daemon/broker.py" ] || exit 1
mkdir -p "$libdir"

sync_file() {
    src=$1 dest=$2 mode=$3
    temp=$(mktemp "${dest}.XXXXXXXX") || return 1
    if ! cp "$src" "$temp" || ! chmod "$mode" "$temp" || ! mv -fT "$temp" "$dest"; then
        rm -f "$temp"
        return 1
    fi
}

# Install dependencies first, then swap the command atomically. chmod/mv on
# a new inode also avoids truncating an old launcher that's still executing.
sync_file "$source_dir/daemon/broker.py" "$libdir/broker.py" 644
for helper in "$source_dir"/scripts/*; do
    [ -f "$helper" ] || continue
    sync_file "$helper" "$bindir/${helper##*/}" 755
done
sync_file "$source_dir/client/apatch-chroot" "$bindir/apatch-chroot" 755
echo "apatch-chroot: client installed at $bindir/apatch-chroot"
