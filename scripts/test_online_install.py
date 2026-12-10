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
    def fixture(self, tag='v1.0.0'):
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
                    module.bootstrap('v1.0.0', Path(work)/'bin', system='linux', architecture='amd64', fetch=fetch)
                self.assertFalse((Path(work)/'bin/dockdock').exists())
        for version in ('1.0.0', 'v01.0.0', 'v1.0.0/extra', 'v1.0.0-rc1'):
            with self.subTest(version=version), self.assertRaises(ValueError):
                module.bootstrap(version, fetch=lambda *a: self.fail('invalid version performed I/O'))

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
                    module.bootstrap('v1.0.0', Path(work)/'bin', system='linux', architecture='amd64', fetch=fetch)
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
            target = module.bootstrap('v1.0.1', Path(work)/'bin', system='linux', architecture='amd64', fetch=fetch)
            module.bootstrap('v1.0.1', target.parent, force=True, system='linux', architecture='amd64', fetch=fetch)
            with mock.patch.object(module.subprocess, 'run') as run:
                messages = []
                module.welcome(target, emit=messages.append)
                self.assertIn('Welcome to dockdock', messages[0])
                run.assert_not_called()
                module.welcome(target, emit=mock.Mock(side_effect=BrokenPipeError('fixture')))
                run.assert_not_called()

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
                                      system='linux', architecture='amd64', fetch=fetch)
            self.assertTrue(target.is_file())
            self.assertEqual(sum('/releases/latest' in u for u in calls), 1)
            self.assertTrue(all('/v1.0.0/' in u for u in calls[1:]))
            with self.assertRaises(Exception):
                module.bootstrap(version='v1.0.0', bin_dir=target.parent,
                                 system='linux', architecture='amd64', fetch=fetch)


if __name__ == '__main__':
    unittest.main()
