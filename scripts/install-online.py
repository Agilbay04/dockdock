#!/usr/bin/env python3
"""Per-user online installer for Linux/macOS. Python 3.9+ (stdlib only).

Download this file, review it, then run it. No sudo, shell pipe, Docker or
global startup-file edits. User PATH registration is enabled by default. Release checksums are same-origin integrity, not signatures.
"""
import argparse
import ast
import hashlib
import json
from pathlib import Path
import platform
import re
import shlex
import subprocess
import sys
import tempfile
import urllib.parse
import urllib.request

REPO = 'Agilbay04/dockdock'
API = 'https://api.github.com/repos/' + REPO + '/releases/'
BASE = 'https://github.com/' + REPO + '/releases/download/'
SMALL = 2 * 1024 * 1024
ARTIFACT = 129 * 1024 * 1024


def trusted_url(url):
    parsed = urllib.parse.urlsplit(url)
    if (parsed.scheme != 'https' or parsed.username or parsed.password
            or parsed.port not in (None, 443) or parsed.fragment):
        raise ValueError('untrusted download URL')
    allowed = ((parsed.hostname == 'api.github.com' and url.startswith(API))
               or (parsed.hostname == 'github.com' and url.startswith(BASE))
               or (parsed.hostname == 'release-assets.githubusercontent.com'
                   and parsed.path.startswith('/github-production-release-asset/')))
    if not allowed:
        raise ValueError('untrusted download host/path')
    return url


