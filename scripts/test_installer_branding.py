"""Installer UI contracts; scratch-only profiles and neutral executable fixtures."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent.parent

def canonical_logo():
    source = (ROOT / 'internal/buildinfo/logo.go').read_text()
    literal = source.split('const Logo = ', 1)[1].split('// Banner', 1)[0]
    return ''.join(json.loads(s) for s in re.findall(r'"(?:\\.|[^"\\])*"', literal))

@unittest.skipUnless(sys.platform in ('linux', 'darwin'), 'Unix installer runtime')
class InstallerBrandingTests(unittest.TestCase):
    def fixture(self, root):
        path = root / 'trusted'
        marker = root / 'unexpected-execution'
        path.write_text('#!/bin/sh\nif [ "$1" = "--version" ]; then printf "dockdock v2.3.4\\n"; else printf unexpected > "' + str(marker) + '"; exit 1; fi\n')
        path.chmod(0o755)
        env = dict(os.environ, HOME=str(root), SHELL='/bin/bash', XDG_CONFIG_HOME=str(root/'config'), ZDOTDIR=str(root/'zsh'))
        return path, marker, env

    def test_success_prints_canonical_logo_and_verified_version_once(self):
        with tempfile.TemporaryDirectory(prefix='dockdock-branding-') as work:
            root = Path(work)
            source, marker, env = self.fixture(root)
            result = subprocess.run([sys.executable, str(ROOT/'scripts/install.py'), '--source', str(source), '--bin-dir', str(root/'bin'), '--no-path'], env=env, text=True, capture_output=True, timeout=10)
            self.assertEqual(result.returncode, 0, result.stderr)
            lines = [line.rstrip() for line in result.stdout.splitlines()]
            logo = [line.rstrip() for line in canonical_logo().splitlines()]
            matches = [i for i in range(len(lines)-len(logo)+1) if lines[i:i+len(logo)] == logo]
            self.assertEqual(len(matches), 1, 'success must show exactly one canonical whale, with intact tail')
            self.assertEqual(result.stdout.count('dockdock v2.3.4'), 1)
            self.assertFalse(marker.exists(), 'branding must not invoke --about or execute promoted target')
            self.assertFalse((root/'.bashrc').exists(), 'branding test opts out of PATH writes')

    def test_failed_validation_never_prints_success_logo_or_version(self):
        with tempfile.TemporaryDirectory(prefix='dockdock-branding-') as work:
            root = Path(work)
            source, marker, env = self.fixture(root)
            result = subprocess.run([sys.executable, str(ROOT/'scripts/install.py'), '--source', str(source), '--bin-dir', str(root/'bin'), '--no-path', '--sha256', '0'*64], env=env, text=True, capture_output=True, timeout=10)
            self.assertNotEqual(result.returncode, 0)
            self.assertNotIn('dockdock v2.3.4', result.stdout)
            self.assertNotIn(canonical_logo().splitlines()[0].rstrip(), result.stdout)
            self.assertFalse(marker.exists())
            self.assertFalse((root/'bin/dockdock').exists())

class InstallerLogoSourceTests(unittest.TestCase):
    def test_windows_literal_preserves_canonical_logo(self):
        source = (ROOT / 'scripts/install.ps1').read_text()
        block = re.search(r'Write-Output\s+\(@\((.*?)\)\s+-join\s+"`n"\)', source, re.S)
        if block is None:
            self.fail('Windows completion must use a quoted logo array without physical trailing whitespace')
        rows = re.findall(r"^\s*'([^'\r\n]*)',?\s*$", block.group(1), re.M)
        self.assertEqual('\n'.join(rows), canonical_logo())

if __name__ == '__main__':
    unittest.main()
