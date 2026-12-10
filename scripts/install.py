#!/usr/bin/env python3
"""Install an explicitly supplied trusted local artifact; no downloads/PATH edits."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import shlex
import stat
import sys
import tempfile
from release import MAX_BINARY, cli_version, read_payload


def install(source, bin_dir, expected=None, force=False):
    source, bin_dir = Path(source), Path(bin_dir).absolute()
    if expected is not None and not re.fullmatch(r"[a-fA-F0-9]{64}", expected):
        raise ValueError("expected SHA256 must be 64 hex characters")
    if not stat.S_ISREG(source.lstat().st_mode):
        raise ValueError("source must be a regular, non-symlink local file")
    # Pin one nonblocking/no-follow descriptor, then bind hash and decoding to
    # the same immutable bounded bytes. Never reopen the supplied pathname.
    limit = MAX_BINARY + 1024 * 1024  # allow bounded archive/container overhead
    fd = os.open(source, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(stream.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_size > limit:
            raise ValueError("source must be a regular artifact at most 129 MiB")
        artifact = stream.read(limit + 1)
    if len(artifact) > limit:
        raise ValueError("artifact exceeds 129 MiB")
    if expected is not None and hashlib.sha256(artifact).hexdigest() != expected.lower():
        raise ValueError("SHA256 mismatch; nothing installed")
    # Reject symlink components rather than follow a redirected install location.
    for component in [bin_dir] + list(bin_dir.parents):
        if component.is_symlink():
            raise ValueError("bin-dir must not contain symlink components")
    bin_dir.mkdir(parents=True, exist_ok=True, mode=0o755)
    if bin_dir.stat().st_uid != os.getuid() or bin_dir.stat().st_mode & 0o022:
        raise ValueError("bin-dir must be owned by this user and not group/world writable")
    target = bin_dir / "dockdock"
    if target.is_symlink() or (target.exists() and not target.is_file()):
        raise ValueError("refusing symlink or non-file target, even with --force")
    if target.exists() and not force:
        raise ValueError("target already exists; inspect it, then explicitly pass --force to replace")
    payload = read_payload(source, data=artifact)
    fd, name = tempfile.mkstemp(prefix=".dockdock-", dir=bin_dir)
    staged = Path(name)
    try:
        with os.fdopen(fd, "wb") as stream:
            stream.write(payload)
            stream.flush()
            os.fsync(stream.fileno())
        staged.chmod(0o755)
        version = cli_version(staged, allow_legacy=True)  # accept published legacy binaries; no Docker needed
        if force:
            os.replace(staged, target)
        else:
            # Atomic no-clobber promotion, including if another install won the race.
            os.link(staged, target)
            staged.unlink()
        return target, version
    finally:
        staged.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", required=True, type=Path, help="trusted local .tar.gz/.zip archive or executable")
    parser.add_argument("--bin-dir", type=Path, default=Path.home() / ".local/bin")
    parser.add_argument("--sha256", help="expected hash of supplied archive/binary, from a separately trusted source")
    parser.add_argument("--force", action="store_true", help="explicitly replace an existing regular target")
    args = parser.parse_args()
    if sys.platform not in ("linux", "darwin"):
        parser.error("use install.ps1 on Windows")
    try:
        target, version = install(args.source, args.bin_dir, args.sha256, args.force)
    except Exception as error:
        parser.exit(1, f"Not installed: {error}\n")
    print(f"Installed dockdock v{version}: {target}")
    print("No Docker install, daemon start, or PATH/profile edits were performed.")
    print("For this shell only, run: export PATH=" + shlex.quote(str(target.parent)) + ':"$PATH"')
    print("Then: dockdock --version  (open a new terminal after any manual persistent PATH change)")


if __name__ == "__main__":
    main()
