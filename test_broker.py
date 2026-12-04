"""APatch relay, PTY and installer tests; only local sockets and scratch files."""

from contextlib import suppress
import importlib
import json
import os
from pathlib import Path
import pty
import socket
import subprocess
import sys
import tempfile
import threading
import unittest

ROOT = Path(__file__).resolve().parent
sys.path.insert(0, str(ROOT / "daemon"))
broker = importlib.import_module("broker")
commands = importlib.import_module("daemon_cmds")


class BrokerTests(unittest.TestCase):
    def test_second_broker_does_not_acquire_lock(self):
        with tempfile.TemporaryDirectory(prefix="ac-") as d:
            path = d + "/lock"
            with broker._broker_lock(path) as a:
                with broker._broker_lock(path) as b:
                    self.assertTrue(a)
                    self.assertFalse(b)
            with broker._broker_lock(path) as a:
                self.assertTrue(a)

    def test_listener_does_not_replace_active_socket(self):
        with tempfile.TemporaryDirectory(prefix="ac-") as d:
            path = d + "/sock"
            with broker._listen(path):
                inode = os.lstat(path).st_ino
                with self.assertRaises(FileExistsError), broker._listen(path):
                    self.fail("a second listener bound over a live socket")
                self.assertEqual(os.lstat(path).st_ino, inode)

    def test_listener_reclaims_a_dead_socket(self):
        with tempfile.TemporaryDirectory(prefix="ac-") as d:
            path = d + "/sock"
            with socket.socket(socket.AF_UNIX) as stale:
                stale.bind(path)
            with broker._listen(path) as listener, socket.socket(socket.AF_UNIX) as peer:
                peer.connect(path)
                conn, _ = listener.accept()
                conn.close()
            self.assertFalse(os.path.exists(path))

    def test_disconnected_cores_are_skipped(self):
        a, dead = socket.socketpair()
        b, live = socket.socketpair()
        with a, b, live:
            dead.close()
            relay = broker.Broker("unused-cli", "unused-core", wait=0)
            relay.queue.extend((a, b))
            self.assertIs(relay._take_core(), b)
            self.assertEqual(a.fileno(), -1)

    def test_no_core_response_is_framed_and_not_reset(self):
        cli, conn = socket.socketpair()
        with cli, conn:
            cli.settimeout(1)
            cli.sendall(b'{"cmd":"login"}\n')
            broker.Broker("unused-cli", "unused-core", wait=0)._handle_cli(conn)
            with cli.makefile("rb") as f:
                self.assertEqual(f.read(1), b"\x02")
                msg = json.loads(f.readline())
                self.assertFalse(msg["ok"])
                self.assertIn("core not connected", msg["error"])
                self.assertEqual(f.read(), b"")

    def test_half_close_preserves_response_direction(self):
        cli, conn = socket.socketpair()
        core, parked = socket.socketpair()
        with cli, conn, core, parked:
            cli.settimeout(1)
            core.settimeout(1)
            relay = broker.Broker("unused-cli", "unused-core", wait=0)
            relay.queue.append(parked)
            worker = threading.Thread(target=relay._handle_cli, args=(conn,), daemon=True)
            worker.start()
            cli.sendall(b"request\n")
            cli.shutdown(socket.SHUT_WR)
            with core.makefile("rb") as f:
                self.assertEqual(f.read(), b"request\n")
            core.sendall(b"final frame\n")
            core.shutdown(socket.SHUT_WR)
            with cli.makefile("rb") as f:
                self.assertEqual(f.read(), b"final frame\n")
            worker.join(1)
            self.assertFalse(worker.is_alive())


