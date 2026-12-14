#!/usr/bin/env python3
"""Offline release builder; Python 3.9+ standard library only."""
import argparse
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile
import zipfile

TARGETS = [(system, arch) for system in ("linux", "darwin", "windows") for arch in ("amd64", "arm64")]
MAX_BINARY = 128 * 1024 * 1024


def validate_version(value):
    if not re.fullmatch(r"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)", value):
        raise ValueError("version must be a plain major.minor.patch")
    return value


def cli_version(binary, allow_legacy=False):
    result = subprocess.run([str(binary), "--version"], check=True, capture_output=True, text=True, timeout=15)
    prefix = "v?" if allow_legacy else "v"
    match = re.fullmatch(r"dockdock " + prefix + r"([0-9]+\.[0-9]+\.[0-9]+)\r?\n?", result.stdout)
    if not match:
        raise ValueError("staged executable did not identify as dockdock")
    return validate_version(match[1])


def sha256(path):
    with open(path, "rb") as stream:
        digest = hashlib.sha256()
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def archive(binary, destination, windows=False):
    data = Path(binary).read_bytes()
    name = "dockdock.exe" if windows else "dockdock"
    if windows:
        with zipfile.ZipFile(destination, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as output:
            info = zipfile.ZipInfo(name, (1980, 1, 1, 0, 0, 0))
            info.create_system = 3
            info.external_attr = 0o100755 << 16
            info.compress_type = zipfile.ZIP_DEFLATED
            output.writestr(info, data, compresslevel=9)
    else:
        with open(destination, "wb") as raw:
            with gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=0, compresslevel=9) as compressed:
                with tarfile.open(fileobj=compressed, mode="w") as output:
                    info = tarfile.TarInfo(name)
                    info.size, info.mode, info.mtime = len(data), 0o755, 0
                    output.addfile(info, io.BytesIO(data))


def read_payload(source, windows=False, data=None):
    """Never extract paths: accept exactly one root regular binary."""
    source = Path(source)
    name = "dockdock.exe" if windows else "dockdock"
    if source.name.endswith(".zip"):
        with zipfile.ZipFile(io.BytesIO(data) if data is not None else source) as z:
            entries = z.infolist()
            if len(entries) != 1 or entries[0].filename != name or entries[0].is_dir():
                raise ValueError("archive must contain only " + name + " at its root")
            entry = entries[0]
            mode = entry.external_attr >> 16
            if (mode & 0o170000) not in (0, 0o100000) or entry.file_size > MAX_BINARY:
                raise ValueError("invalid binary type or size")
            return z.read(entry)
    if source.name.endswith(".tar.gz"):
        with (tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") if data is not None else tarfile.open(source, "r:gz")) as t:
            entries = t.getmembers()
            if len(entries) != 1 or entries[0].name != name or not entries[0].isreg() or entries[0].size > MAX_BINARY:
                raise ValueError("archive must contain only a regular root " + name)
            with t.extractfile(entries[0]) as stream:
                return stream.read(MAX_BINARY + 1)
    if data is not None:
        if len(data) > MAX_BINARY:
            raise ValueError("binary must be at most 128 MiB")
        return data
    if source.stat().st_size > MAX_BINARY or not source.is_file():
        raise ValueError("binary must be a regular file at most 128 MiB")
    return source.read_bytes()


def checked_binary_sha256(binary, path, windows=False):
    """Bind manifest metadata to the bytes actually stored in the archive."""
    payload_hash = hashlib.sha256(read_payload(path, windows=windows)).hexdigest()
    if payload_hash != sha256(binary):
        raise ValueError("archive payload hash mismatch; release not promoted")
    return payload_hash


SAFE_ASSET = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]*")


