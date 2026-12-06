"""Unit tests for the proc_mode ladders (v0.5.7).

Covers:
- setup_mounts hardened: subset=pid first; hidepid=2 on failure; plain last.
- setup_mounts compat: NEVER subset=pid; hidepid=2 first; plain fallback.
- setup_desktop_mounts: same ladder selection (hardened vs compat).
- exec_container passes "proc" through to setup_mounts (fork-safe recording).
- parse_session_flags accepts/ignores --proc correctly.

stdlib unittest only, matching the repo's test style. These tests never
touch a real container: mounts are recorded via a fake, and the rootfs
safety assertion is patched to accept a temp directory.
"""

import importlib.util
import json
import os
import socket
import sys
import tempfile
import unittest
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
DAEMON = os.path.join(HERE, "daemon")
CLIENT = os.path.join(HERE, "client")
for p in (DAEMON, CLIENT):
    if p not in sys.path:
        sys.path.insert(0, p)

import mounts  # noqa: E402
import daemon_cmds as commands  # noqa: E402


def _load_client():
    """Import client/apatch-chroot.py (filename has a dash) as a module."""
    path = os.path.join(CLIENT, "apatch-chroot.py")
    spec = importlib.util.spec_from_file_location("apatch_chroot_client", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


client = _load_client()


class ProcLadderTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="apatch-proc-test-")
        # setup_mounts refuses rootfs outside CONTAINERS_DIR; patch the guard
        # so the ladder can run against a temp tree. Only dirs the ladder
        # itself needs are created lazily by the fake mount recorder.
        patchers = [
            mock.patch.object(mounts, "_assert_safe_rootfs"),
            mock.patch.object(mounts, "_remount_suid_exec"),  # no rootfs bind
        ]
        for p in patchers:
            p.start()
            self.addCleanup(p.stop)
        self.calls = []

        def fake_mount(src, dst, fstype, flags, opts=""):
            os.makedirs(dst, exist_ok=True)
            self.calls.append((src, fstype, opts))

        m = mock.patch.object(mounts, "mount", side_effect=fake_mount)
        m.start()
        self.addCleanup(m.stop)

    def proc_calls(self):
        return [(o,) for (s, f, o) in self.calls if f == "proc"]

    def test_hardened_tries_subset_pid_first(self):
        rootfs = os.path.join(self.tmp, "a")
        mounts.setup_mounts(rootfs)
        self.assertEqual(self.proc_calls()[0], ("subset=pid",))

    def test_hardened_falls_back_to_hidepid(self):
        def fail_subset(src, dst, fstype, flags, opts=""):
            if fstype == "proc" and "subset=pid" in opts:
                raise OSError("no subset on this kernel")
            os.makedirs(dst, exist_ok=True)
            self.calls.append((src, fstype, opts))

        with mock.patch.object(mounts, "mount", side_effect=fail_subset):
            mounts.setup_mounts(os.path.join(self.tmp, "b"))
        procs = self.proc_calls()
        self.assertEqual(procs[0], ("hidepid=2",))

    def test_compat_never_uses_subset_pid(self):
        mounts.setup_mounts(os.path.join(self.tmp, "c"), proc_mode="compat")
        for opts in self.proc_calls():
            self.assertNotIn("subset=pid", opts[0])
        self.assertEqual(self.proc_calls()[0], ("hidepid=2",))

    def test_compat_falls_back_to_plain_proc(self):
        def fail_hidepid(src, dst, fstype, flags, opts=""):
            if fstype == "proc" and "hidepid" in opts:
                raise OSError("hidepid unsupported")
            os.makedirs(dst, exist_ok=True)
            self.calls.append((src, fstype, opts))

        with mock.patch.object(mounts, "mount", side_effect=fail_hidepid):
            mounts.setup_mounts(os.path.join(self.tmp, "d"), proc_mode="compat")
        self.assertEqual(self.proc_calls(), [("",)])

    def test_desktop_ladder_hardened_vs_compat(self):
        # Desktop needs a verified-private namespace and a real (temp) rootfs.
        rootfs = os.path.join(self.tmp, "desk")
        os.makedirs(rootfs)
        patchers = [
            mock.patch.object(mounts, "_root_is_private", return_value=True),
            mock.patch.object(mounts, "_assert_safe_rootfs"),
        ]
        for p in patchers:
            p.start()
            self.addCleanup(p.stop)

        def run(mode):
            self.calls.clear()

            def fake_mount(src, dst, fstype, flags, opts=""):
                os.makedirs(dst, exist_ok=True)
                self.calls.append((src, fstype, opts))

            # The X11 socket bind at the end always fails here (no termux-x11
            # socket on the test host) — the proc mount happens before it, so
            # the recorded ladder is still complete.
            with mock.patch.object(mounts, "mount", side_effect=fake_mount):
                try:
                    mounts.setup_desktop_mounts(rootfs, proc_mode=mode)
                except OSError:
                    pass
            return [o for (s, f, o) in self.calls if f == "proc"]

        self.assertEqual(run("hardened")[0], "subset=pid")
        self.assertEqual(run("compat")[0], "hidepid=2")


