#!/usr/bin/env python3
"""Deterministic UNIT fixtures, not evidence of a public GitHub install."""
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parent


def load():
    path = ROOT / 'install-online.py'
    assert path.exists(), 'standalone online bootstrap is missing'
    spec = importlib.util.spec_from_file_location('online', path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class OnlineTests(unittest.TestCase):
    def fixture(self, tag='v1.0.0', legacy_helper=False):
        version = tag[1:]
        prefix = version if tag == 'v1.0.0' else tag
        name = f'dockdock_{prefix}_linux_amd64.tar.gz'
        out = io.BytesIO()
        payload = f'#!/bin/sh\nprintf "dockdock {version}\\n"\n'.encode()
        with tarfile.open(fileobj=out, mode='w:gz') as archive:
            info = tarfile.TarInfo('dockdock')
            info.size = len(payload)
            info.mode = 0o755
            archive.addfile(info, io.BytesIO(payload))
        files = {name: out.getvalue(), 'install.py': (ROOT / 'install.py').read_bytes(),
                 'release.py': (ROOT / 'release.py').read_bytes()}
        if legacy_helper:
            # Synthetic pre-PATH argparse surface; retain real staged probing
            # and promotion instead of fabricating a subprocess success.
            text = files['install.py'].decode()
            text = '\n'.join(line for line in text.split('\n')
                             if 'parser.add_argument("--no-path"' not in line)
            files['install.py'] = text.replace('args.no_path', 'True').encode()
        digest = lambda b: hashlib.sha256(b).hexdigest()
        manifest = dict(product='dockdock', version=version, artifacts=[dict(
            file=name, os='linux', arch='amd64', sha256=digest(files[name]))])
        files['manifest.json'] = json.dumps(manifest).encode()
        files['SHA256SUMS'] = ''.join(f'{digest(b)}  {n}\n' for n, b in files.items()).encode()
        base = f'https://github.com/Agilbay04/dockdock/releases/download/{tag}/'
        metadata = dict(tag_name=tag, draft=False, prerelease=False, assets=[dict(
            name=n, browser_download_url=base+n, size=len(b)) for n, b in files.items()])
        calls = []
        def fetch(url, limit):
            calls.append(url)
            if url.startswith('https://api.github.com/'):
                return json.dumps(metadata).encode()
            return files[url.rsplit('/', 1)[1]]
        return files, metadata, calls, fetch

    def test_rejects_release_metadata_confusion_before_any_install(self):
        module = load()
        mutations = {
            'wrong tag': lambda m: m.update(tag_name='v2.0.0'),
            'unsafe tag': lambda m: m.update(tag_name='../v1.0.0'),
            'draft': lambda m: m.update(draft=True),
            'prerelease': lambda m: m.update(prerelease=True),
            'duplicate asset': lambda m: m['assets'].append(m['assets'][0]),
            'foreign host': lambda m: m['assets'][0].update(browser_download_url='https://evil.example/archive'),
            'wrong release URL': lambda m: m['assets'][0].update(browser_download_url=m['assets'][0]['browser_download_url'].replace('/v1.0.0/', '/v2.0.0/')),
            'oversize metadata': lambda m: m['assets'][0].update(size=module.ARTIFACT + 1),
        }
        for label, mutate in mutations.items():
            with self.subTest(label=label), tempfile.TemporaryDirectory() as work:
                files, metadata, calls, fetch = self.fixture()
                mutate(metadata)
                with self.assertRaises((ValueError, KeyError)):
                    module.bootstrap('v1.0.0', Path(work)/'bin', system='linux', architecture='amd64', fetch=fetch, no_path=True)
                self.assertFalse((Path(work)/'bin/dockdock').exists())
        for version in ('1.0.0', 'v01.0.0', 'v1.0.0/extra', 'v1.0.0-rc1'):
            with self.subTest(version=version), self.assertRaises(ValueError):
                module.bootstrap(version, fetch=lambda *a: self.fail('invalid version performed I/O'))

    def test_missing_required_assets_fail_with_explicit_error_before_download(self):
        module = load()
        files, metadata, calls, fetch = self.fixture()
        archive_name = next(name for name in files if name.endswith('_linux_amd64.tar.gz'))
        metadata_url = module.API + 'tags/v1.0.0'
        for missing in ('SHA256SUMS', 'manifest.json', 'install.py', 'release.py', archive_name):
            with self.subTest(missing=missing), tempfile.TemporaryDirectory() as work:
                files, metadata, calls, fetch = self.fixture()
                metadata['assets'] = [asset for asset in metadata['assets'] if asset['name'] != missing]
                with self.assertRaisesRegex(ValueError, 'missing required release asset'):
                    module.bootstrap('v1.0.0', Path(work)/'bin', system='linux', architecture='amd64', fetch=fetch, no_path=True)
                expected_calls = [metadata_url]
                if missing == archive_name:
                    expected_calls.extend((module.BASE + 'v1.0.0/SHA256SUMS', module.BASE + 'v1.0.0/manifest.json'))
                self.assertEqual(calls, expected_calls)
                self.assertFalse((Path(work)/'bin/dockdock').exists())

        with tempfile.TemporaryDirectory() as work:
            files, metadata, calls, fetch = self.fixture()
            files['SHA256SUMS'] = '\n'.join(
                line for line in files['SHA256SUMS'].decode().splitlines()
                if not line.endswith('  install.py')
            ).encode() + b'\n'
            with self.assertRaisesRegex(ValueError, 'missing checksum for required release asset'):
                module.bootstrap('v1.0.0', Path(work)/'bin', system='linux', architecture='amd64', fetch=fetch, no_path=True)
            self.assertNotIn(module.BASE + 'v1.0.0/install.py', calls)
            self.assertFalse((Path(work)/'bin/dockdock').exists())

    def test_checksum_and_manifest_fail_closed(self):
        module = load()
        for corruption in ('duplicate', 'malformed', 'path', 'wrong tag', 'wrong arch', 'wrong name', 'double record', 'bad manifest hash', 'bad helper hash', 'uppercase digest'):
            with self.subTest(corruption=corruption), tempfile.TemporaryDirectory() as work:
                files, metadata, calls, fetch = self.fixture()
                if corruption == 'duplicate':
                    files['SHA256SUMS'] += files['SHA256SUMS'].splitlines()[0] + b'\n'
                elif corruption == 'malformed':
                    files['SHA256SUMS'] += b'garbage\n'
                elif corruption == 'path':
                    files['SHA256SUMS'] += b'0'*64 + b'  ../escape\n'
                elif corruption == 'uppercase digest':
                    files['SHA256SUMS'] = files['SHA256SUMS'].upper()
                elif corruption == 'bad helper hash':
                    files['install.py'] += b'\n# tampered\n'
                elif corruption == 'bad manifest hash':
                    files['manifest.json'] += b' '
                else:
                    manifest = json.loads(files['manifest.json'])
                    if corruption == 'wrong tag': manifest['version'] = '2.0.0'
                    if corruption == 'wrong arch': manifest['artifacts'][0]['arch'] = 'arm64'
                    if corruption == 'wrong name': manifest['artifacts'][0]['file'] = '../escape'
                    if corruption == 'double record': manifest['artifacts'] *= 2
                    old = hashlib.sha256(files['manifest.json']).hexdigest().encode()
                    files['manifest.json'] = json.dumps(manifest).encode()
                    files['SHA256SUMS'] = files['SHA256SUMS'].replace(old, hashlib.sha256(files['manifest.json']).hexdigest().encode())
                with self.assertRaises((ValueError, KeyError)):
                    module.bootstrap('v1.0.0', Path(work)/'bin', system='linux', architecture='amd64', fetch=fetch, no_path=True)
                self.assertFalse((Path(work)/'bin/dockdock').exists())

    def test_transport_uses_json_for_release_metadata_and_binary_for_assets(self):
        module = load()
        class Response(io.BytesIO):
            status = 200
            headers = {}
        cases = (
            (module.API + 'latest', 'application/json'),
            (module.API + 'tags/v1.0.0', 'application/json'),
            (module.BASE + 'v1.0.0/SHA256SUMS', 'application/octet-stream'),
        )
        for url, expected in cases:
            with self.subTest(url=url):
                opener = mock.Mock()
                opener.open.return_value = Response(b'{}')
                with mock.patch.object(module.urllib.request, 'build_opener', return_value=opener):
                    self.assertEqual(module.download(url, 100), b'{}')
                request = opener.open.call_args.args[0]
                self.assertEqual(request.get_header('Accept'), expected)

    def test_transport_bounds_and_redirect_allowlist(self):
        module = load()
        for url in ('http://github.com/Agilbay04/dockdock', 'https://evil.example/x',
                    'https://github.com.evil.example/x', 'https://user:secret@github.com/x',
                    'https://github.com:444/x', 'https://github.com/other/repo'):
            with self.subTest(url=url), self.assertRaises(ValueError):
                module.trusted_url(url)
        good = 'https://release-assets.githubusercontent.com/github-production-release-asset/1/x?token=fixture'
        self.assertEqual(module.trusted_url(good), good)
        handler = module.SafeRedirect()
        request = __import__('urllib.request').request.Request(module.API + 'latest')
        with self.assertRaises(ValueError):
            handler.redirect_request(request, None, 302, 'Found', {}, 'https://evil.example/secret')
        class Response(io.BytesIO):
            status = 200
            headers = {}
        opener = mock.Mock()
        opener.open.return_value = Response(b'x'*6)
        with mock.patch.object(module.urllib.request, 'build_opener', return_value=opener):
            with self.assertRaises(ValueError):
                module.download(module.API + 'latest', 5)
        with self.assertRaises(ValueError):
            module.decode_json(b'{"tag_name":"v1.0.0","tag_name":"v2.0.0"}')

    def test_future_filename_force_and_nonfatal_welcome(self):
        module = load()
        files, metadata, calls, fetch = self.fixture('v1.0.1')
        with tempfile.TemporaryDirectory() as work:
            target = module.bootstrap('v1.0.1', Path(work)/'bin', system='linux', architecture='amd64', fetch=fetch, no_path=True)
            module.bootstrap('v1.0.1', target.parent, force=True, system='linux', architecture='amd64', fetch=fetch, no_path=True)
            with mock.patch.object(module.subprocess, 'run') as run:
                messages = []
                module.welcome(target, emit=messages.append)
                self.assertIn('Welcome to dockdock', messages[0])
                run.assert_not_called()
                module.welcome(target, emit=mock.Mock(side_effect=BrokenPipeError('fixture')))
                run.assert_not_called()

    def test_verified_helper_receives_path_intent_and_legacy_flags_stay_compatible(self):
        import contextlib
        import os
        module = load()
        real_run = module.subprocess.run
        for legacy in (False, True):
            for optout in (False, True):
                with self.subTest(legacy=legacy, optout=optout), tempfile.TemporaryDirectory() as work:
                    home = Path(work)
                    files, metadata, calls, fetch = self.fixture(legacy_helper=legacy)
                    messages, children = io.StringIO(), []
                    def capture(argv, **kwargs):
                        child = real_run(argv, capture_output=True, text=True, **kwargs)
                        children.append((argv, child))
                        return child
                    with mock.patch.dict(os.environ, HOME=work, SHELL='/bin/bash'), \
                         mock.patch.object(module.subprocess, 'run', side_effect=capture), \
                         contextlib.redirect_stdout(messages):
                        target = module.bootstrap(bin_dir=home/'bin', system='linux', architecture='amd64',
                                                  fetch=fetch, no_path=optout)
                    self.assertTrue(target.exists())
                    self.assertEqual((home/'.bashrc').exists(), not legacy and not optout)
                    argv, child = children[0]
                    self.assertEqual('--no-path' in argv, not legacy and optout)
                    self.assertNotIn('Welcome', messages.getvalue() + child.stdout)
                    if legacy:
                        self.assertIn('not registered (legacy release helper)', messages.getvalue())
                    else:
                        self.assertEqual(messages.getvalue(), '')
                        self.assertIn('PATH:', child.stdout)

    def test_cli_forwards_no_path_without_duplicate_completion(self):
        import contextlib
        module = load()
        output = io.StringIO()
        with mock.patch.object(module.sys, 'argv', ['install-online.py', '--no-path']), \
             mock.patch.object(module, 'bootstrap', return_value=Path('/owned/bin/dockdock')) as bootstrap, \
             contextlib.redirect_stdout(output):
            module.main()
        self.assertTrue(bootstrap.call_args.kwargs['no_path'])
        self.assertEqual(output.getvalue(), '')

    def test_cli_does_not_claim_binary_absent_after_helper_failure(self):
        import contextlib
        module = load()
        output = io.StringIO()
        with mock.patch.object(module.sys, 'argv', ['install-online.py']), \
             mock.patch.object(module, 'bootstrap', side_effect=module.subprocess.CalledProcessError(1, ['helper'])), \
             contextlib.redirect_stderr(output), self.assertRaises(SystemExit):
            module.main()
        self.assertIn('binary may already be installed', output.getvalue())
        self.assertNotIn('Not installed:', output.getvalue())

    def test_windows_bootstrap_has_a_fixture_test_seam(self):
        path = ROOT / 'install-online.ps1'
        self.assertTrue(path.exists(), 'Windows online bootstrap missing')
        text = path.read_text()
        self.assertIn('function Invoke-OnlineInstall', text)
        self.assertIn('function Receive-OnlineBytes', text)
        self.assertNotIn('ExecutionPolicy Bypass', text)
        self.assertIn('PROCESSOR_ARCHITEW6432', text)
        self.assertTrue((ROOT / 'test_online_install_windows.ps1').exists())

    def test_windows_rejects_trailing_newline_tokens(self):
        text = (ROOT / 'install-online.ps1').read_text()
        self.assertIn("[0-9]*)\\z'", text, 'strict tag must use absolute end, not newline-tolerant $')
        self.assertIn("'\\A[A-Za-z0-9][A-Za-z0-9_.-]*\\z'", text,
                      'asset names must reject trailing newlines')
        self.assertIn("'\\A([a-fA-F0-9]{64})  ([A-Za-z0-9][A-Za-z0-9_.-]*)\\z'", text,
                      'checksum tokens must use absolute anchors')

    def test_pinned_legacy_release_installs_via_audited_helpers(self):
        module = load()
        files, metadata, calls, fetch = self.fixture()
        with tempfile.TemporaryDirectory() as work:
            target = module.bootstrap(version=None, bin_dir=Path(work)/'bin',
                                      system='linux', architecture='amd64', fetch=fetch, no_path=True)
            self.assertTrue(target.is_file())
            self.assertEqual(sum('/releases/latest' in u for u in calls), 1)
            self.assertTrue(all('/v1.0.0/' in u for u in calls[1:]))
            with self.assertRaises(Exception):
                module.bootstrap(version='v1.0.0', bin_dir=target.parent,
                                 system='linux', architecture='amd64', fetch=fetch, no_path=True)


if __name__ == '__main__':
    unittest.main()