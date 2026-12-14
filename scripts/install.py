#!/usr/bin/env python3
"""Install a trusted local artifact and register per-user shell PATH by default."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import secrets
import shlex
import stat
import sys
import tempfile
from types import SimpleNamespace
from release import MAX_BINARY, cli_version, read_payload

# Canonical buildinfo.Logo; kept literal so release bundles need no companion.
LOGO = (
    '##                    ##                            \n'
    '##########    ##########                            \n'
    '  ##++++==####@@@@@@##                              \n'
    '    ##++++========##                                \n'
    '      ############                                  \n'
    '          ####                                      \n'
    '          ##########################################\n'
    '          ##++======@@@@@@@@@@@@@@@@@@@@@@@@@@@@==##\n'
    '          ##++++======@@@@@@@@@@@@@@####@@@@======##\n'
    '          ####++++======@@@@@@@@@@@@####==========##\n'
    '            ##++++========@@@@@@========############\n'
    '            ##++++++================####........####\n'
    '            ####++++++============##............##  \n'
    '              ####++++++++======##............####  \n'
    '                ################............####    \n'
    '                  ####....................####      \n'
    '                    ####................####        \n'
    '                        ################            '
)


def ensure_bin_dir(bin_dir):
    """Prepare the private install directory; return (path, notice).

    A missing directory is created private (0700). An existing user-owned
    directory that is group/world writable is tightened to 0700 and the change
    is reported instead of aborting the install: this is the explicit install
    target, and a group/world-writable install directory would make the
    promoted executable replaceable by anyone in those scopes. Non-owned or
    symlinked locations are still refused outright.
    """
    bin_dir = Path(bin_dir).absolute()
    # Reject symlink components rather than follow a redirected install location.
    for component in [bin_dir] + list(bin_dir.parents):
        if component.is_symlink():
            raise ValueError("bin-dir must not contain symlink components")
    bin_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
    info = bin_dir.stat()
    if info.st_uid != os.getuid():
        raise ValueError("bin-dir must be owned by this user: " + str(bin_dir))
    if info.st_mode & 0o022:
        try:
            os.chmod(bin_dir, 0o700)
        except OSError as exc:
            raise ValueError(
                "bin-dir is group/world writable and could not be secured; "
                "run 'chmod 700 " + str(bin_dir) + "' or choose another --bin-dir") from exc
        return bin_dir, "Secured install directory (mode 0700): " + str(bin_dir)
    return bin_dir, None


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
    bin_dir, notice = ensure_bin_dir(bin_dir)
    if notice:
        print(notice, file=sys.stderr)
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


def _profile_directory(path, create=False, config_root=None):
    """Open an absolute owned config directory without redirected components."""
    path = Path(path).absolute()
    fd = os.open('/', os.O_RDONLY | os.O_DIRECTORY)
    private_ancestor = False
    try:
        for index, part in enumerate(path.parts[1:]):
            if part in ('.', '..'):
                raise ValueError('unsafe config directory component')
            try:
                child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            except FileNotFoundError:
                if not create:
                    raise
                os.mkdir(part, 0o700, dir_fd=fd)
                child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            os.close(fd)
            fd = child
            info = os.fstat(fd)
            final = index == len(path.parts) - 2
            current_path = Path(*path.parts[:index + 2])
            inside_home = any(current_path == root or root in current_path.parents
                              for root in (Path.home(), config_root or path))
            if (info.st_uid not in (0, os.getuid())
                    or inside_home and info.st_uid != os.getuid()
                    or info.st_mode & 0o022 and (final or inside_home or not private_ancestor)):
                raise ValueError('unsafe config directory ownership/permissions')
            private_ancestor |= info.st_uid == os.getuid() and not info.st_mode & 0o077
        if os.fstat(fd).st_uid != os.getuid():
            raise ValueError('config directory must belong to this user')
        return fd
    except Exception:
        os.close(fd)
        raise


def register_user_path(bin_dir):
    """Register in this user's startup files, without evaluating their contents."""
    if ':' in str(bin_dir) or any(ord(c) < 32 or ord(c) == 127 for c in str(bin_dir)):
        raise ValueError('PATH directory must not contain colons or control characters')
    home = Path.home()
    shell = Path(os.environ.get('SHELL', '')).name
    if shell == 'bash':
        login = next((home / name for name in ('.bash_profile', '.bash_login', '.profile')
                      if os.path.lexists(home / name)), home / '.bash_profile')
        profiles = (home / '.bashrc', login)
    elif shell == 'zsh':
        configs = Path(os.environ.get('ZDOTDIR') or home)
        if not configs.is_absolute():
            raise ValueError('ZDOTDIR must be absolute')
        profiles = (configs / '.zshrc', configs / '.zprofile')
    elif shell == 'fish':
        configs = Path(os.environ.get('XDG_CONFIG_HOME') or home / '.config')
        if not configs.is_absolute():
            raise ValueError('XDG_CONFIG_HOME must be absolute')
        profiles = (configs / 'fish/conf.d/dockdock-path.fish',)
    else:
        raise ValueError('unsupported shell; configure PATH manually')
    quoted = shlex.quote(str(bin_dir))
    block = ('\n# >>> dockdock PATH >>>\ncase ":${PATH-}:" in\n'
             '  *:' + quoted + ':*) ;;\n'
             '  *) export PATH=' + quoted + '${PATH:+:"$PATH"} ;;\nesac\n'
             '# <<< dockdock PATH <<<\n').encode()
    if shell == 'fish':
        quoted = "'" + str(bin_dir).replace("\\", "\\\\").replace("'", "\\'") + "'"
        block = ('\n# >>> dockdock PATH >>>\nif not contains -- ' + quoted + ' $PATH\n'
                 '    set -gx PATH ' + quoted + ' $PATH\nend\n'
                 '# <<< dockdock PATH <<<\n').encode()
    plans = []
    try:
        # Hold no-follow directory and file descriptors through preflight/write.
        # This is not a transaction against a hostile same-user concurrent writer.
        for path in profiles:
            parent = _profile_directory(path.parent, create=shell == 'fish',
                                        config_root=home if shell == 'bash' else configs)
            plan = SimpleNamespace(path=path, parent=parent, fd=None, data=b'', info=None,
                                   updated=block, stage=None, stage_fd=None)
            plans.append(plan)
            try:
                fd = os.open(path.name, os.O_RDWR | os.O_NOFOLLOW | os.O_NONBLOCK,
                             dir_fd=parent)
            except FileNotFoundError:
                continue
            plan.fd = fd
            info = os.fstat(fd)
            if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid()
                    or info.st_mode & 0o022 or info.st_nlink != 1
                    or info.st_size > 1024 * 1024):
                raise ValueError('unsafe profile ownership/type/mode/size')
            data = os.read(fd, 1024 * 1024 + 1)
            if len(data) > 1024 * 1024 or any(c < 32 and c not in (9, 10) or c == 127 for c in data):
                raise ValueError('unsafe profile size/control bytes')
            begin, end = b'\n# >>> dockdock PATH >>>\n', b'# <<< dockdock PATH <<<\n'
            if b'# >>> dockdock PATH >>>' in data or b'# <<< dockdock PATH <<<' in data:
                if (data.count(begin) != 1 or data.count(end) != 1
                        or data.index(end) < data.index(begin)):
                    raise ValueError('malformed managed PATH block; inspect profile manually')
                start, stop = data.index(begin), data.index(end) + len(end)
                updated = data[:start] + block + data[stop:]
            else:
                updated = data + block
            plan.data, plan.info, plan.updated = data, info, updated
        for plan in plans:
            path, parent, fd = plan.path, plan.parent, plan.fd
            data, info, updated = plan.data, plan.info, plan.updated
            if updated == data:
                continue
            # Write and sync a complete private sibling before touching the target.
            stage = '.dockdock-path-' + secrets.token_hex(16)
            plan.stage_fd = os.open(stage, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                                    0o600, dir_fd=parent)
            plan.stage = stage
            with os.fdopen(os.dup(plan.stage_fd), 'wb') as stream:
                if stream.write(updated) != len(updated):
                    raise OSError('short profile write; original left unchanged')
                stream.flush()
                if info is not None:
                    os.fchmod(stream.fileno(), stat.S_IMODE(info.st_mode))
                os.fsync(stream.fileno())
            if fd is not None:
                current = os.stat(path.name, dir_fd=parent, follow_symlinks=False)
                identity = lambda s: (s.st_dev, s.st_ino, s.st_mode, s.st_uid, s.st_nlink,
                                      s.st_size, s.st_mtime_ns, s.st_ctime_ns)
                if identity(current) != identity(info) or identity(os.fstat(fd)) != identity(info):
                    raise ValueError('profile changed during registration')
                os.replace(stage, path.name, src_dir_fd=parent, dst_dir_fd=parent)
            else:
                # Link promotion refuses any target created since preflight.
                os.link(stage, path.name, src_dir_fd=parent, dst_dir_fd=parent,
                        follow_symlinks=False)
    finally:
        for plan in plans:
            if plan.stage_fd is not None:
                os.close(plan.stage_fd)
            if plan.stage is not None:
                try:
                    os.unlink(plan.stage, dir_fd=plan.parent)
                except FileNotFoundError:
                    pass
            if plan.fd is not None:
                os.close(plan.fd)
            os.close(plan.parent)
    return 'registered for ' + shell


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", required=True, type=Path, help="trusted local .tar.gz/.zip archive or executable")
    parser.add_argument("--bin-dir", type=Path, default=Path.home() / ".local/bin")
    parser.add_argument("--sha256", help="expected hash of supplied archive/binary, from a separately trusted source")
    parser.add_argument("--force", action="store_true", help="explicitly replace an existing regular target")
    parser.add_argument("--no-path", action="store_true", help="do not edit user shell startup files")
    args = parser.parse_args()
    if sys.platform not in ("linux", "darwin"):
        parser.error("use install.ps1 on Windows")
    try:
        target, version = install(args.source, args.bin_dir, args.sha256, args.force)
    except Exception as error:
        parser.exit(1, f"Not installed: {error}\n")
    print(LOGO + f"\n\ndockdock v{version}\n")
    print(f"Install: installed at {target}")
    try:
        status = 'skipped (--no-path)' if args.no_path else register_user_path(target.parent)
    except Exception as error:
        print(f"PATH: not registered: {error}")
        print('Next: binary is installed; configure PATH manually or use ' + shlex.quote(str(target)))
        return 1
    print('PATH: ' + status)
    if args.no_path:
        print('Next: run ' + shlex.quote(str(target)) + ' --version, or configure PATH manually.')
    else:
        print('Next: open a new terminal, then run dockdock --version (this installer cannot change the parent shell).')
    return 0


if __name__ == "__main__":
    sys.exit(main())