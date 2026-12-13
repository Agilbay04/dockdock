"""Per-user installer tests; every subprocess uses an owned temporary HOME."""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent


class UserPathTests(unittest.TestCase):
    def setUp(self):
        previous_umask = os.umask(0o022)
        self.addCleanup(os.umask, previous_umask)
        self.tmp = tempfile.TemporaryDirectory(prefix='dockdock-user-path-')
        self.addCleanup(self.tmp.cleanup)
        self.home = Path(self.tmp.name)
        self.bin = self.home / "bin space $cash 'quote"
        self.source = self.home / 'fixture'
        self.source.write_text("#!/bin/sh\nprintf 'dockdock v2.3.4\\n'\n")
        self.env = dict(os.environ, HOME=str(self.home), SHELL='/bin/bash', PATH='/usr/bin:/bin')
        self.env.pop('ZDOTDIR', None)
        self.env.pop('XDG_CONFIG_HOME', None)

    def install(self, *args):
        return subprocess.run([sys.executable, str(ROOT/'install.py'), '--source', str(self.source),
                               '--bin-dir', str(self.bin), *args], env=self.env,
                              capture_output=True, text=True, timeout=10)

    def lookup(self, profile, interactive=False):
        argv = ['/bin/bash', '--noprofile', '--rcfile', str(profile), '-ic', 'command -v dockdock'] if interactive else [
            '/bin/bash', '--noprofile', '--norc', '-c', '. "$HOME/' + profile.name + '"; command -v dockdock']
        return subprocess.run(argv, env=self.env, capture_output=True, text=True, timeout=5)


    def test_default_bash_registers_interactive_and_login_literal_path(self):
        original = b'# existing bytes\nexport EXAMPLE=kept'  # no final newline
        (self.home/'.bashrc').write_bytes(original)
        (self.home/'.bash_login').write_bytes(b'# selected login\n')
        result = self.install()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((self.home/'.bashrc').read_bytes().startswith(original))
        self.assertFalse((self.home/'.bash_profile').exists())
        for profile, interactive in (('.bashrc', True), ('.bash_login', False)):
            found = self.lookup(self.home/profile, interactive)
            self.assertEqual(found.stdout.strip().splitlines()[-1], str(self.bin/'dockdock'), found.stderr)
        self.assertIn('PATH:', result.stdout)
        self.assertIn('new terminal', result.stdout)

    def test_profile_security_is_preflighted_and_installed_binary_is_reported(self):
        for kind in ('symlink', 'fifo', 'hardlink', 'writable', 'oversize', 'controls'):
            with self.subTest(kind=kind):
                profile = self.home/'.profile'
                if profile.exists() or profile.is_symlink():
                    profile.unlink()
                rc = self.home/'.bashrc'
                rc.write_bytes(b'# untouched\n')
                if kind == 'symlink':
                    profile.symlink_to(self.source)
                elif kind == 'fifo':
                    os.mkfifo(profile)
                elif kind == 'hardlink':
                    os.link(self.source, profile)
                else:
                    profile.write_bytes(b'x'*(1024*1024+1) if kind == 'oversize' else b'\x1b[31m' if kind == 'controls' else b'# unsafe\n')
                    if kind == 'writable':
                        profile.chmod(0o666)
                result = self.install('--force')
                self.assertNotEqual(result.returncode, 0, result.stdout)
                self.assertTrue((self.bin/'dockdock').exists())
                self.assertIn('Install:', result.stdout)
                self.assertIn('PATH: not registered', result.stdout)
                self.assertEqual(rc.read_bytes(), b'# untouched\n')
                profile.unlink()

    def test_posix_block_preserves_empty_unset_and_populated_path(self):
        import runpy
        from unittest import mock
        zsh = os.environ.get('DOCKDOCK_TEST_ZSH') or shutil.which('zsh')
        with mock.patch.object(sys, 'path', [str(ROOT)] + sys.path):
            module = runpy.run_path(str(ROOT/'install.py'))
        for shell in ('/bin/bash', zsh):
            if not shell or not Path(shell).exists():
                self.skipTest('zsh not provisioned')
            self.env['SHELL'] = shell
            with mock.patch.dict(os.environ, self.env, clear=True):
                module['register_user_path'](self.bin)
            profile = self.home/('.bashrc' if Path(shell).name == 'bash' else '.zshrc')
            for setup, suffix in (('PATH=""', ''), ('unset PATH', ''),
                                  ('PATH=/usr/bin:/bin', ':/usr/bin:/bin')):
                for nounset in (False, True):
                    with self.subTest(shell=shell, setup=setup, nounset=nounset):
                        command = setup + '; ' + ('set -u; ' if nounset else '')
                        command += '. "$1"; . "$1"; printf "%s" "$PATH"'
                        argv = ([shell, '--noprofile', '--norc'] if Path(shell).name == 'bash'
                                else [shell, '-f'])
                        result = subprocess.run(argv + ['-c', command, 'path-test', str(profile)],
                                                env=self.env, capture_output=True, text=True, timeout=5)
                        self.assertEqual(result.returncode, 0, result.stderr)
                        self.assertEqual(result.stdout, str(self.bin) + suffix)

    def test_profile_io_failures_preserve_existing_or_absent_target(self):
        import runpy
        from unittest import mock
        with mock.patch.object(sys, 'path', [str(ROOT)] + sys.path):
            module = runpy.run_path(str(ROOT/'install.py'))
        original = b'# existing neutral configuration\nexport DEMO_SETTING=example\n'
        real_fdopen = os.fdopen

        class FailingWriter:
            def __init__(self, fd, mode, boundary):
                self.stream = real_fdopen(fd, mode)
                self.boundary = boundary

            def __enter__(self):
                return self

            def __exit__(self, *args):
                self.stream.close()

            def __getattr__(self, name):
                return getattr(self.stream, name)

            def write(self, data):
                if self.boundary == 'short_write':
                    count = self.stream.write(data[:len(data)//2])
                    self.stream.flush()
                    return count
                if self.boundary == 'write':
                    self.stream.write(data[:len(original) + 64])
                    self.stream.flush()
                    raise OSError('injected partial profile write')
                return self.stream.write(data)

            def flush(self):
                self.stream.flush()
                if self.boundary == 'flush':
                    raise OSError('injected profile flush failure')

        for existing in (True, False):
            for boundary in ('write', 'short_write', 'flush', 'fsync'):
                with self.subTest(existing=existing, boundary=boundary):
                    rc = self.home/'.bashrc'
                    (self.home/'.bash_profile').unlink(missing_ok=True)
                    if existing:
                        rc.write_bytes(original)
                        rc.chmod(0o640)
                    else:
                        rc.unlink(missing_ok=True)
                    before = set(self.home.iterdir())
                    inode = rc.stat().st_ino if existing else None
                    with mock.patch.dict(os.environ, self.env, clear=True), \
                         mock.patch.object(os, 'fdopen', side_effect=lambda fd, mode:
                                           FailingWriter(fd, mode, boundary)), \
                         mock.patch.object(os, 'fsync', side_effect=OSError('injected profile fsync failure')
                                           if boundary == 'fsync' else None):
                        with self.assertRaises(OSError):
                            module['register_user_path'](self.bin)
                    self.assertEqual(set(self.home.iterdir()), before, 'no partial new profile or stage may remain')
                    if existing:
                        self.assertEqual(rc.read_bytes(), original)
                        self.assertEqual(rc.stat().st_ino, inode)
                        self.assertEqual(rc.stat().st_mode & 0o777, 0o640)
                    else:
                        self.assertFalse(rc.exists())

    def test_profile_promotion_refuses_target_changed_during_staging(self):
        import runpy
        from unittest import mock
        with mock.patch.object(sys, 'path', [str(ROOT)] + sys.path):
            module = runpy.run_path(str(ROOT/'install.py'))
        real_fsync = os.fsync
        rc = self.home/'.bashrc'
        for existing in (True, False):
            for replacement in ('regular', 'symlink', 'hardlink'):
                with self.subTest(existing=existing, replacement=replacement):
                    rc.unlink(missing_ok=True)
                    original = b'# unchanged until sync\n'
                    if existing:
                        rc.write_bytes(original)
                    before = set(self.home.iterdir())

                    def change_target(fd):
                        # Target stays original/absent until the complete stage is synced.
                        self.assertEqual(rc.read_bytes() if existing else None,
                                         original if existing else None)
                        real_fsync(fd)
                        rc.unlink(missing_ok=True)
                        if replacement == 'regular':
                            rc.write_bytes(b'# concurrent writer\n')
                        elif replacement == 'symlink':
                            rc.symlink_to(self.source)
                        else:
                            os.link(self.source, rc)

                    with mock.patch.dict(os.environ, self.env, clear=True), \
                         mock.patch.object(os, 'fsync', side_effect=change_target):
                        with self.assertRaises((ValueError, FileExistsError)):
                            module['register_user_path'](self.bin)
                    self.assertEqual(set(self.home.iterdir()), before | {rc})
                    if replacement == 'regular':
                        self.assertEqual(rc.read_bytes(), b'# concurrent writer\n')
                    else:
                        self.assertEqual(rc.read_bytes(), self.source.read_bytes())
                        self.assertEqual(rc.is_symlink(), replacement == 'symlink')

    def test_longer_managed_update_preserves_user_suffix_and_mode(self):
        import runpy
        from unittest import mock
        with mock.patch.object(sys, 'path', [str(ROOT)] + sys.path):
            module = runpy.run_path(str(ROOT/'install.py'))
        rc = self.home/'.bashrc'
        prefix, suffix = b'# user prefix\n', b'export DEMO_SUFFIX=kept\n# no final newline'
        rc.write_bytes(prefix)
        rc.chmod(0o640)
        with mock.patch.dict(os.environ, self.env, clear=True):
            module['register_user_path'](self.home/'b')
            rc.write_bytes(rc.read_bytes() + suffix)
            original = rc.read_bytes()
            longer = self.home/('long bin ' * 20)
            with mock.patch.object(os, 'fsync', side_effect=OSError('injected sync failure')):
                with self.assertRaises(OSError):
                    module['register_user_path'](longer)
            self.assertEqual(rc.read_bytes(), original)
            module['register_user_path'](longer)
            updated = rc.read_bytes()
            self.assertGreater(len(updated), len(original))
            self.assertTrue(updated.startswith(prefix))
            self.assertTrue(updated.endswith(suffix))
            self.assertEqual(updated.count(b'# >>> dockdock PATH >>>'), 1)
            self.assertEqual(rc.stat().st_mode & 0o777, 0o640)
            inode = rc.stat().st_ino
            module['register_user_path'](longer)
            self.assertEqual(rc.read_bytes(), updated)
            self.assertEqual(rc.stat().st_ino, inode)
        self.assertEqual(set(self.home.glob('.dockdock-path-*')), set())

    def test_zsh_uses_zdotdir_and_native_startup_lookup(self):
        shell = os.environ.get('DOCKDOCK_TEST_ZSH') or shutil.which('zsh')
        if not shell or not Path(shell).exists():
            self.skipTest('zsh not provisioned')
        configs = self.home/'zsh configs'
        configs.mkdir()
        self.env.update(SHELL=shell, ZDOTDIR=str(configs))
        result = self.install()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        for flags in ('-ic', '-lc'):
            found = subprocess.run([shell, flags, 'command -v dockdock'], env=self.env, capture_output=True, text=True)
            self.assertEqual(found.stdout.strip(), str(self.bin/'dockdock'), found.stderr)
        self.assertFalse((self.home/'.zshrc').exists())

    def test_fish_xdg_conf_d_autoload_literal_path(self):
        shell = os.environ.get('DOCKDOCK_TEST_FISH') or shutil.which('fish')
        if not shell or not Path(shell).exists():
            self.skipTest('fish not provisioned')
        self.env.update(SHELL=shell, XDG_CONFIG_HOME=str(self.home/'config space'))
        result = self.install()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        # Relocated apt fish lacks /usr/share/fish; explicitly run its shipped
        # startup loader, which discovers conf.d (not the installed snippet).
        startup = Path(shell).parent.parent/'share/fish/config.fish'
        command = 'command -s dockdock'
        if not Path('/usr/share/fish/config.fish').exists() and startup.exists():
            command = 'source ' + str(startup) + '; ' + command
        found = subprocess.run([shell, '-c', command], env=self.env, capture_output=True, text=True)
        self.assertEqual(found.stdout.strip(), str(self.bin/'dockdock'), found.stderr)
        self.assertTrue((self.home/'config space/fish/conf.d/dockdock-path.fish').exists())

    def test_managed_block_updates_without_duplicates_and_preserves_mode(self):
        rc = self.home/'.bashrc'
        rc.write_bytes(b'# user prefix\n')
        rc.chmod(0o640)
        self.assertEqual(self.install().returncode, 0)
        first = rc.read_bytes()
        inode = rc.stat().st_ino
        self.assertEqual(self.install('--force').returncode, 0)
        self.assertEqual(rc.read_bytes(), first)
        self.assertEqual(rc.stat().st_ino, inode)
        self.bin = self.home/'other bin'
        self.assertEqual(self.install().returncode, 0)
        self.assertEqual(rc.read_bytes().count(b'# >>> dockdock PATH >>>'), 1)
        self.assertTrue(rc.read_bytes().startswith(b'# user prefix\n'))
        self.assertEqual(rc.stat().st_mode & 0o777, 0o640)
        self.assertEqual(self.lookup(rc, True).stdout.strip().splitlines()[-1], str(self.bin/'dockdock'))

    def test_rejects_path_injection_before_profile_writes(self):
        for suffix in ('colon:bin', 'line\nbin', 'return\rbin'):
            with self.subTest(suffix=suffix):
                self.bin = self.home/suffix
                result = self.install()
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse((self.home/'.bashrc').exists())
                self.assertFalse((self.home/'.profile').exists())
                self.assertFalse((self.home/'.bash_profile').exists())

    def test_unsafe_config_component_is_refused_without_repair(self):
        configs = self.home/'unsafe configs'
        configs.mkdir()
        configs.chmod(0o775)
        self.env.update(SHELL='/bin/zsh', ZDOTDIR=str(configs/'nested'))
        (configs/'nested').mkdir()
        result = self.install()
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((configs/'nested/.zshrc').exists())
        self.assertEqual(configs.stat().st_mode & 0o777, 0o775)

    def test_optout_writes_no_profiles_and_gives_full_path_next_command(self):
        result = self.install('--no-path')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse((self.home/'.bashrc').exists())
        self.assertFalse((self.home/'.profile').exists())
        self.assertFalse((self.home/'.bash_profile').exists())
        next_line = next(line for line in result.stdout.splitlines() if line.startswith('Next:'))
        import shlex
        self.assertIn(shlex.quote(str(self.bin/'dockdock')), next_line)
        self.assertNotIn('open a new terminal', next_line)


    def test_failed_install_writes_no_profiles(self):
        result = self.install('--sha256', '0'*64)
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.home/'.bashrc').exists())
        self.assertFalse((self.home/'.profile').exists())
        self.assertFalse((self.home/'.bash_profile').exists())
        self.assertNotIn('Install:', result.stdout)


    def test_unknown_shell_reports_refusal_after_install(self):
        self.env['SHELL'] = '/bin/unknown-shell'
        result = self.install()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('PATH: not registered', result.stdout)
        self.assertTrue((self.bin/'dockdock').exists())
        self.assertFalse((self.home/'.profile').exists())
        self.assertFalse((self.home/'.bash_profile').exists())

    def test_library_install_does_not_register_profiles(self):
        import runpy
        from unittest import mock
        with mock.patch.object(sys, 'path', [str(ROOT)] + sys.path), \
             mock.patch.dict(os.environ, self.env):
            module = runpy.run_path(str(ROOT/'install.py'))
            target, version = module['install'](self.source, self.bin)
        self.assertEqual((target, version), (self.bin/'dockdock', '2.3.4'))
        self.assertFalse((self.home/'.bashrc').exists())
        self.assertFalse((self.home/'.profile').exists())
        self.assertFalse((self.home/'.bash_profile').exists())


    def test_redirected_config_components_are_refused(self):
        configs = self.home/'config-link'
        configs.symlink_to(self.home, target_is_directory=True)
        self.env.update(SHELL='/bin/zsh', ZDOTDIR=str(configs))
        result = self.install()
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.home/'.zshrc').exists())
        self.assertIn('PATH: not registered', result.stdout)


    def test_malformed_managed_block_does_not_mutate_other_profile(self):
        (self.home/'.bashrc').write_bytes(b'# original\n')
        (self.home/'.profile').write_bytes(b'\n# >>> dockdock PATH >>>\nmissing end\n')
        result = self.install()
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual((self.home/'.bashrc').read_bytes(), b'# original\n')

    def test_external_xdg_root_must_be_private_before_creating_children(self):
        with tempfile.TemporaryDirectory(prefix='dockdock-external-config-') as external:
            configs = Path(external)
            configs.chmod(0o775)
            self.env.update(SHELL='/bin/fish', XDG_CONFIG_HOME=external)
            result = self.install()
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse((configs/'fish').exists())

    def test_bash_without_login_profile_creates_bash_profile(self):
        result = self.install()
        self.assertEqual(result.returncode, 0, result.stdout)
        self.assertTrue((self.home/'.bash_profile').exists())
        self.assertFalse((self.home/'.profile').exists())
        self.assertEqual(self.lookup(self.home/'.bash_profile').stdout.strip(), str(self.bin/'dockdock'))

    def test_profile_foreign_owner_metadata_is_refused_before_write(self):
        import runpy
        import stat
        from unittest import mock
        rc = self.home/'.bashrc'
        rc.write_bytes(b'# preserved\n')
        real_fstat = os.fstat
        def foreign_owner(fd):
            info = real_fstat(fd)
            if stat.S_ISREG(info.st_mode):
                fields = list(info)
                fields[4] = os.getuid() + 1
                return os.stat_result(fields)
            return info
        with mock.patch.object(sys, 'path', [str(ROOT)] + sys.path), \
             mock.patch.dict(os.environ, self.env):
            module = runpy.run_path(str(ROOT/'install.py'))
            with mock.patch.object(os, 'fstat', side_effect=foreign_owner), self.assertRaises(ValueError):
                module['register_user_path'](self.bin)
        self.assertEqual(rc.read_bytes(), b'# preserved\n')
        self.assertFalse((self.home/'.bash_profile').exists())


if __name__ == '__main__':
    unittest.main()