class SessionRelayTests(unittest.TestCase):
    def test_pty_eio_before_child_exit_still_reports_exit(self):
        master, slave = pty.openpty()
        try:
            # A non-privileged local child closes its PTY before exiting, so
            # EOF/EIO arrives while waitpid(WNOHANG) can still return 0.
            pid = os.posix_spawn(
                "/bin/sh",
                ["sh", "-c", "printf 'hello\\n'; exec 0<&- 1>&- 2>&-; sleep 0.15; exit 37"],
                os.environ,
                file_actions=[(os.POSIX_SPAWN_DUP2, slave, fd) for fd in (0, 1, 2)]
                + [(os.POSIX_SPAWN_CLOSE, slave)],
            )
        finally:
            os.close(slave)
        try:
            client, relay = socket.socketpair()
            with client, relay:
                data, ctl = [], []
                commands._relay_pty(relay, master, pid, data.append, ctl.append)
                self.assertEqual(b"".join(data), b"hello\r\n")
                self.assertEqual(ctl, [{"ok": True, "data": {"exit": 37}}])
        finally:
            os.close(master)
            with suppress(ChildProcessError):
                os.waitpid(pid, 0)


class InstallerTests(unittest.TestCase):
    def test_supports_upgrade_without_touching_container_data(self):
        with tempfile.TemporaryDirectory(prefix="ac-") as d:
            root = Path(d)
            source, prefix = root / "module", root / "prefix"
            for p in (source / "client", source / "daemon", source / "scripts", prefix / "bin"):
                p.mkdir(parents=True)
            runtime = prefix / "bin" / "apatch-chroot"
            runtime.write_bytes(b"old launcher")
            native = b'#!/bin/sh\nprintf "%s\\n" "$@"\n'
            (source / "client" / "apatch-linux").write_bytes(native)
            (source / "daemon" / "broker.py").write_bytes(b"# broker fixture\n")
            (source / "scripts" / "setup-desktop.sh").write_bytes(b"#!/bin/sh\n")
            rootfs = root / "ubuntu"
            rootfs.mkdir()
            marker = rootfs / "marker"
            marker.write_bytes(b"existing chroot Ubuntu data")
            home = root / "home"
            kit = home / "uml"
            kit.mkdir(parents=True)
            assets = {"linux", "stub_exe", "umnet", "passt", "SHA256SUMS"}
            personal = {"initramfs-alpine.cpio.gz", "ubuntu.ext4", "ubuntu-base-24.04.4-base-arm64.tar.gz", "RUN.md", "mconsole.py"}
            for name in assets | personal:
                (kit / name).write_bytes(f"personal file: {name}".encode())

            def kit_snapshot():
                return {p.name: (p.stat().st_ino, p.stat().st_mtime_ns, p.read_bytes()) for p in kit.iterdir()}

            original_kit = kit_snapshot()
            # Ignore even an incomplete runtime tree left by an older preview.
            (source / "uml").mkdir()
            (source / "uml" / "linux").write_text("unused")
            # Replacing the alias leaves an open old launcher readable and a
            # v0.5.x rollback can overwrite the alias without hurting the ELF.
            with runtime.open("rb") as old:
                p = subprocess.run(
                    ["sh", str(ROOT / "module" / "install-client.sh"), str(source), str(prefix)],
                    check=True, capture_output=True, timeout=3, env={**os.environ, "HOME": str(home)},
                )
                self.assertIn(b"apatch-linux: client installed", p.stdout)
                self.assertEqual(old.read(), b"old launcher")
            primary = prefix / "bin" / "apatch-linux"
            self.assertEqual(primary.read_bytes(), native)
            self.assertEqual(primary.stat().st_mode & 0o777, 0o755)
            alias = subprocess.run(["sh", str(runtime), "login", "ubuntu"], check=True, capture_output=True, timeout=3)
            self.assertEqual(alias.stdout, b"login\nubuntu\n")
            runtime.write_bytes(b"rollback launcher")
            self.assertEqual(primary.read_bytes(), native)
            self.assertEqual((prefix / "lib/apatch-chroot/broker.py").read_bytes(), b"# broker fixture\n")
            self.assertTrue(os.access(prefix / "bin/setup-desktop.sh", os.X_OK))
            self.assertFalse((prefix / "lib/apatch-linux").exists())
            self.assertEqual(marker.read_bytes(), b"existing chroot Ubuntu data")
            self.assertEqual(kit_snapshot(), original_kit)