class ExecPassThroughTest(unittest.TestCase):
    def test_exec_forwards_proc_mode_to_setup_mounts(self):
        """exec with proc=compat must call setup_mounts(proc_mode='compat').

        setup_mounts runs in the forked child, so a mock's call record dies
        with the child. We record the kwargs to a file instead — writes done
        before exec survive and are visible to the parent.
        """
        tmp = tempfile.mkdtemp(prefix="apatch-exec-test-")
        record = os.path.join(tmp, "proc_mode.json")
        rootfs = os.path.join(tmp, "rootfs")  # isdir patched True anyway

        def fake_setup_mounts(*args, **kwargs):
            with open(record, "w") as f:
                json.dump({"kwargs": kwargs, "args": args}, f)
            raise OSError("stop before further mounts (recorded)")

        patchers = [
            mock.patch.object(mounts, "enter_private_mount_ns"),
            mock.patch.object(mounts, "setup_mounts", side_effect=fake_setup_mounts),
            mock.patch.object(commands.os.path, "isdir", return_value=True),
            mock.patch.object(commands.os, "chroot"),
            mock.patch.object(commands, "ensure_resolv_conf"),
        ]
        for p in patchers:
            p.start()
            self.addCleanup(p.stop)

        parent, child_sock = socket.socketpair()
        try:
            result = commands.exec_container(
                {"name": "fake", "command": ["/bin/true"], "proc": "compat"},
                child_sock,
            )
        finally:
            parent.close()
            child_sock.close()
        self.assertTrue(os.path.exists(record), f"child never recorded: {result}")
        with open(record) as f:
            data = json.load(f)
        self.assertEqual(data["kwargs"].get("proc_mode"), "compat")


class ParseFlagsTest(unittest.TestCase):
    def test_proc_defaults_to_hardened(self):
        opts, cmd = client.parse_session_flags(["ubuntu", "--", "ls"])
        self.assertEqual(opts["proc"], "hardened")
        self.assertEqual(cmd, ["ubuntu", "--", "ls"])

    def test_proc_compat_consumes_value(self):
        opts, cmd = client.parse_session_flags(["--proc", "compat", "ubuntu", "ls"])
        self.assertEqual(opts["proc"], "compat")
        self.assertEqual(cmd, ["ubuntu", "ls"])

    def test_proc_invalid_value_ignored(self):
        opts, cmd = client.parse_session_flags(["--proc", "yolo", "ubuntu"])
        self.assertEqual(opts["proc"], "hardened")
        # The bogus value is NOT swallowed: it becomes part of the command.
        self.assertIn("yolo", cmd)


if __name__ == "__main__":
    unittest.main(verbosity=2)
