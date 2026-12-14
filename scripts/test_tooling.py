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

class DisplayVersionTests(unittest.TestCase):
    def setUp(self):
        self.release = importlib.util.module_from_spec(SPEC)
        SPEC.loader.exec_module(self.release)

    def test_release_names_have_single_v_but_manifest_stays_numeric(self):
        import json
        import subprocess
        import sys
        from unittest import mock
        real_run = subprocess.run
        with tempfile.TemporaryDirectory(prefix="dockdock-release-names-") as temp:
            source = Path(temp)
            version = source / "internal/buildinfo/version.go"
            version.parent.mkdir(parents=True)
            version.write_text('package buildinfo\nconst Version = "1.0.0"\nconst DisplayVersion = "v" + Version\n')
            helper = source / "internal/docker/remote_helper.py"
            helper.parent.mkdir(parents=True)
            helper.write_bytes(b"# neutral embedded helper fixture\n")
            def build_fixture(command, **kwargs):
                if command[1] != "build":
                    return real_run(command, **kwargs)
                binary = Path(command[command.index("-o") + 1])
                binary.write_bytes(b"#!/bin/sh\nprintf 'dockdock v1.0.0\\n'\n")
                binary.chmod(0o755)
                return subprocess.CompletedProcess(command, 0)
            with mock.patch.object(sys, "argv", ["release.py", "--source", str(source)]), \
                 mock.patch.object(self.release.subprocess, "check_output", return_value="fixture toolchain\n"), \
                 mock.patch.object(self.release.subprocess, "run", side_effect=build_fixture):
                self.release.main()
            out = source / "dist/v1.0.0"
            manifest = json.loads((out / "manifest.json").read_text())
            expected = {f"dockdock_v1.0.0_{system}_{arch}" + (".zip" if system == "windows" else ".tar.gz")
                        for system in ("linux", "darwin", "windows") for arch in ("amd64", "arm64")}
            self.assertEqual(manifest["version"], "1.0.0")
            self.assertIn("internal/docker/remote_helper.py", manifest["source_files"],
                          "embedded server helper must participate in build fingerprints")
            self.assertEqual(manifest["source_files"]["internal/docker/remote_helper.py"],
                             self.release.sha256(helper))
            self.assertEqual({item["file"] for item in manifest["artifacts"]}, expected)
            self.assertEqual({path.name for path in out.iterdir()}, expected | {"SHA256SUMS", "manifest.json"})
            for item in manifest["artifacts"]:
                self.assertEqual(self.release.sha256(out / item["file"]), item["sha256"])
                self.assertIn(item["file"], (out / "SHA256SUMS").read_text())

    def test_release_probe_requires_single_v_and_strict_numeric_version(self):
        with tempfile.TemporaryDirectory(prefix="dockdock-probe-") as temp:
            binary = Path(temp) / "probe"
            for text in ("dockdock v1.0.0", "dockdock v0.12.34"):
                binary.write_text("#!/bin/sh\nprintf '%s\\n' '" + text + "'\n")
                binary.chmod(0o755)
                self.assertEqual(self.release.cli_version(binary), text.removeprefix("dockdock v"))
            for text in ("dockdock 1.0.0", "dockdock vv1.0.0", "dockdock v01.0.0", "dockdock v1.0.0-extra", "prefix dockdock v1.0.0", "dockdock v1.0.0 suffix", "dockdock v1.0.0\\nextra"):
                with self.subTest(text=text):
                    binary.write_text("#!/bin/sh\nprintf '%b\\n' '" + text + "'\n")
                    with self.assertRaises(ValueError):
                        self.release.cli_version(binary)