def refresh_checksums(directory):
    """Rewrite SHA256SUMS to cover every shipped regular file.

    The online installer verifies install.py/release.py and the archives via
    SHA256SUMS, so a checksum file that omits helpers makes installation fail
    closed. Call this after copying all helpers into the release directory and
    before uploading; SHA256SUMS never lists itself.
    """
    root = Path(directory)
    if not root.is_dir():
        raise ValueError("release output directory is missing")
    names = []
    for item in sorted(root.iterdir()):
        if item.name == "SHA256SUMS":
            continue
        if not item.is_file() or item.is_symlink() or not SAFE_ASSET.fullmatch(item.name):
            raise ValueError("unsafe release asset layout: " + item.name)
        names.append(item.name)
    if not names:
        raise ValueError("no shipped assets to checksum")
    sums = [(name, sha256(root / name)) for name in names]
    (root / "SHA256SUMS").write_text("".join(f"{digest}  {name}\n" for name, digest in sorted(sums)), encoding="ascii")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, default=Path(__file__).resolve().parent.parent)
    parser.add_argument("--out", type=Path, help="new output directory; default SOURCE/dist/vVERSION")
    parser.add_argument("--go", default="go", help="Go executable (no shell interpolation)")
    parser.add_argument("--refresh-checksums", action="store_true",
                        help="rewrite SHA256SUMS for an existing release directory after helpers were copied")
    args = parser.parse_args()
    if args.refresh_checksums:
        out = args.out if args.out is not None else None
        if out is None:
            raise ValueError("--refresh-checksums requires --out pointing at the release directory")
        refresh_checksums(out)
        print(f"Checksums refreshed: {out / 'SHA256SUMS'}")
        return
    source = args.source.resolve()
    text = (source / "internal/buildinfo/version.go").read_text()
    versions = re.findall(r'^const Version = "([^"]+)"$', text, re.M)
    if len(versions) != 1:
        raise ValueError("cannot identify unique actual CLI Version constant")
    version = validate_version(versions[0])
    out = (args.out or source / "dist" / ("v" + version)).resolve()
    if out.exists():
        raise ValueError("output already exists; choose a new --out (no overwrite)")
    out.parent.mkdir(parents=True, exist_ok=True)
    env = dict(os.environ, CGO_ENABLED="0", GOENV="off", GOWORK="off", GOFLAGS="", GOPROXY="off", GOSUMDB="off", GOEXPERIMENT="", GOTOOLCHAIN="local")
    toolchain = subprocess.check_output([args.go, "version"], env=env, text=True).strip()
    def fingerprint():
        # The Python program is embedded into the binary by remote_helper.go.
        # It is a build input, not merely a separately shipped tooling script.
        files = sorted(p for p in source.rglob("*") if p.is_file() and (p.suffix == ".go" or p.name in ("go.mod", "go.sum") or p.relative_to(source).as_posix() == "internal/docker/remote_helper.py") and not any(part in (".git", "bin", "dist", "vendor") for part in p.relative_to(source).parts))
        return {p.relative_to(source).as_posix(): sha256(p) for p in files}
    before = fingerprint()
    with tempfile.TemporaryDirectory(prefix=".dockdock-release-", dir=out.parent) as scratch:
        work = Path(scratch)
        native = work / ("verify.exe" if os.name == "nt" else "verify")
        base = [args.go, "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid=", "-o"]
        native_env = dict(env)
        native_env.pop("GOOS", None)
        native_env.pop("GOARCH", None)
        subprocess.run(base + [str(native), "./cmd/dockdock"], cwd=source, env=native_env, check=True)
        if cli_version(native) != version:
            raise ValueError("actual built CLI version differs from source")
        publish = work / "publish"
        publish.mkdir()
        records = []
        for system, arch in TARGETS:
            binary = work / ("dockdock.exe" if system == "windows" else "dockdock")
            subprocess.run(base + [str(binary), "./cmd/dockdock"], cwd=source, env=dict(env, GOOS=system, GOARCH=arch, GOAMD64="v1", GOARM64="v8.0"), check=True)
            filename = f"dockdock_v{version}_{system}_{arch}" + (".zip" if system == "windows" else ".tar.gz")
            path = publish / filename
            archive(binary, path, system == "windows")
            records.append(dict(file=filename, os=system, arch=arch, sha256=sha256(path), binary_sha256=checked_binary_sha256(binary, path, system == "windows")))
            print(filename, flush=True)
        if fingerprint() != before:
            raise ValueError("source changed during build; artifacts not promoted")
        manifest = dict(product="dockdock", version=version, toolchain=toolchain, cgo_enabled=False, source_files=before, artifacts=records)
        (publish / "manifest.json").write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
        sums = [(item["file"], item["sha256"]) for item in records] + [("manifest.json", sha256(publish / "manifest.json"))]
        (publish / "SHA256SUMS").write_text("".join(f"{digest}  {name}\n" for name, digest in sorted(sums)), encoding="ascii")
        publish.rename(out)
    print(f"Local artifacts: {out}; cross-compilation is not target-OS runtime verification.")


if __name__ == "__main__":
    main()
