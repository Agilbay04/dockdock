"""Local tooling tests. No Docker, network, or user-profile writes."""
import importlib.util
from pathlib import Path
import tempfile
import unittest

SPEC = importlib.util.spec_from_file_location("release", Path(__file__).with_name("release.py"))

class ReleaseTests(unittest.TestCase):
    def test_version_is_strict(self):
        self.assertTrue(SPEC.origin and Path(SPEC.origin).exists(), "release helper is missing")
        mod = importlib.util.module_from_spec(SPEC)
        SPEC.loader.exec_module(mod)
        self.assertEqual(mod.validate_version("1.0.0"), "1.0.0")
        # Source layout must resolve the single shared application version
        # before refusing an existing output directory (no build is invoked).
        import subprocess
        import sys
        with tempfile.TemporaryDirectory(prefix="dockdock-version-source-") as temp:
            root = Path(temp)
            version = root / "internal/buildinfo/version.go"
            version.parent.mkdir(parents=True)
            version.write_text('package buildinfo\n\nconst Version = "1.0.0"\n')
            out = root / "existing-output"
            out.mkdir()
            result = subprocess.run([sys.executable, SPEC.origin, "--source", str(root), "--out", str(out)], capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("output already exists", result.stderr)
        for value in ("../1", "v1.0.0", "1.0.0\n", "01.0.0", "1.0.0/evil"):
            with self.assertRaises(ValueError):
                mod.validate_version(value)

class ArchiveTests(unittest.TestCase):
    def setUp(self):
        self.mod = importlib.util.module_from_spec(SPEC)
        SPEC.loader.exec_module(self.mod)

    def test_deterministic_archives_and_round_trip(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            binary = root / "input"
            binary.write_bytes(b"fixture binary bytes")
            for windows, extension in ((False, ".tar.gz"), (True, ".zip")):
                paths = [root / (name + extension) for name in ("one", "two")]
                for path in paths:
                    self.mod.archive(binary, path, windows)
                    self.assertEqual(self.mod.read_payload(path, windows), binary.read_bytes())
                self.assertEqual(paths[0].read_bytes(), paths[1].read_bytes())

    def test_rejects_traversal_duplicates_and_symlinks(self):
        import tarfile
        import zipfile
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for name in ("../dockdock", "/dockdock", "folder/dockdock", "dockdock/../dockdock", "dockdock\\\\evil"):
                path = root / "bad.zip"
                with zipfile.ZipFile(path, "w") as z:
                    z.writestr(name, b"bad")
                with self.assertRaises(ValueError):
                    self.mod.read_payload(path)
            for kind in ("symlink", "hardlink", "directory", "duplicate"):
                path = root / "bad.tar.gz"
                with tarfile.open(path, "w:gz") as t:
                    info = tarfile.TarInfo("dockdock")
                    if kind == "symlink":
                        info.type, info.linkname = tarfile.SYMTYPE, "../outside"
                    elif kind == "hardlink":
                        info.type, info.linkname = tarfile.LNKTYPE, "../outside"
                    elif kind == "directory":
                        info.type = tarfile.DIRTYPE
                    t.addfile(info)
                    if kind == "duplicate":
                        t.addfile(info)
                with self.assertRaises(ValueError):
                    self.mod.read_payload(path)

class InstallerTests(unittest.TestCase):
    def test_windows_zip_types_are_explicitly_loaded(self):
        # Static coverage for Windows PowerShell 5.1; the hosted ZIP install
        # smoke remains the runtime proof for framework assembly resolution.
        for name in ("install.ps1", "test_install_windows.ps1"):
            with self.subTest(script=name):
                script = Path(__file__).with_name(name).read_text()
                core = "Add-Type -AssemblyName System.IO.Compression\n"
                extensions = "Add-Type -AssemblyName System.IO.Compression.FileSystem"
                self.assertIn(core, script)
                self.assertLess(script.index(core), script.index(extensions))

    def test_windows_atomic_replace_uses_true_dotnet_null(self):
        # Static seam only: hosted Windows smoke exercises actual upgrade calls.
        # Windows PowerShell converts $null to an empty string for this string
        # parameter, which File.Replace rejects as an invalid backup pathname.
        import re
        script = Path(__file__).with_name("install.ps1").read_text()
        calls = re.findall(r"\[IO\.File\]::Replace\(([^\r\n]+)\)", script)
        self.assertEqual(len(calls), 1, "atomic replacement must remain explicit")
        self.assertIn("[System.Management.Automation.Language.NullString]::Value", calls[0])

    def test_windows_metadata_reads_include_hidden_items(self):
        # Static regression only; native Windows smoke proves filesystem behavior.
        import re
        script = Path(__file__).with_name("install.ps1").read_text()
        reads = re.findall(r"\bGet-Item\b[^\r\n;)]*", script)
        self.assertTrue(reads, "installer metadata reads are missing")
        for read in reads:
            with self.subTest(command=read):
                self.assertRegex(read, r"(?i)(?:^|\s)-Force(?:\s|$)")

    def test_checksum_and_execution_use_same_bytes_after_source_replacement(self):
        import hashlib
        import os
        import shutil
        import sys
        from unittest import mock
        scripts = Path(__file__).resolve().parent
        release = importlib.util.module_from_spec(SPEC)
        SPEC.loader.exec_module(release)
        install_spec = importlib.util.spec_from_file_location("installer_under_test", scripts / "install.py")
        installer = importlib.util.module_from_spec(install_spec)
        with mock.patch.dict(sys.modules, {"release": release}):
            install_spec.loader.exec_module(installer)
        for archived in (False, True):
            with self.subTest(archived=archived), tempfile.TemporaryDirectory(prefix="dockdock-source-swap-") as temp:
                root = Path(temp)
                source = root / ("trusted.tar.gz" if archived else "trusted")
                replacement = root / "replacement"
                marker = root / "unchecked-executable-ran"
                hostile = root / "hostile"
                # A harmless owned execution marker proves whether unchecked bytes ran.
                hostile.write_text("#!/bin/sh\nprintf ran > '" + str(marker) + "'\nprintf 'dockdock 1.0.0\\n'\n")
                if archived:
                    release.archive(scripts.parent / "bin/dockdock", source)
                    release.archive(hostile, replacement)
                else:
                    shutil.copyfile(scripts.parent / "bin/dockdock", source)
                    shutil.copyfile(hostile, replacement)
                trusted = source.read_bytes()
                expected = hashlib.sha256(trusted).hexdigest()
                real_sha256 = hashlib.sha256
                swapped = []
                def hash_then_replace(*args, **kwargs):
                    digest = real_sha256(*args, **kwargs)
                    if not swapped:
                        os.replace(replacement, source)
                        swapped.append(True)
                    return digest
                with mock.patch.object(hashlib, "sha256", side_effect=hash_then_replace):
                    target, version = installer.install(source, root / "bin", expected)
                self.assertTrue(swapped, "replacement callback was not exercised")
                self.assertFalse(marker.exists(), "unchecked replacement was executed despite trusted checksum")
                expected_binary = scripts.parent / "bin/dockdock"
                self.assertEqual(target.read_bytes(), expected_binary.read_bytes())
                self.assertEqual(version, "1.0.0")

    def test_source_types_and_sizes_are_rejected_without_blocking(self):
        import os
        import subprocess
        scripts = Path(__file__).resolve().parent
        with tempfile.TemporaryDirectory(prefix="dockdock-source-policy-") as temp:
            root = Path(temp)
            fifo = root / "pipe"
            os.mkfifo(fifo)
            link = root / "link"
            link.symlink_to(scripts.parent / "bin/dockdock")
            oversized = root / "oversized"
            with oversized.open("wb") as stream:
                stream.truncate(129 * 1024 * 1024 + 1)
            for source in (fifo, link, root, oversized):
                with self.subTest(source=source.name):
                    result = subprocess.run([
                        "sh", str(scripts / "install.sh"), "--source", str(source),
                        "--bin-dir", str(root / "bin"),
                    ], capture_output=True, text=True, timeout=5)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertFalse((root / "bin/dockdock").exists())

    def test_group_writable_bin_is_rejected_without_weakening_permissions(self):
        import subprocess
        scripts = Path(__file__).resolve().parent
        with tempfile.TemporaryDirectory(prefix="dockdock-private-bin-") as temp:
            bindir = Path(temp) / "bin"
            bindir.mkdir()
            bindir.chmod(0o775)
            result = subprocess.run([
                "sh", str(scripts / "install.sh"),
                "--source", str(scripts.parent / "bin/dockdock"),
                "--bin-dir", str(bindir),
            ], capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("not group/world writable", result.stderr)
            self.assertEqual(bindir.stat().st_mode & 0o777, 0o775)
            self.assertFalse((bindir / "dockdock").exists())

    def test_archive_install_and_failed_upgrade_preserve_binary(self):
        import os
        import subprocess
        mod = importlib.util.module_from_spec(SPEC)
        SPEC.loader.exec_module(mod)
        scripts = Path(__file__).resolve().parent
        with tempfile.TemporaryDirectory(prefix="dockdock-archive-install-") as temp:
            root = Path(temp)
            artifact = root / "release.tar.gz"
            mod.archive(scripts.parent / "bin/dockdock", artifact)
            command = ["sh", str(scripts / "install.sh"), "--source", str(artifact), "--bin-dir", str(root / "bin")]
            result = subprocess.run(command, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            target = root / "bin/dockdock"
            original = target.read_bytes()
            broken = root / "broken"
            broken.write_bytes(b"not an executable")
            failure = subprocess.run(["sh", str(scripts / "install.sh"), "--source", str(broken), "--bin-dir", str(target.parent), "--force"], capture_output=True)
            self.assertNotEqual(failure.returncode, 0)
            self.assertEqual(target.read_bytes(), original)
            check = subprocess.run([str(target), "--check"], env=dict(os.environ, PATH=str(target.parent)), capture_output=True, text=True)
            self.assertNotEqual(check.returncode, 0)
            self.assertIn("docker", check.stderr.lower())
            target.unlink()
            target.symlink_to(broken)
            self.assertNotEqual(subprocess.run(command + ["--force"], capture_output=True).returncode, 0)
            self.assertEqual(broken.read_bytes(), b"not an executable")

    def test_actual_local_install_refuses_overwrite_and_checks_digest(self):
        import hashlib
        import os
        import subprocess
        scripts = Path(__file__).resolve().parent
        binary = scripts.parent / "bin/dockdock"
        with tempfile.TemporaryDirectory(prefix="dockdock-installer-") as temp:
            bindir = Path(temp) / "bin"
            command = ["sh", str(scripts / "install.sh"), "--source", str(binary), "--bin-dir", str(bindir)]
            result = subprocess.run(command + ["--sha256", "0" * 64], capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse((bindir / "dockdock").exists())
            digest = hashlib.sha256(binary.read_bytes()).hexdigest()
            result = subprocess.run(command + ["--sha256", digest], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            output = subprocess.check_output(["dockdock", "--version"], env=dict(os.environ, PATH=str(bindir)), text=True)
            self.assertEqual(output.strip(), "dockdock 1.0.0")
            self.assertNotEqual(subprocess.run(command, capture_output=True).returncode, 0)
            self.assertEqual(subprocess.run(command + ["--force"], capture_output=True).returncode, 0)
            self.assertFalse(list(bindir.glob(".dockdock-*")))

if __name__ == "__main__":
    unittest.main()