class ArtifactConsistencyTests(unittest.TestCase):
    def test_builder_refuses_binary_changed_after_archiving(self):
        assert SPEC is not None and SPEC.loader is not None
        release = importlib.util.module_from_spec(SPEC)
        SPEC.loader.exec_module(release)
        with tempfile.TemporaryDirectory(prefix="dockdock-artifact-consistency-") as temp:
            root = Path(temp)
            binary = root / "dockdock.exe"
            binary.write_bytes(b"original neutral payload")
            archive = root / "payload.zip"
            release.archive(binary, archive, windows=True)
            binary.write_bytes(b"changed after archiving")
            with self.assertRaisesRegex(ValueError, "payload.*mismatch"):
                release.checked_binary_sha256(binary, archive, windows=True)

class BinDirSafetyTests(unittest.TestCase):
    """Install targets must be private. Existing group/world-writable user
    directories are tightened with an explicit notice instead of rejected."""

    def setUp(self):
        spec = importlib.util.spec_from_file_location("install", Path(__file__).with_name("install.py"))
        self.mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.mod)

    def test_existing_world_writable_user_dir_is_secured_with_notice(self):
        import os as _os
        import stat as _stat
        with tempfile.TemporaryDirectory(prefix="ockdock-bindir-") as temp:
            bin_dir = Path(temp) / "bin"
            bin_dir.mkdir(mode=0o777)
            _os.chmod(bin_dir, 0o777)
            path, notice = self.mod.ensure_bin_dir(bin_dir)
            self.assertEqual(path, bin_dir.absolute())
            self.assertIsNotNone(notice)
            self.assertIn(str(bin_dir.absolute()), notice)
            self.assertIn("Secured", notice)
            self.assertEqual(_stat.S_IMODE(bin_dir.stat().st_mode), 0o700)

    def test_private_dir_is_untouched_and_missing_dir_is_created_private(self):
        import os as _os
        import stat as _stat
        with tempfile.TemporaryDirectory(prefix="ockdock-bindir-") as temp:
            existing = Path(temp) / "private"
            existing.mkdir(mode=0o700)
            _os.chmod(existing, 0o700)
            path, notice = self.mod.ensure_bin_dir(existing)
            self.assertIsNone(notice)
            self.assertEqual(_stat.S_IMODE(path.stat().st_mode), 0o700)
            missing = Path(temp) / "new" / "bin"
            old_umask = _os.umask(0o002)  # hostile default-creation mode
            try:
                path, notice = self.mod.ensure_bin_dir(missing)
            finally:
                _os.umask(old_umask)
            self.assertIsNone(notice)
            self.assertEqual(_stat.S_IMODE(path.stat().st_mode), 0o700)

    def test_symlink_components_still_refused(self):
        with tempfile.TemporaryDirectory(prefix="ockdock-bindir-") as temp:
            real = Path(temp) / "real"
            real.mkdir()
            link = Path(temp) / "link"
            link.symlink_to(real, target_is_directory=True)
            with self.assertRaises(ValueError):
                self.mod.ensure_bin_dir(link / "bin")

