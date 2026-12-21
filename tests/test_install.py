"""End-to-end tests for the bootstrap install.sh and the centurion-update
program it runs.

Each test builds fake releases (tar.gz archives with a bin/ directory, a
release.txt, the program built from this tree and SHA256SUMS) in a
temporary directory and installs them with --from-dir, so nothing is
downloaded. Standard library only, and Go to build the program.
"""
import hashlib
import io
import json
import os
import shutil
import subprocess
import tarfile
import tempfile
import unittest

import program

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
INSTALL = os.path.join(ROOT, "install.sh")
LEGACY_INSTALL = os.path.join(ROOT, "tests", "legacy", "install.sh")
PLATFORM = "testos-testarch"


def archive(path, programs, share=None):
    """Write a tar.gz holding bin/<name> for each program, each a script that
    prints its name and the release, and share/<path> for each entry of SHARE
    (a dict of path to text)."""
    with tarfile.open(path, "w:gz") as tar:
        for name, text in (share or {}).items():
            data = f"{text}\n".encode()
            info = tarfile.TarInfo(f"share/{name}")
            info.size = len(data)
            info.mode = 0o644
            tar.addfile(info, io.BytesIO(data))
        for name, text in programs.items():
            data = f"#!/bin/sh\necho {text}\n".encode()
            info = tarfile.TarInfo(f"bin/{name}")
            info.size = len(data)
            info.mode = 0o755
            tar.addfile(info, io.BytesIO(data))


def sha256(path):
    with open(path, "rb") as f:
        return hashlib.sha256(f.read()).hexdigest()


class InstallTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="installer-test-")
        self.home = os.path.join(self.tmp, "home", ".centurion")
        self.env = dict(os.environ)
        self.env["CENTURION_PLATFORM"] = PLATFORM
        self.env["HOME"] = os.path.join(self.tmp, "home")
        self.env["SHELL"] = "/bin/zsh"
        # Keep the PATH hint quiet: pretend bin/ is on PATH already.
        self.env["PATH"] = os.path.join(self.home, "bin") + os.pathsep + os.environ["PATH"]
        self.env.pop("CENTURION_HOME", None)

    def tearDown(self):
        shutil.rmtree(self.tmp)

    def release(self, name, platform=PLATFORM, corrupt=False, extra_line=None,
                version="test", legacy=False, share=None, unified=False):
        """Build a release directory for release NAME and return its path.
        VERSION picks the build of the program it carries; LEGACY makes it a
        release of the shell installer, with no program; SHARE gives the
        centurion archive a share/ directory (a dict of path to text)."""
        d = os.path.join(self.tmp, f"release-{name}")
        os.makedirs(d)
        shutil.copy(LEGACY_INSTALL if legacy else INSTALL, os.path.join(d, "install.sh"))
        lines = ["# test release", "format 1", f"release {name}"]
        components = {
            "centurion": {"centurion": f"centurion-{name}", "centuriond": f"centuriond-{name}"},
            "centurion-explorer": {"centurion-explorer": f"explorer-{name}"},
        }
        if unified:
            components["forma"] = {"forma": f"forma-{name}"}
            lines.append(f"forma-explorer 0.{name}")
        for component, programs in components.items():
            file = f"{component}-{name}-{platform}.tar.gz"
            archive(os.path.join(d, file), programs,
                    share if component == "centurion" else None)
            digest = sha256(os.path.join(d, file))
            if corrupt and component == "centurion-explorer":
                digest = "0" * 64
            lines.append(
                f"asset {component} {name} {platform} locusipse/{component} v{name} {file} {digest}"
            )
        if extra_line:
            lines.append(extra_line)
        with open(os.path.join(d, "release.txt"), "w") as f:
            f.write("\n".join(lines) + "\n")
        if not legacy:
            prog = f"centurion-update-{program.host_platform()}"
            shutil.copy(program.build(version), os.path.join(d, prog))
            with open(os.path.join(d, "SHA256SUMS"), "w") as f:
                for file in sorted(os.listdir(d)):
                    if file != "SHA256SUMS":
                        f.write(f"{sha256(os.path.join(d, file))}  {file}\n")
        return d

    def run_install(self, *args, check=True, script=INSTALL):
        result = subprocess.run(
            ["sh", script, "--home", self.home, *args],
            env=self.env, capture_output=True, text=True,
        )
        if check and result.returncode != 0:
            self.fail(f"install.sh {args} failed:\n{result.stderr}")
        return result

    def run_update(self, *args, check=True):
        result = subprocess.run(
            [os.path.join(self.home, "bin", "centurion-update"), *args],
            env=self.env, capture_output=True, text=True,
        )
        if check and result.returncode != 0:
            self.fail(f"centurion-update {args} failed:\n{result.stderr}")
        return result

    def program(self, name):
        return subprocess.run(
            [os.path.join(self.home, "bin", name)], capture_output=True, text=True, check=True
        ).stdout.strip()

    def manifest(self):
        with open(os.path.join(self.home, "manifest.json")) as f:
            return json.load(f)

    def ctrn(self, *args, check=True):
        return subprocess.run(
            [os.path.join(self.env["HOME"], ".local", "bin", "ctrn"), *args],
            env=self.env, capture_output=True, text=True, check=check,
        )

    def test_unified_check_update_and_revert(self):
        first = self.release("1", version="one", unified=True)
        second = self.release("2", version="two", unified=True)
        self.run_install("--from-dir", first, "--modify-path")
        public = os.path.join(self.env["HOME"], ".local", "bin", "ctrn")
        self.assertFalse(os.path.islink(public))
        with open(os.path.join(self.env["HOME"], ".zshrc")) as rc:
            self.assertIn(".local/bin", rc.read())
        registry = os.path.join(self.home, "forma-projects.json")
        with open(registry, "w") as f:
            f.write('{"projects":{}}')
        before = self.manifest()
        check = self.ctrn("check", "--from-dir", second)
        for name in ["centurion", "centurion-explorer", "forma", "ctrn"]:
            self.assertIn(f"{name}: 1 -> 2", check.stderr)
        self.assertIn("forma-explorer: 0.1 -> 0.2", check.stderr)
        self.assertEqual(before, self.manifest())
        self.assertEqual(sha256(public), before["ctrn_sha256"])
        for version, folder in [("2", second), ("2", second), ("1", first)]:
            self.ctrn("update", "--from-dir", folder)
            self.assertEqual(self.ctrn("forma", "lint").stdout.strip(), f"forma-{version}")
            self.assertEqual(self.ctrn("centurion", "version").stdout.strip(), f"centurion-{version}")
            self.assertEqual(self.program("centurion-explorer"), f"explorer-{version}")
            self.assertEqual(self.program("centuriond"), f"centuriond-{version}")
            self.assertEqual(self.manifest()["forma_explorer"], "0." + version)
            self.assertEqual(sha256(public), sha256(os.path.join(self.home, "bin", "centurion-update")))
            self.assertEqual(sha256(public), self.manifest()["ctrn_sha256"])
        self.run_update("--uninstall")
        self.assertFalse(os.path.exists(public))
        with open(registry) as f:
            self.assertEqual(f.read(), '{"projects":{}}')

    def test_unified_failures_leave_current_and_both_executables_intact(self):
        self.run_install("--from-dir", self.release("1", unified=True))
        before = self.manifest()
        for name, file in [("2", f"forma-2-{PLATFORM}.tar.gz"),
                           ("3", "release.txt"),
                           ("4", "centurion-update-" + program.host_platform()),
                           ("5", None)]:
            bad = self.release(name, version="new", unified=file is not None)
            if file:
                with open(os.path.join(bad, file), "ab") as f:
                    f.write(b"\n")
            result = self.ctrn("update", "--from-dir", bad, check=False)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(before, self.manifest())
            for path in [os.path.join(self.home, "bin", "centurion-update"),
                         os.path.join(self.env["HOME"], ".local", "bin", "ctrn")]:
                self.assertEqual(sha256(path), before["ctrn_sha256"])
            self.assertEqual(self.ctrn("forma", "lint").stdout.strip(), "forma-1")

    def test_unified_upgrade_from_local_build(self):
        self.run_install("--from-dir", self.release("1"))
        local = os.path.join(self.home, "tools", "current")
        public = os.path.join(self.env["HOME"], ".local", "bin")
        os.makedirs(local)
        os.makedirs(public)
        for directory in [local, public]:
            shutil.copy(program.build(), os.path.join(directory, "ctrn"))
        with open(os.path.join(local, "forma"), "w") as f:
            f.write("stale")
        self.ctrn("update", "--from-dir", self.release("2", unified=True))
        self.assertEqual(self.ctrn("forma", "lint").stdout.strip(), "forma-2")

    def test_unified_refuses_unrelated_ctrn(self):
        public = os.path.join(self.env["HOME"], ".local", "bin")
        os.makedirs(public)
        path = os.path.join(public, "ctrn")
        with open(path, "w") as f:
            f.write("unrelated")
        result = self.run_install("--from-dir", self.release("1", unified=True), check=False)
        self.assertNotEqual(result.returncode, 0)
        with open(path) as f:
            self.assertEqual(f.read(), "unrelated")
        self.assertFalse(os.path.lexists(os.path.join(self.home, "current")))

    def test_fresh_install_lays_out_home(self):
        d = self.release("1")
        self.run_install("--from-dir", d)

        self.assertEqual(self.program("centurion"), "centurion-1")
        self.assertEqual(self.program("centuriond"), "centuriond-1")
        self.assertEqual(self.program("centurion-explorer"), "explorer-1")
        self.assertEqual(os.readlink(os.path.join(self.home, "current")), "versions/1")
        self.assertEqual(
            os.readlink(os.path.join(self.home, "bin", "centurion")),
            "../current/centurion/bin/centurion",
        )
        self.assertTrue(os.access(os.path.join(self.home, "bin", "centurion-update"), os.X_OK))
        self.assertTrue(os.path.isdir(os.path.join(self.home, "data")))
        with open(os.path.join(self.home, "config.toml")) as f:
            self.assertIn('idle_exit = "5m"', f.read())

        m = self.manifest()
        self.assertEqual(m["format"], 1)
        self.assertEqual(m["release"], "1")
        self.assertEqual(m["previous_release"], "")
        self.assertEqual(m["platform"], PLATFORM)
        self.assertEqual(m["home"], self.home)
        self.assertEqual(m["source"], f"dir:{d}")
        self.assertEqual(
            {c["name"]: c["bin"] for c in m["components"]},
            {"centurion": ["centurion", "centuriond"], "centurion-explorer": ["centurion-explorer"]},
        )
        for c in m["components"]:
            self.assertEqual(c["sha256"], sha256(os.path.join(d, c["file"])))

    def test_reinstall_keeps_config(self):
        d = self.release("1")
        self.run_install("--from-dir", d)
        config = os.path.join(self.home, "config.toml")
        with open(config, "w") as f:
            f.write("# mine\n")
        result = self.run_install("--from-dir", d)
        self.assertIn("already installed", result.stderr)
        with open(config) as f:
            self.assertEqual(f.read(), "# mine\n")
        self.assertEqual(self.program("centurion"), "centurion-1")

    def test_update_moves_to_new_release_and_keeps_previous(self):
        self.run_install("--from-dir", self.release("1"))
        d2 = self.release("2")
        # centurion-update fetches from the recorded source; point it at d2.
        m = os.path.join(self.home, "manifest.json")
        with open(m) as f:
            text = f.read()
        with open(m, "w") as f:
            f.write(text.replace(self.release_dir("1"), d2))

        result = self.run_update()
        self.assertIn("moved from release 1 to 2", result.stderr)
        self.assertEqual(self.program("centurion"), "centurion-2")
        self.assertEqual(self.manifest()["previous_release"], "1")
        self.assertEqual(sorted(os.listdir(os.path.join(self.home, "versions"))), ["1", "2"])

    def test_third_release_prunes_the_oldest_and_moving_back_reuses_the_kept_one(self):
        self.run_install("--from-dir", self.release("1"))
        self.run_install("--from-dir", self.release("2"))
        self.run_install("--from-dir", self.release("3"))
        self.assertEqual(sorted(os.listdir(os.path.join(self.home, "versions"))), ["2", "3"])

        result = self.run_install("--from-dir", self.release_dir("2"), "--release", "2")
        self.assertIn("already unpacked", result.stderr)
        self.assertEqual(self.program("centurion"), "centurion-2")
        self.assertEqual(self.manifest()["previous_release"], "3")

    def test_check_reports_without_changing(self):
        self.run_install("--from-dir", self.release("1"))
        result = self.run_install("--check", "--from-dir", self.release("2"))
        self.assertIn("release 2 is available (installed: 1)", result.stderr)
        self.assertEqual(self.program("centurion"), "centurion-1")
        result = self.run_update("--check")
        self.assertIn("release 1 is installed and up to date", result.stderr)

    def test_checksum_mismatch_installs_nothing(self):
        result = self.run_install("--from-dir", self.release("1", corrupt=True), check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("checksum mismatch", result.stderr)
        self.assertFalse(os.path.lexists(os.path.join(self.home, "current")))
        self.assertFalse(os.path.exists(os.path.join(self.home, "manifest.json")))
        self.assertEqual(os.listdir(os.path.join(self.home, "versions")), [])

    def test_failed_update_leaves_the_installed_release(self):
        self.run_install("--from-dir", self.release("1"))
        result = self.run_install("--from-dir", self.release("2", corrupt=True), check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(self.program("centurion"), "centurion-1")
        self.assertEqual(self.manifest()["release"], "1")

    def test_platform_without_assets_is_refused(self):
        result = self.run_install("--from-dir", self.release("1", platform="other-arch"), check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(f"has nothing for {PLATFORM}", result.stderr)

    def test_unsafe_asset_name_is_refused(self):
        line = f"asset evil 1 {PLATFORM} locusipse/evil v1 ../evil.tar.gz {'0' * 64}"
        result = self.run_install("--from-dir", self.release("1", extra_line=line), check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("unsafe asset line", result.stderr)

    def test_a_program_not_installed_here_is_never_replaced(self):
        os.makedirs(os.path.join(self.home, "bin"))
        mine = os.path.join(self.home, "bin", "centurion")
        with open(mine, "w") as f:
            f.write("mine\n")
        result = self.run_install("--from-dir", self.release("1"), check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("was not installed here", result.stderr)
        with open(mine) as f:
            self.assertEqual(f.read(), "mine\n")

    def test_uninstall_keeps_data_and_config(self):
        self.run_install("--from-dir", self.release("1"))
        with open(os.path.join(self.home, "data", "centurion.db"), "w") as f:
            f.write("db")
        self.run_install("--uninstall")
        self.assertEqual(sorted(os.listdir(self.home)), ["config.toml", "data"])

    def test_modify_path_adds_one_line(self):
        self.env["PATH"] = os.environ["PATH"]
        d = self.release("1")
        self.run_install("--from-dir", d, "--modify-path")
        self.run_install("--from-dir", d, "--modify-path")
        with open(os.path.join(self.tmp, "home", ".zshrc")) as f:
            self.assertEqual(f.read().count(f'export PATH="{self.home}/bin:$PATH"'), 1)

    def redirect_source(self, old_dir, new_dir):
        """Point the installed manifest's source at another release directory,
        as if that release had been published at the same place."""
        m = os.path.join(self.home, "manifest.json")
        with open(m) as f:
            text = f.read()
        with open(m, "w") as f:
            f.write(text.replace(old_dir, new_dir))

    def write_sum(self, d, file, digest):
        path = os.path.join(d, "SHA256SUMS")
        with open(path) as f:
            lines = [l for l in f.read().splitlines() if not l.endswith(f"  {file}")]
        if digest:
            lines.append(f"{digest}  {file}")
        with open(path, "w") as f:
            f.write("\n".join(lines) + "\n")

    def test_bootstrap_refuses_a_program_whose_checksum_does_not_match(self):
        d = self.release("1")
        self.write_sum(d, f"centurion-update-{program.host_platform()}", "0" * 64)
        result = self.run_install("--from-dir", d, check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("checksum mismatch for centurion-update-", result.stderr)
        self.assertFalse(os.path.exists(self.home))

    def test_bootstrap_refuses_a_program_with_no_checksum(self):
        d = self.release("1")
        self.write_sum(d, f"centurion-update-{program.host_platform()}", None)
        result = self.run_install("--from-dir", d, check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("SHA256SUMS lists no centurion-update-", result.stderr)
        self.assertFalse(os.path.exists(self.home))

    def test_update_replaces_the_program_with_the_releases_copy(self):
        d1 = self.release("1")
        self.run_install("--from-dir", d1)
        update = os.path.join(self.home, "bin", "centurion-update")
        self.assertEqual(subprocess.run([update, "--version"], capture_output=True,
                                        text=True).stdout.strip(), "test")
        d2 = self.release("2", version="test-2")
        self.redirect_source(d1, d2)

        result = self.run_update()
        self.assertIn("replaced centurion-update with the copy in release 2", result.stderr)
        self.assertIn("moved from release 1 to 2", result.stderr)
        self.assertEqual(subprocess.run([update, "--version"], capture_output=True,
                                        text=True).stdout.strip(), "test-2")
        self.assertEqual(self.program("centurion"), "centurion-2")

    def test_a_shell_installation_is_updated_by_the_program(self):
        d1 = self.release("1", legacy=True)
        self.run_install("--from-dir", d1, script=LEGACY_INSTALL)
        update = os.path.join(self.home, "bin", "centurion-update")
        with open(update, "rb") as f:
            self.assertTrue(f.read().startswith(b"#!/bin/sh"))
        d2 = self.release("2")
        self.redirect_source(d1, d2)

        # The shell's centurion-update runs the new install.sh, the bootstrap.
        result = self.run_update()
        self.assertIn("moved from release 1 to 2", result.stderr)
        with open(update, "rb") as f:
            self.assertFalse(f.read().startswith(b"#!"))
        m = self.manifest()
        self.assertEqual((m["format"], m["release"], m["previous_release"]), (1, "2", "1"))
        self.assertEqual(self.program("centurion"), "centurion-2")

    def test_a_second_run_is_refused_while_the_lock_is_held(self):
        import fcntl
        self.run_install("--from-dir", self.release("1"))
        with open(os.path.join(self.home, ".lock"), "w") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            result = self.run_install("--from-dir", self.release("2"), check=False)
        self.assertEqual(result.returncode, 3)
        self.assertIn("another install or update is running", result.stderr)
        self.assertEqual(self.program("centurion"), "centurion-1")

    def test_staging_left_by_an_earlier_run_is_removed(self):
        self.run_install("--from-dir", self.release("1"))
        left = os.path.join(self.home, "versions", ".staging-2-12345")
        os.makedirs(os.path.join(left, "centurion"))
        self.run_install("--from-dir", self.release("2"))
        self.assertEqual(sorted(os.listdir(os.path.join(self.home, "versions"))), ["1", "2"])

    def test_share_entries_are_directories_that_keep_their_path_and_go_with_uninstall(self):
        entry = os.path.join(self.home, "share", "centurion")
        plugin = os.path.join(entry, "plugins", "centurion", "plugin.json")
        # Three releases: the first leaves versions/ with the third, so a
        # path resolved through a link into versions/ would break.
        for name in ("1", "2", "3"):
            self.run_install("--from-dir", self.release(
                name, share={"centurion/plugins/centurion/plugin.json": f"plugin {name}"}))
            self.assertTrue(os.path.isdir(entry))
            self.assertFalse(os.path.islink(entry))
            with open(plugin) as f:
                self.assertEqual(f.read(), f"plugin {name}\n")
            self.assertEqual(os.listdir(os.path.join(self.home, "share")), ["centurion"])
        self.assertEqual(
            {c["name"]: c["share"] for c in self.manifest()["components"]},
            {"centurion": ["centurion"], "centurion-explorer": []},
        )

        self.run_install("--uninstall")
        self.assertEqual(sorted(os.listdir(self.home)), ["config.toml", "data"])

    def test_an_archive_without_share_lists_an_empty_share(self):
        self.run_install("--from-dir", self.release("1"))
        self.assertFalse(os.path.exists(os.path.join(self.home, "share")))
        for c in self.manifest()["components"]:
            self.assertEqual(c["share"], [])

    def test_a_share_entry_not_installed_here_is_never_replaced(self):
        os.makedirs(os.path.join(self.home, "share"))
        mine = os.path.join(self.home, "share", "centurion")
        with open(mine, "w") as f:
            f.write("mine\n")
        result = self.run_install("--from-dir", self.release("1", share={"centurion/x": "x"}),
                                  check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("was not installed here", result.stderr)
        self.assertFalse(os.path.lexists(os.path.join(self.home, "current")))
        self.assertFalse(os.path.lexists(os.path.join(self.home, "bin")))
        with open(mine) as f:
            self.assertEqual(f.read(), "mine\n")

    def release_dir(self, name):
        return os.path.join(self.tmp, f"release-{name}")


if __name__ == "__main__":
    unittest.main()
