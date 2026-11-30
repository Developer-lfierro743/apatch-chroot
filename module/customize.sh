#!/system/bin/sh
# Install app-readable files from the APatch staging directory. The watchdog
# retries after first unlock if Termux is not available while flashing.
MODDIR=${MODPATH:-/data/adb/modules/apatch_chroot}
TERMUX_USR=/data/data/com.termux/files/usr
if ! sh "$MODDIR/install-client.sh" "$MODDIR" "$TERMUX_USR"; then
    echo "apatch-chroot: client install deferred until Termux is available after reboot."
fi
exit 0