class SafeRedirect(urllib.request.HTTPRedirectHandler):
    max_redirections = 5

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        trusted_url(newurl)
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def decode_json(data):
    def unique(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError('duplicate JSON field')
            result[key] = value
        return result
    return json.loads(data, object_pairs_hook=unique)


def download(url, limit):
    trusted_url(url)
    accept = 'application/json' if url.startswith(API) else 'application/octet-stream'
    request = urllib.request.Request(url, headers={'User-Agent': 'dockdock-installer',
                                                  'Accept': accept})
    # Do not read credentials from netrc or attach authorization headers.
    opener = urllib.request.build_opener(SafeRedirect())
    with opener.open(request, timeout=30) as response:
        if response.status != 200:
            raise ValueError('download HTTP failure')
        length = response.headers.get('Content-Length')
        if length is not None and (not length.isdecimal() or int(length) > limit):
            raise ValueError('download exceeds size limit')
        data = response.read(limit + 1)
    if len(data) > limit:
        raise ValueError('download exceeds size limit')
    return data


def bootstrap(version=None, bin_dir=None, force=False, system=None,
              architecture=None, fetch=download, no_path=False):
    system = system or sys.platform
    architecture = architecture or {'x86_64': 'amd64', 'aarch64': 'arm64',
                                    'arm64': 'arm64'}.get(platform.machine().lower())
    if system not in ('linux', 'darwin') or architecture not in ('amd64', 'arm64'):
        raise ValueError('supported platforms: Linux/macOS amd64/arm64')
    if version is not None and not re.fullmatch(r'v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)', version):
        raise ValueError('version must be exactly vX.Y.Z')
    metadata = decode_json(fetch(API + ('tags/' + version if version else 'latest'), SMALL))
    tag = metadata['tag_name']
    if (not re.fullmatch(r'v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)', tag)
            or (version is not None and tag != version)
            or metadata['draft'] is not False or metadata['prerelease'] is not False):
        raise ValueError('release tag/status mismatch')
    assets = {}
    for asset in metadata['assets']:
        name = asset['name']
        if (not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.-]*', name) or name in assets
                or asset['browser_download_url'] != BASE + tag + '/' + name
                or type(asset['size']) is not int or not 0 < asset['size'] <= ARTIFACT):
            raise ValueError('invalid/duplicate/unpinned release asset')
        assets[name] = asset['browser_download_url']
    for required in ('SHA256SUMS', 'manifest.json', 'install.py', 'release.py'):
        if required not in assets:
            raise ValueError('missing required release asset: ' + required)
    sums = {}
    for line in fetch(assets['SHA256SUMS'], SMALL).decode('ascii').splitlines():
        match = re.fullmatch(r'([a-fA-F0-9]{64})  ([A-Za-z0-9][A-Za-z0-9_.-]*)', line)
        if not match or match[2] in sums:
            raise ValueError('malformed/duplicate checksum entry')
        sums[match[2]] = match[1].lower()
    for required in ('manifest.json', 'install.py', 'release.py'):
        if required not in sums:
            raise ValueError('missing checksum for required release asset: ' + required)
    def verified(name, limit=SMALL):
        if name not in assets:
            raise ValueError('missing required release asset: ' + name)
        if name not in sums:
            raise ValueError('missing checksum for required release asset: ' + name)
        data = fetch(assets[name], limit)
        if hashlib.sha256(data).hexdigest() != sums[name]:
            raise ValueError('SHA256 mismatch: ' + name)
        return data
    manifest = decode_json(verified('manifest.json'))
    if manifest['product'] != 'dockdock' or manifest['version'] != tag[1:]:
        raise ValueError('manifest product/version mismatch')
    records = [a for a in manifest['artifacts'] if a['os'] == system and a['arch'] == architecture]
    if len(records) != 1:
        raise ValueError('manifest must select exactly one OS/CPU artifact')
    record = records[0]
    name = record['file']
    suffix = '_' + system + '_' + architecture + '.tar.gz'
    if name not in assets:
        raise ValueError('missing required release asset: ' + name)
    if name not in sums:
        raise ValueError('missing checksum for required release asset: ' + name)
    if (name not in ('dockdock_' + tag + suffix, 'dockdock_' + tag[1:] + suffix)
            or record['sha256'] != sums[name]):
        raise ValueError('manifest archive name/hash mismatch')
    with tempfile.TemporaryDirectory(prefix='dockdock-online-') as directory:
        work = Path(directory)
        for helper in ('install.py', 'release.py'):
            (work / helper).write_bytes(verified(helper))
        (work / name).write_bytes(verified(name, ARTIFACT))
        target = Path(bin_dir or Path.home() / '.local/bin').absolute() / 'dockdock'
        argv = [sys.executable, '-I', str(work / 'install.py'), '--source', str(work / name),
                '--bin-dir', str(target.parent), '--sha256', sums[name]]
        # -I removes script directory from sys.path; add only the private helper
        # directory inside an isolated interpreter, after both helpers verify.
        argv = [sys.executable, '-I', '-c',
                'import runpy,sys; sys.argv.pop(0); sys.path.insert(0,sys.argv.pop(0)); runpy.run_path(sys.argv[0],run_name="__main__")',
                str(work), str(work / 'install.py')] + argv[3:]
        if force:
            argv.append('--force')
        # Inspect only checksum-verified Python syntax; do not execute a helper
        # to discover flags or pass new options to pinned pre-PATH releases.
        tree = ast.parse((work / 'install.py').read_bytes())
        supports_path = any(isinstance(node, ast.Call)
                            and isinstance(node.func, ast.Attribute)
                            and node.func.attr == 'add_argument'
                            and any(isinstance(arg, ast.Constant) and arg.value == '--no-path'
                                    for arg in node.args)
                            for node in ast.walk(tree))
        if no_path and supports_path:
            argv.append('--no-path')
        subprocess.run(argv, check=True, timeout=60)
        if not supports_path:
            print('PATH: not registered (legacy release helper); configure it manually.')
            print('Next: use ' + shlex.quote(str(target)) + ' --version; new releases support automatic PATH.')
        return target


def welcome(target, emit=print):
    """Trusted static welcome; never reopen the promoted executable for branding.

    Fixed bounded output also works for legacy binaries without --about.
    """
    try:
        emit('Welcome to dockdock. Installation verified; Docker is configured separately.')
    except Exception:
        pass


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--version', help='pin an exact release: vX.Y.Z (default: resolve latest once)')
    parser.add_argument('--bin-dir', type=Path, default=Path.home() / '.local/bin')
    parser.add_argument('--architecture', choices=('amd64', 'arm64'), help='override CPU detection')
    parser.add_argument('--force', action='store_true', help='explicitly replace an existing regular executable')
    parser.add_argument('--no-path', action='store_true', help='do not edit user shell startup files')
    args = parser.parse_args()
    try:
        bootstrap(args.version, args.bin_dir, args.force, architecture=args.architecture, no_path=args.no_path)
    except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
        parser.exit(1, 'Installer helper failed; binary may already be installed. See helper output; no rollback was attempted.\n')
    except Exception:
        parser.exit(1, 'Not installed: release download/verification failed; no policy bypass.\n')



if __name__ == '__main__':
    main()