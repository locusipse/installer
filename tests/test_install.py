"""Tests for install.sh and the centurion-update script it writes.

Each test builds fake releases (tar.gz archives with a bin/ directory and a
release.txt) in a temporary directory and installs them with --from-dir, so
nothing is downloaded. Standard library only.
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

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
INSTALL = os.path.join(ROOT, "install.sh")
PLATFORM = "testos-testarch"


def archive(path, programs):
    """Write a tar.gz holding bin/<name> for each program, each a script that
    prints its name and the release."""
    with tarfile.open(path, "w:gz") as tar:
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

    def release(self, name, platform=PLATFORM, corrupt=False, extra_line=None):
        """Build a release directory for release NAME and return its path."""
        d = os.path.join(self.tmp, f"release-{name}")
        os.makedirs(d)
        shutil.copy(INSTALL, os.path.join(d, "install.sh"))
        lines = ["# test release", "format 1", f"release {name}"]
        components = {
            "centurion": {"centurion": f"centurion-{name}", "centuriond": f"centuriond-{name}"},
            "centurion-explorer": {"centurion-explorer": f"explorer-{name}"},
        }
        for component, programs in components.items():
            file = f"{component}-{name}-{platform}.tar.gz"
            archive(os.path.join(d, file), programs)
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
        return d

    def run_install(self, *args, check=True):
        result = subprocess.run(
            ["sh", INSTALL, "--home", self.home, *args],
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

    def release_dir(self, name):
        return os.path.join(self.tmp, f"release-{name}")


if __name__ == "__main__":
    unittest.main()