class ChecksumCoverageTests(unittest.TestCase):
    """The online installer verifies install.py/release.py via SHA256SUMS.
    A release whose checksum file omits shipped helpers fails closed."""

    def setUp(self):
        self.mod = importlib.util.module_from_spec(SPEC)
        SPEC.loader.exec_module(self.mod)

    def test_refresh_checksums_covers_every_shipped_asset(self):
        import hashlib
        import re as _re
        with tempfile.TemporaryDirectory(prefix="dockdock-checksums-") as temp:
            out = Path(temp)
            shipped = ["LICENSE", "SHA256SUMS", "install-online.ps1", "install-online.py",
                       "install.ps1", "install.py", "install.sh", "manifest.json",
                       "release.py", "dockdock_v1.2.1_linux_amd64.tar.gz"]
            for name in shipped:
                if name != "SHA256SUMS":
                    (out / name).write_bytes(("fixture:" + name).encode())
            (out / "SHA256SUMS").write_text("stale checksum line\n", encoding="ascii")
            self.mod.refresh_checksums(out)
            lines = (out / "SHA256SUMS").read_text(encoding="ascii").splitlines()
            seen = {}
            for line in lines:
                match = _re.fullmatch(r"([a-fA-F0-9]{64})  ([A-Za-z0-9][A-Za-z0-9_.-]*)", line)
                self.assertIsNotNone(match, line)
                seen[match.group(2)] = match.group(1).lower()
            expected = sorted(n for n in shipped if n != "SHA256SUMS")
            self.assertEqual(sorted(seen), expected)
            for name, digest in seen.items():
                self.assertEqual(digest, hashlib.sha256((out / name).read_bytes()).hexdigest())
            # The installer's strict name grammar must accept every entry.
            for name in seen:
                self.assertIsNotNone(_re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]*", name))

    def test_refresh_checksums_refuses_unsafe_or_missing_layout(self):
        with tempfile.TemporaryDirectory(prefix="dockdock-checksums-") as temp:
            out = Path(temp)
            (out / "bad name.txt").write_bytes(b"x")
            with self.assertRaises(ValueError):
                self.mod.refresh_checksums(out)
            (out / "bad name.txt").unlink()
            with self.assertRaises(ValueError):
                self.mod.refresh_checksums(out)  # nothing shipped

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
    def test_legacy_and_prefixed_versions_install_but_invalid_output_preserves_target(self):
        import hashlib
        import subprocess
        import sys
        scripts = Path(__file__).resolve().parent
        with tempfile.TemporaryDirectory(prefix="dockdock-version-install-") as temp:
            root = Path(temp)
            binary = root / "fixture"
            artifact = root / "fixture.tar.gz"
            release = importlib.util.module_from_spec(SPEC)
            SPEC.loader.exec_module(release)
            for archived in (False, True):
                bindir = root / ("archive-bin" if archived else "raw-bin")
                target = bindir / "dockdock"
                for text in ("dockdock 1.0.0", "dockdock v1.0.0", "dockdock 0.12.34", "dockdock v0.12.34",
                             "dockdock vv1.0.0", "dockdock v01.0.0", "dockdock 01.0.0", "dockdock v1.0.0-rc.1",
                             "prefix dockdock v1.0.0", "dockdock v1.0.0 suffix", "dockdock V1.0.0", "dockdock v1.0.0\\nextra"):
                    valid = text in ("dockdock 1.0.0", "dockdock v1.0.0", "dockdock 0.12.34", "dockdock v0.12.34")
                    with self.subTest(archived=archived, text=text):
                        binary.write_text("#!/bin/sh\nprintf '%b\\n' '" + text + "'\n")
                        if archived:
                            release.archive(binary, artifact)
                        source = artifact if archived else binary
                        before = target.read_bytes() if target.exists() else None
                        command = [sys.executable, str(scripts / "install.py"), "--no-path", "--source", str(source),
                                   "--bin-dir", str(bindir), "--sha256", hashlib.sha256(source.read_bytes()).hexdigest(), "--force"]
                        result = subprocess.run(command, capture_output=True, text=True, timeout=5)
                        if valid:
                            self.assertEqual(result.returncode, 0, result.stderr)
                            self.assertIn("dockdock v" + text.removeprefix("dockdock ").removeprefix("v"), result.stdout)
                            self.assertEqual(target.read_bytes(), binary.read_bytes())
                        else:
                            self.assertNotEqual(result.returncode, 0)
                            self.assertEqual(target.read_bytes(), before)
                        self.assertFalse(list(bindir.glob(".dockdock-*")))

    def test_windows_version_checks_accept_only_legacy_or_single_v_strict_versions(self):
        # Static grammar parity only; native PowerShell execution is a separate gate.
        import re
        for name, variable in (("install.ps1", "versionOutput"), ("test_install_windows.ps1", "version")):
            script = Path(__file__).with_name(name).read_text()
            match = re.search(r"\$" + variable + r" -c?notmatch '([^']+)'", script)
            self.assertIsNotNone(match, name + " must retain an anchored version check")
            pattern = match[1]
            self.assertTrue(pattern.startswith("^") and pattern.endswith("$"))
            for text in ("dockdock 1.0.0", "dockdock v1.0.0", "dockdock 0.12.34", "dockdock v0.12.34"):
                with self.subTest(script=name, accepted=text):
                    self.assertIsNotNone(re.fullmatch(pattern, text))
            for text in ("dockdock vv1.0.0", "dockdock V1.0.0", "dockdock 01.0.0", "dockdock v01.0.0", "dockdock v1.0.0-rc.1",
                         "prefix dockdock v1.0.0", "dockdock v1.0.0 suffix", "dockdock v1.0.0\nextra", "dockdock ١.0.0"):
                with self.subTest(script=name, rejected=text):
                    self.assertIsNone(re.fullmatch(pattern, text))
            self.assertIn("$" + variable + " -cnotmatch", script, "version matching must be case-sensitive")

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
        # The trusted native fixture is rebuilt by CI and may be any supported
        # release. Capture its identity before the source-replacement callback;
        # a version bump must not weaken or falsely fail this race regression.
        expected_binary = scripts.parent / "bin/dockdock"
        expected_payload = expected_binary.read_bytes()
        expected_version = release.cli_version(expected_binary, allow_legacy=True)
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
                    release.archive(expected_binary, source)
                    release.archive(hostile, replacement)
                else:
                    shutil.copyfile(expected_binary, source)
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
                self.assertEqual(target.read_bytes(), expected_payload)
                self.assertEqual(version, expected_version)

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
                        "sh", str(scripts / "install.sh"), "--no-path", "--source", str(source),
                        "--bin-dir", str(root / "bin"),
                    ], capture_output=True, text=True, timeout=5)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertFalse((root / "bin/dockdock").exists())

    def test_group_writable_bin_is_secured_and_install_proceeds(self):
        import subprocess
        scripts = Path(__file__).resolve().parent
        with tempfile.TemporaryDirectory(prefix="dockdock-private-bin-") as temp:
            bindir = Path(temp) / "bin"
            bindir.mkdir()
            bindir.chmod(0o775)
            result = subprocess.run([
                "sh", str(scripts / "install.sh"), "--no-path",
                "--source", str(scripts.parent / "bin/dockdock"),
                "--bin-dir", str(bindir),
            ], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("Secured install directory", result.stderr)
            self.assertEqual(bindir.stat().st_mode & 0o777, 0o700)
            self.assertTrue((bindir / "dockdock").exists())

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
            command = ["sh", str(scripts / "install.sh"), "--no-path", "--source", str(artifact), "--bin-dir", str(root / "bin")]
            result = subprocess.run(command, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            target = root / "bin/dockdock"
            original = target.read_bytes()
            broken = root / "broken"
            broken.write_bytes(b"not an executable")
            failure = subprocess.run(["sh", str(scripts / "install.sh"), "--no-path", "--source", str(broken), "--bin-dir", str(target.parent), "--force"], capture_output=True)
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
            command = ["sh", str(scripts / "install.sh"), "--no-path", "--source", str(binary), "--bin-dir", str(bindir)]
            result = subprocess.run(command + ["--sha256", "0" * 64], capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse((bindir / "dockdock").exists())
            digest = hashlib.sha256(binary.read_bytes()).hexdigest()
            result = subprocess.run(command + ["--sha256", digest], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            output = subprocess.check_output(["dockdock", "--version"], env=dict(os.environ, PATH=str(bindir)), text=True)
            self.assertRegex(output, r"\Adockdock v?(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\r?\n?\Z")
            self.assertNotEqual(subprocess.run(command, capture_output=True).returncode, 0)
            self.assertEqual(subprocess.run(command + ["--force"], capture_output=True).returncode, 0)
            self.assertFalse(list(bindir.glob(".dockdock-*")))

if __name__ == "__main__":
    unittest.main()