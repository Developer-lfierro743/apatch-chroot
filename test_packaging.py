"""Exercise package path guards and the read-only module layout checker."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
import zipfile

ROOT = Path(__file__).resolve().parent


class PackagingTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix="apl-package-")
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.kit = self.root / "uml"
        self.kit.mkdir()
        self.env = {**os.environ, "HOME": str(self.root)}
        self.env.pop("APATCH_UML_KIT", None)

    def run_script(self, script, *args):
        return subprocess.run(
            ["bash", str(ROOT / script), *map(str, args)], cwd=self.root,
            env=self.env, capture_output=True, text=True, timeout=8,
        )

    def test_builder_does_not_replace_existing_output(self):
        out = self.root / "keep.zip"
        out.write_bytes(b"keep original")
        inode = out.stat().st_ino
        proc = self.run_script("build.sh", out)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("already exists", proc.stderr)
        self.assertEqual(out.stat().st_ino, inode)
        self.assertEqual(out.read_bytes(), b"keep original")

    def test_builder_never_creates_output_in_the_kit(self):
        out = self.kit / "preview.zip"
        proc = self.run_script("build.sh", out)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("inside the existing UML kit", proc.stderr)
        self.assertFalse(out.exists())

    def test_builder_rejects_the_old_bundling_option(self):
        out = self.root / "preview.zip"
        self.env["APATCH_UML_KIT"] = str(self.kit)
        proc = self.run_script("build.sh", out)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("no longer bundled", proc.stderr)
        self.assertFalse(out.exists())

    def make_zip(self, name, client="apatch-linux", *, module="apatch_chroot", elf=True, with_uml=False):
        path = self.root / (name + ".zip")
        with zipfile.ZipFile(path, "w") as archive:
            archive.writestr("module.prop", f"id={module}\n")
            # --check must never execute packaged hooks, even on success.
            for script in ("customize.sh", "install-client.sh", "service.sh", "watchdog.sh"):
                archive.writestr(script, "exit 37\n")
            for script in ("daemon/broker.py", "daemon/daemon.py"):
                archive.writestr(script, "# layout fixture\n")
            archive.writestr("client/" + client, b"\x7fELF" if elf else b"#!/bin/sh\n")
            if with_uml:
                archive.writestr("uml/SHA256SUMS", b"unused\n")
        return path

    def test_checker_accepts_both_supported_compiled_layouts_read_only(self):
        for client in ("apatch-linux", "apatch-chroot"):
            with self.subTest(client=client):
                archive = self.make_zip(client, client=client)
                before = archive.read_bytes()
                proc = self.run_script("install.sh", "--check", archive)
                self.assertEqual(proc.returncode, 0, proc.stderr)
                self.assertIn(f"Module layout OK: {client}", proc.stdout)
                self.assertEqual(archive.read_bytes(), before)
        self.assertEqual({p.name for p in self.root.iterdir()}, {"uml", "apatch-linux.zip", "apatch-chroot.zip"})

    def test_checker_rejects_unsupported_archives(self):
        for archive, message in (
            (self.make_zip("wrong-id", module="other_module"), "unexpected module ID"),
            (self.make_zip("script-client", elf=False), "expected an ELF client"),
            (self.make_zip("embedded-runtime", with_uml=True), "no bundled UML runtime"),
        ):
            with self.subTest(archive=archive.name):
                proc = self.run_script("install.sh", "--check", archive)
                self.assertNotEqual(proc.returncode, 0)
                self.assertIn(message, proc.stderr)
