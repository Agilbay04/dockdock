# Fixed ephemeral remote helper: server Python 3 stdlib with secrets, POSIX
# dirfd/no-follow/nonblocking/replace/fsync support. Run with -I -S; no install.
# Compare-before-rename is not hostile-same-user atomic CAS. A crash/disconnect
# may leave a unique stage/backup or uncertain publication; never blind-restore.
import base64
import hashlib
import json
import os
import stat
import secrets
import sys

LIMIT = 2 * 1024 * 1024
WIRE_LIMIT = 3 * 1024 * 1024


def identity(s):
    return [s.st_dev, s.st_ino, s.st_mode, s.st_uid, s.st_gid,
            s.st_size, s.st_mtime_ns, s.st_ctime_ns, s.st_nlink]


def parent(path):
    if not path.startswith('/') or any(p in ('', '.', '..') for p in path.split('/')[1:]):
        raise ValueError()
    parts = path.split('/')[1:]
    fd = os.open('/', os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    chain = [[os.fstat(fd).st_dev, os.fstat(fd).st_ino]]
    try:
        for component in parts[:-1]:
            next_fd = os.open(component, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            os.close(fd)
            fd = next_fd
            s = os.fstat(fd)
            chain.append([s.st_dev, s.st_ino])
        return fd, parts[-1], chain
    except BaseException:
        os.close(fd)
        raise


def read_at(fd, name):
    f = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    try:
        before = os.fstat(f)
        if not stat.S_ISREG(before.st_mode) or before.st_size > LIMIT or before.st_nlink != 1:
            raise ValueError()
        chunks = []
        size = 0
        while True:
            chunk = os.read(f, min(65536, LIMIT + 1 - size))
            if not chunk:
                break
            size += len(chunk)
            if size > LIMIT:
                raise ValueError()
            chunks.append(chunk)
        data = b''.join(chunks)
        after = os.fstat(f)
        named = os.stat(name, dir_fd=fd, follow_symlinks=False)
        if identity(before) != identity(after) or identity(after) != identity(named):
            raise ValueError()
        data.decode('utf-8')
        return data, identity(after)
    finally:
        os.close(f)


def snapshot(fd, name, chain):
    data, info = read_at(fd, name)
    version = {'chain': chain, 'file': info, 'digest': hashlib.sha256(data).hexdigest()}
    return data, version


def check_parent(path, name, chain):
    fresh_fd, fresh_name, fresh_chain = parent(path)
    try:
        if fresh_chain != chain or fresh_name != name:
            raise ValueError()
    finally:
        os.close(fresh_fd)


def probe(req):
    # Attach proves metadata only. Hold all opened versions until the ordered
    # set is checked again; no source contents are read or returned.
    directory, paths = req['directory'], req['files']
    if not isinstance(paths, list) or not 1 <= len(paths) <= 16 or len(set(paths)) != len(paths):
        raise ValueError()
    opened = []
    try:
        for path in paths:
            if not path.startswith(directory + '/') or len(path) > 512:
                raise ValueError()
            fd, name, chain = parent(path)
            try:
                # Reject special file types before open, and recheck the actual fd.
                before = os.stat(name, dir_fd=fd, follow_symlinks=False)
                if not stat.S_ISREG(before.st_mode) or before.st_size > LIMIT or before.st_nlink != 1:
                    raise ValueError()
                f = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
            except BaseException:
                os.close(fd)
                raise
            opened.append((path, fd, name, chain, f, identity(before)))
        versions = []
        for path, fd, name, chain, f, before in opened:
            check_parent(path, name, chain)
            if before != identity(os.fstat(f)) or before != identity(os.stat(name, dir_fd=fd, follow_symlinks=False)):
                raise ValueError()
            versions.append({'chain': chain, 'file': before})
        return {'ok': True, 'version': versions}
    finally:
        for _, fd, _, _, f, _ in opened:
            os.close(f)
            os.close(fd)


def remove_owned(fd, name, info):
    if name is None:
        return
    try:
        current = os.stat(name, dir_fd=fd, follow_symlinks=False)
        if [current.st_dev, current.st_ino] == info[:2]:
            os.unlink(name, dir_fd=fd)
    except FileNotFoundError:
        pass


def stage(fd, data, old, prefix):
    name = None
    f = None
    info = None
    try:
        # O_EXCL never overwrites a preexisting stage, backup or symlink.
        for attempt in range(8):
            candidate = prefix + secrets.token_hex(16)
            try:
                f = os.open(candidate, os.O_RDWR | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=fd)
                name = candidate
                info = identity(os.fstat(f))
                break
            except FileExistsError:
                continue
        if f is None:
            raise ValueError()
        offset = 0
        while offset < len(data):
            written = os.write(f, data[offset:])
            if written <= 0:
                raise ValueError()
            offset += written
        # Never silently change owner/group or retain special permission bits.
        if old[3] != os.geteuid() or old[2] & 0o7000:
            raise ValueError()
        now = os.fstat(f)
        if (now.st_uid, now.st_gid) != (old[3], old[4]):
            os.fchown(f, old[3], old[4])
        os.fchmod(f, stat.S_IMODE(old[2]))
        os.fsync(f)
        check, checked = read_at(fd, name)
        if (info is None or check != data or checked != identity(os.fstat(f)) or checked[:2] != info[:2]
                or checked[3:5] != old[3:5] or stat.S_IMODE(checked[2]) != stat.S_IMODE(old[2])):
            raise ValueError()
        return name, checked
    except BaseException:
        if name is not None:
            remove_owned(fd, name, info)
        raise
    finally:
        if f is not None:
            os.close(f)


def save(req, fd, name, chain):
    current, version = snapshot(fd, name, chain)
    if version != req['version']:
        raise ValueError()
    data = base64.b64decode(req['content'], validate=True)
    if len(data) > LIMIT:
        raise ValueError()
    data.decode('utf-8')
    if data == current:
        check_parent(req['path'], name, chain)
        return {'ok': True, 'version': version}
    temp = backup = None
    temp_info = backup_info = None
    publishing = False
    try:
        temp, temp_info = stage(fd, data, version['file'], '.dockdock-stage-')
        backup, backup_info = stage(fd, current, version['file'], '.dockdock-backup-')
        # Reopen the entire path without following any parent symlink, compare
        # the held directory chain, then recheck the old bytes/metadata.
        check_parent(req['path'], name, chain)
        _, latest = snapshot(fd, name, chain)
        if latest != version:
            raise ValueError()
        staged, staged_info = read_at(fd, temp)
        if staged != data or staged_info != temp_info:
            raise ValueError()
        # From this point any exception/disconnect has an uncertain outcome.
        # NEVER restore/delete a target that another writer may now own.
        publishing = True
        os.replace(temp, name, src_dir_fd=fd, dst_dir_fd=fd)
        temp = None
        os.fsync(fd)
        got, updated = snapshot(fd, name, chain)
        if (got != data or updated['file'][:2] != temp_info[:2]
                or updated['file'][2:5] != temp_info[2:5]):
            raise ValueError()
        check_parent(req['path'], name, chain)
        return {'ok': True, 'version': updated}
    except BaseException:
        return {'ok': False, 'status': 'uncertain' if publishing else 'rejected'}
    finally:
        if temp is not None:
            remove_owned(fd, temp, temp_info)
        if not publishing and backup is not None:
            remove_owned(fd, backup, backup_info)


def main():
    if os.name != 'posix' or not hasattr(os, 'O_NOFOLLOW') or not hasattr(os, 'O_DIRECTORY'):
        raise ValueError()
    raw = sys.stdin.buffer.read(WIRE_LIMIT + 1)
    if len(raw) > WIRE_LIMIT:
        raise ValueError()
    req = json.loads(raw)
    if req['op'] == 'probe':
        return probe(req)
    if req['op'] not in ('read', 'save'):
        raise ValueError()
    fd, name, chain = parent(req['path'])
    try:
        if req['op'] == 'save':
            return save(req, fd, name, chain)
        data, version = snapshot(fd, name, chain)
        check_parent(req['path'], name, chain)
        return {'ok': True, 'content': base64.b64encode(data).decode('ascii'), 'version': version}
    finally:
        os.close(fd)


try:
    result = main()
except BaseException:
    result = {'ok': False, 'status': 'rejected'}
sys.stdout.write(json.dumps(result, separators=(',', ':')))