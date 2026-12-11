"""Tests for the release scripts under release/ that need no build: the
manifest, the dry run of publishing, and the Explorer launcher.

Nothing is built, downloaded or published. Archives are fake, `gh` is a
stub on PATH that logs its calls, and the installer repository is a copy in
a temporary directory with a local bare repository as its origin.
Standard library only.
"""
import io
import os
import shutil
import subprocess
import tarfile
import tempfile
import textwrap
import unittest

import program

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

FAKE_GH = """#!/bin/sh
printf '%s\\n' "$*" >>"$FAKE_GH_LOG"
case "$1 $2" in
"auth status") exit 0 ;;
"api repos/"*) exit 0 ;;
"release view")
	[ -n "${FAKE_GH_EXISTING:-}" ] || exit 1
	case "$*" in *--json*) printf '%s\\n' $FAKE_GH_EXISTING ;; esac
	exit 0 ;;
"release download")
	while [ $# -gt 0 ]; do
		case $1 in -p) name=$2; shift 2 ;; -D) dir=$2; shift 2 ;; *) shift ;; esac
	done
	if [ -f "${FAKE_GH_SAME_DIR:-/nonexistent}/$name" ]; then
		cp "$FAKE_GH_SAME_DIR/$name" "$dir/$name"
	else
		printf 'different\\n' >"$dir/$name"
	fi
	exit 0 ;;
esac
exit 0
"""


def fake_archive(path, programs):
    with tarfile.open(path, "w:gz") as tar:
        for name in programs:
            data = f"#!/bin/sh\necho {name}\n".encode()
            info = tarfile.TarInfo(f"bin/{name}")
            info.size = len(data)
            info.mode = 0o755
            tar.addfile(info, io.BytesIO(data))


def git(cwd, *args):
    subprocess.run(["git", *args], cwd=cwd, check=True, capture_output=True)


class ReleaseTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="release-test-")
        # A copy of the installer with a local origin, so publish.sh's git
        # checks run without the network.
        self.repo = os.path.join(self.tmp, "installer")
        os.makedirs(self.repo)
        shutil.copytree(os.path.join(ROOT, "release"), os.path.join(self.repo, "release"))
        shutil.copy(os.path.join(ROOT, "install.sh"), self.repo)
        origin = os.path.join(self.tmp, "origin.git")
        git(self.tmp, "init", "-q", "--bare", origin)
        git(self.repo, "init", "-q", "-b", "main")
        git(self.repo, "add", "-A")
        git(self.repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid",
            "commit", "-q", "-m", "copy")
        git(self.repo, "remote", "add", "origin", origin)
        git(self.repo, "push", "-q", "origin", "main")

        self.bin = os.path.join(self.tmp, "bin")
        os.makedirs(self.bin)
        gh = os.path.join(self.bin, "gh")
        with open(gh, "w") as f:
            f.write(FAKE_GH)
        os.chmod(gh, 0o755)
        self.log = os.path.join(self.tmp, "gh.log")
        self.env = dict(os.environ)
        self.env["PATH"] = self.bin + os.pathsep + os.environ["PATH"]
        self.env["FAKE_GH_LOG"] = self.log
        self.env.pop("PUBLISH", None)

        self.dist = os.path.join(self.tmp, "dist")
        os.makedirs(self.dist)
        for platform in ("darwin-arm64", "linux-arm64", "linux-x86_64"):
            fake_archive(os.path.join(self.dist, f"centurion-0.2.0-{platform}.tar.gz"),
                         ["centurion", "centuriond"])
            fake_archive(os.path.join(self.dist, f"centurion-explorer-0.1.0-{platform}.tar.gz"),
                         ["centurion-explorer"])
            # The installer program: the real one for this machine, so the
            # release installs; a stand-in for the others.
            prog = os.path.join(self.dist, f"centurion-update-{platform}")
            if platform == program.host_platform():
                shutil.copy(program.build(), prog)
            else:
                with open(prog, "w") as f:
                    f.write(f"stand-in for {platform}\n")

    def tearDown(self):
        shutil.rmtree(self.tmp)

    def script(self, name, *args, check=True):
        result = subprocess.run(
            ["sh", os.path.join(self.repo, "release", name), *args],
            env=self.env, capture_output=True, text=True,
        )
        if check and result.returncode != 0:
            self.fail(f"{name} {args} failed:\n{result.stderr}")
        return result

    def gh_calls(self):
        if not os.path.exists(self.log):
            return []
        with open(self.log) as f:
            return f.read().splitlines()

    def test_manifest_lists_every_archive_and_installs(self):
        self.script("manifest.sh", "2026.12.0", self.dist)
        with open(os.path.join(self.dist, "release.txt")) as f:
            lines = [l for l in f.read().splitlines() if not l.startswith("#")]
        self.assertEqual(lines[:2], ["format 1", "release 2026.12.0"])
        assets = sorted(l.split()[1:7] for l in lines if l.startswith("asset "))
        self.assertIn(["centurion", "0.2.0", "linux-x86_64", "locusipse/centurion", "v0.2.0",
                       "centurion-0.2.0-linux-x86_64.tar.gz"], assets)
        self.assertIn(["centurion-explorer", "0.1.0", "darwin-arm64",
                       "locusipse/centurion-explorer", "v0.1.0",
                       "centurion-explorer-0.1.0-darwin-arm64.tar.gz"], assets)
        self.assertEqual(len(assets), 6)
        for name in ("install.sh", "SHA256SUMS"):
            self.assertTrue(os.path.exists(os.path.join(self.dist, name)))
        with open(os.path.join(self.dist, "SHA256SUMS")) as f:
            summed = {l.split()[1] for l in f.read().splitlines()}
        for platform in ("darwin-arm64", "linux-arm64", "linux-x86_64"):
            self.assertIn(f"centurion-update-{platform}", summed)

        # The directory is a complete release for install.sh.
        home = os.path.join(self.tmp, "home", ".centurion")
        env = dict(self.env, CENTURION_PLATFORM="linux-arm64", HOME=os.path.join(self.tmp, "home"),
                   PATH=os.path.join(home, "bin") + os.pathsep + self.env["PATH"])
        subprocess.run(["sh", os.path.join(self.dist, "install.sh"), "--from-dir", self.dist],
                       env=env, check=True, capture_output=True)
        self.assertEqual(sorted(os.listdir(os.path.join(home, "bin"))),
                         ["centurion", "centurion-explorer", "centurion-update", "centuriond"])

    def test_manifest_refuses_a_release_without_the_program(self):
        os.unlink(os.path.join(self.dist, "centurion-update-linux-x86_64"))
        result = self.script("manifest.sh", "2026.12.0", self.dist, check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("no centurion-update-linux-x86_64", result.stderr)

    def test_manifest_refuses_an_unknown_archive(self):
        fake_archive(os.path.join(self.dist, "other-1.0-linux-arm64.tar.gz"), ["other"])
        result = self.script("manifest.sh", "2026.12.0", self.dist, check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("not a component archive", result.stderr)

    def test_publish_dry_run_creates_nothing_and_says_what_it_would_do(self):
        self.script("manifest.sh", "2026.12.0", self.dist)
        result = self.script("publish.sh", "2026.12.0", self.dist)
        self.assertIn("dry run: nothing was changed", result.stderr)
        would = [l for l in result.stderr.splitlines() if l.startswith("would run:")]
        self.assertEqual(len(would), 3)
        self.assertTrue(any("release create v0.2.0 -R locusipse/centurion --verify-tag" in l for l in would))
        self.assertTrue(any("release create v0.1.0 -R locusipse/centurion-explorer --verify-tag" in l
                            for l in would))
        installer = [l for l in would if "release create v2026.12.0 -R locusipse/installer --target" in l]
        self.assertEqual(len(installer), 1)
        for platform in ("darwin-arm64", "linux-arm64", "linux-x86_64"):
            self.assertIn(f"centurion-update-{platform}", installer[0])
        # The stub saw only reads.
        for call in self.gh_calls():
            self.assertFalse(call.startswith(("release create", "release upload")), call)

    def test_publish_never_replaces_a_different_published_asset(self):
        self.script("manifest.sh", "2026.12.0", self.dist)
        self.env["FAKE_GH_EXISTING"] = "centurion-0.2.0-darwin-arm64.tar.gz"
        result = self.script("publish.sh", "2026.12.0", self.dist, check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("already has a different centurion-0.2.0-darwin-arm64.tar.gz", result.stderr)

    def test_publish_uploads_only_what_is_missing(self):
        self.script("manifest.sh", "2026.12.0", self.dist)
        self.env["FAKE_GH_EXISTING"] = "centurion-0.2.0-darwin-arm64.tar.gz"
        self.env["FAKE_GH_SAME_DIR"] = self.dist
        result = self.script("publish.sh", "2026.12.0", self.dist)
        uploads = [l for l in result.stderr.splitlines()
                   if l.startswith("would run: gh release upload v0.2.0")]
        self.assertEqual(len(uploads), 1)
        self.assertNotIn("darwin-arm64", uploads[0])
        self.assertIn("centurion-0.2.0-linux-arm64.tar.gz", uploads[0])

    def test_publish_refuses_an_unpushed_installer_commit(self):
        self.script("manifest.sh", "2026.12.0", self.dist)
        with open(os.path.join(self.repo, "NOTE"), "w") as f:
            f.write("x\n")
        git(self.repo, "add", "NOTE")
        git(self.repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid",
            "commit", "-q", "-m", "local")
        result = self.script("publish.sh", "2026.12.0", self.dist, check=False)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("is not pushed", result.stderr)

    def test_explorer_launcher_defaults_to_centurion_home(self):
        root = os.path.join(self.tmp, "explorer")
        os.makedirs(os.path.join(root, "bin"))
        os.makedirs(os.path.join(root, "node", "bin"))
        launcher = os.path.join(root, "bin", "centurion-explorer")
        shutil.copy(os.path.join(ROOT, "release", "explorer-launcher.sh"), launcher)
        node = os.path.join(root, "node", "bin", "node")
        with open(node, "w") as f:
            f.write('#!/bin/sh\necho "$PORT $EXPLORER_SOCKET $1"\n')
        os.chmod(node, 0o755)
        os.chmod(launcher, 0o755)
        home = os.path.join(self.tmp, "chome")
        os.makedirs(home)
        with open(os.path.join(home, "config.toml"), "w") as f:
            f.write(textwrap.dedent("""\
                [daemon]
                port = 1
                [explorer]
                port = 5123
                """))
        link_dir = os.path.join(self.tmp, "linkbin")
        os.makedirs(link_dir)
        os.symlink(launcher, os.path.join(link_dir, "centurion-explorer"))
        env = dict(os.environ, CENTURION_HOME=home)
        env.pop("PORT", None)
        env.pop("EXPLORER_SOCKET", None)
        out = subprocess.run([os.path.join(link_dir, "centurion-explorer")], env=env,
                             capture_output=True, text=True, check=True).stdout.split()
        self.assertEqual(out, ["5123", f"{home}/data/centurion.db.sock",
                               os.path.join(root, "app", "dist", "server.js")])


if __name__ == "__main__":
    unittest.main()
