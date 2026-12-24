"""Tests for the release scripts under release/ that need no build: the
manifest, the dry run of publishing, and the Explorer launcher.

Nothing is built, downloaded or published. Archives are fake, `gh` is a
stub on PATH that logs its calls, and the installer repository is a copy in
a temporary directory with a local bare repository as its origin.
Standard library only.
"""
import hashlib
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


# A cmake that builds nothing: `--install` copies the tree FAKE_INSTALL names
# into the prefix, the way the dist preset's install step would.
FAKE_CMAKE = """#!/bin/sh
while [ $# -gt 0 ]; do
	case $1 in --prefix) prefix=$2; shift 2 ;; *) shift ;; esac
done
if [ -n "${prefix:-}" ]; then
	mkdir -p "$prefix"
	cp -R "$FAKE_INSTALL/." "$prefix/"
fi
exit 0
"""

# The tools the Linux branch of build-centurion.sh runs on its programs.
FAKE_TOOL = "#!/bin/sh\nexit 0\n"

# The environment variables the Explorer launcher sets.
SETTINGS = ("PORT", "EXPLORER_CENTURION_DATABASE", "EXPLORER_SOCKET",
            "EXPLORER_DAEMON_COMMAND", "EXPLORER_DAEMON_IDLE_EXIT")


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

    def test_forma_release_build_and_manifest(self):
        src = os.path.join(self.tmp, "forma")
        viewer = os.path.join(self.tmp, "viewer")
        for folder in ("cmd", "internal/cli", "vendor", "schema"):
            os.makedirs(os.path.join(src, folder))
        for name in ("go.mod", "go.sum"):
            open(os.path.join(src, name), "w").close()
        os.makedirs(os.path.join(viewer, "dist"))
        for name in ("index.html", "prototype.js", "private.json"):
            with open(os.path.join(viewer, "dist", name), "w") as f:
                f.write(name)
        for tool, script in [("npm", "exit 0"), ("go", """
set -e
test "$CGO_ENABLED" = 0
test -s internal/cli/explorer_dist/index.html
test -s internal/cli/explorer_dist/prototype.js
test ! -e internal/cli/explorer_dist/private.json
case " $* " in *" -ldflags -X github.com/locusipse/forma/internal/cli.Version=1.1 "*) ;; *) echo "no version stamp: $*" >&2; exit 1 ;; esac
while [ "$1" != -o ]; do shift; done
echo "$GOOS-$GOARCH" > "$2"
chmod +x "$2"
""")]:
            path = os.path.join(self.bin, tool)
            with open(path, "w") as f:
                f.write("#!/bin/sh\n" + script)
            os.chmod(path, 0o755)
        platforms = ("darwin-arm64", "linux-arm64", "linux-x86_64")
        self.script("build-forma.sh", src, "v1.1", viewer, "v2.2", self.dist, *platforms)
        self.script("manifest.sh", "2026.12.0", self.dist)
        with open(os.path.join(self.dist, "release.txt")) as f:
            manifest = f.read()
        self.assertIn("forma-explorer 2.2\n", manifest)
        for platform in platforms:
            name = f"forma-1.1-{platform}.tar.gz"
            self.assertIn(f"asset forma 1.1 {platform} locusipse/forma v1.1 {name} ", manifest)
            with tarfile.open(os.path.join(self.dist, name)) as tar:
                self.assertEqual(tar.extractfile("bin/forma").read().decode().strip(),
                                 platform.replace("x86_64", "amd64"))
        result = self.script("publish.sh", "2026.12.0", self.dist)
        self.assertIn("release create v1.1 -R locusipse/forma --verify-tag", result.stderr)
        os.unlink(os.path.join(self.dist, name))
        result = self.script("manifest.sh", "2026.12.0", self.dist, check=False)
        self.assertNotEqual(result.returncode, 0)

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

    def build_centurion(self, files):
        """Run build-centurion.sh for linux-arm64 against a fake source tree
        and a cmake whose install step puts FILES (path to text) in the
        stage. Returns the result and the output directory."""
        stub = os.path.join(self.tmp, "stubs")
        os.makedirs(stub)
        for name, text in (("cmake", FAKE_CMAKE), ("llvm-strip", FAKE_TOOL), ("readelf", FAKE_TOOL)):
            path = os.path.join(stub, name)
            with open(path, "w") as f:
                f.write(text)
            os.chmod(path, 0o755)
        installed = os.path.join(self.tmp, "installed")
        for path, text in files.items():
            full = os.path.join(installed, path)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "w") as f:
                f.write(text)
            if path.startswith("bin/"):
                os.chmod(full, 0o755)
        src = os.path.join(self.tmp, "src")
        os.makedirs(src)
        out = os.path.join(self.tmp, "out")
        env = dict(self.env, PATH=stub + os.pathsep + self.env["PATH"], FAKE_INSTALL=installed)
        result = subprocess.run(
            ["sh", os.path.join(self.repo, "release", "build-centurion.sh"),
             src, "0.2.0", "linux-arm64", out],
            env=env, capture_output=True, text=True)
        return result, out

    def test_centurion_build_fails_without_centurion_or_centuriond(self):
        program = "#!/bin/sh\necho ok\n"
        for missing in ("centurion", "centuriond"):
            with self.subTest(missing=missing):
                shutil.rmtree(os.path.join(self.tmp, "stubs"), ignore_errors=True)
                shutil.rmtree(os.path.join(self.tmp, "installed"), ignore_errors=True)
                shutil.rmtree(os.path.join(self.tmp, "src"), ignore_errors=True)
                files = {f"bin/{n}": program for n in ("centurion", "centuriond") if n != missing}
                result, out = self.build_centurion(files)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(f"did not install bin/{missing}", result.stderr)
                self.assertEqual(os.listdir(out), [])

    def test_centurion_archive_carries_bin_and_share(self):
        program = "#!/bin/sh\necho ok\n"
        result, out = self.build_centurion({
            "bin/centurion": program, "bin/centuriond": program,
            "share/centurion/plugins/centurion/plugin.json": "{}\n",
        })
        self.assertEqual(result.returncode, 0, result.stderr)
        with tarfile.open(os.path.join(out, "centurion-0.2.0-linux-arm64.tar.gz")) as tar:
            names = {n.rstrip("/") for n in tar.getnames()}
        self.assertTrue({"bin/centurion", "bin/centuriond",
                         "share/centurion/plugins/centurion/plugin.json"} <= names, names)
        self.assertFalse([n for n in names if n.startswith("lib")])

    def test_centurion_archive_without_share_is_bin_only(self):
        program = "#!/bin/sh\necho ok\n"
        result, out = self.build_centurion({"bin/centurion": program, "bin/centuriond": program})
        self.assertEqual(result.returncode, 0, result.stderr)
        with tarfile.open(os.path.join(out, "centurion-0.2.0-linux-arm64.tar.gz")) as tar:
            self.assertEqual(sorted(n.rstrip("/") for n in tar.getnames()),
                             ["bin", "bin/centurion", "bin/centuriond"])

    def test_explorer_archive_has_no_appledouble_entries(self):
        """A file with an extended attribute must not make macOS tar add a
        ._ entry: in bin/ it would become a program on PATH."""
        probe = os.path.join(self.tmp, "probe")
        with open(probe, "w"):
            pass
        if subprocess.run(["xattr", "-w", "user.test", "1", probe],
                          capture_output=True).returncode != 0:
            self.skipTest("cannot set an extended attribute here")
        stub = os.path.join(self.tmp, "stubs")
        os.makedirs(stub)
        npm = os.path.join(stub, "npm")
        with open(npm, "w") as f:
            f.write('#!/bin/sh\n[ "$1 $2" = "run build" ] && mkdir -p dist && '
                    'echo js >dist/server.js\nexit 0\n')
        os.chmod(npm, 0o755)
        src = os.path.join(self.tmp, "explorer-src")
        os.makedirs(os.path.join(src, "src"))
        for name in ("package.json", "package-lock.json", "src/style.css"):
            with open(os.path.join(src, name), "w") as f:
                f.write("{}\n")
        # A Node.js "download" in the cache, pinned in this copy's versions.env.
        node_dir = os.path.join(self.tmp, "node-pkg", "node-v1.0.0-linux-arm64")
        os.makedirs(os.path.join(node_dir, "bin"))
        with open(os.path.join(node_dir, "bin", "node"), "w") as f:
            f.write("#!/bin/sh\n")
        with open(os.path.join(node_dir, "LICENSE"), "w") as f:
            f.write("license\n")
        cache = os.path.join(self.repo, "build", "cache")
        os.makedirs(cache)
        node_tgz = os.path.join(cache, "node-v1.0.0-linux-arm64.tar.gz")
        with tarfile.open(node_tgz, "w:gz") as tar:
            tar.add(os.path.join(self.tmp, "node-pkg", "node-v1.0.0-linux-arm64"),
                    arcname="node-v1.0.0-linux-arm64")
        with open(node_tgz, "rb") as f:
            digest = hashlib.sha256(f.read()).hexdigest()
        versions = os.path.join(self.repo, "release", "versions.env")
        with open(versions, "a") as f:
            f.write(f"NODE_VERSION=1.0.0\nNODE_SHA256_LINUX_ARM64={digest}\n")
        # Every file the build copies gets an extended attribute.
        for root, _, files in os.walk(src):
            for name in files:
                subprocess.run(["xattr", "-w", "user.test", "1", os.path.join(root, name)],
                               check=True)
        env = dict(self.env, PATH=stub + os.pathsep + self.env["PATH"])
        out = os.path.join(self.tmp, "explorer-out")
        subprocess.run(["sh", os.path.join(self.repo, "release", "build-explorer.sh"),
                        src, "0.1.0", out, "linux-arm64"],
                       env=env, check=True, capture_output=True, text=True)
        with tarfile.open(os.path.join(out, "centurion-explorer-0.1.0-linux-arm64.tar.gz")) as tar:
            names = [n.rstrip("/") for n in tar.getnames()]
        self.assertIn("bin/centurion-explorer", names)
        self.assertIn("app/dist/server.js", names)
        self.assertEqual([n for n in names if "/._" in n or n.startswith("._")], [])

    def launcher(self):
        """Install the launcher in a fake Explorer root whose node prints the
        environment the launcher built, and return a link to it, as the home's
        bin/ holds."""
        root = os.path.join(self.tmp, "explorer")
        os.makedirs(os.path.join(root, "bin"), exist_ok=True)
        os.makedirs(os.path.join(root, "node", "bin"), exist_ok=True)
        launcher = os.path.join(root, "bin", "centurion-explorer")
        shutil.copy(os.path.join(ROOT, "release", "explorer-launcher.sh"), launcher)
        node = os.path.join(root, "node", "bin", "node")
        with open(node, "w") as f:
            f.write("#!/bin/sh\n")
            for name in SETTINGS:
                f.write(f"printf '{name}=%s\\n' \"${{{name}-unset}}\"\n")
            f.write('echo "args=$*"\n')
        os.chmod(node, 0o755)
        os.chmod(launcher, 0o755)
        link_dir = os.path.join(self.tmp, "linkbin")
        os.makedirs(link_dir, exist_ok=True)
        link = os.path.join(link_dir, "centurion-explorer")
        if not os.path.islink(link):
            os.symlink(launcher, link)
        return root, link

    def run_launcher(self, home, **preset):
        root, link = self.launcher()
        env = dict(os.environ, CENTURION_HOME=home, **preset)
        for name in SETTINGS:
            if name not in preset:
                env.pop(name, None)
        out = subprocess.run([link, "serve"], env=env, capture_output=True, text=True,
                             check=True).stdout.splitlines()
        values = dict(line.split("=", 1) for line in out)
        self.assertEqual(values.pop("args"),
                         os.path.join(root, "app", "dist", "server.js") + " serve")
        return values

    def write_config(self, text):
        home = os.path.join(self.tmp, "chome")
        os.makedirs(home, exist_ok=True)
        config = os.path.join(home, "config.toml")
        if os.path.exists(config):
            os.unlink(config)
        if text is not None:
            with open(os.path.join(home, "config.toml"), "w") as f:
                f.write(textwrap.dedent(text))
        return home

    def test_explorer_launcher_exports_the_four_settings_from_config_toml(self):
        home = self.write_config("""\
            [explorer]
            port = 5123   # not the default

            [daemon] # the daemon
            idle_exit = "90s"          # cooldown
            database = "db/work.db"
            port = 1
            """)
        self.assertEqual(self.run_launcher(home), {
            "PORT": "5123",
            "EXPLORER_CENTURION_DATABASE": f"{home}/db/work.db",
            "EXPLORER_SOCKET": f"{home}/db/work.db.sock",
            "EXPLORER_DAEMON_COMMAND": f"{home}/bin/centuriond",
            "EXPLORER_DAEMON_IDLE_EXIT": "90s",
        })

    def test_explorer_launcher_keeps_an_absolute_database_path(self):
        home = self.write_config('[daemon]\ndatabase = "/var/lib/c/centurion.db"\n')
        values = self.run_launcher(home)
        self.assertEqual(values["EXPLORER_CENTURION_DATABASE"], "/var/lib/c/centurion.db")
        self.assertEqual(values["EXPLORER_SOCKET"], "/var/lib/c/centurion.db.sock")

    def test_explorer_launcher_defaults_without_config_toml(self):
        for text in (None, "[explorer]\n"):
            with self.subTest(config=text):
                home = self.write_config(text)
                self.assertEqual(self.run_launcher(home), {
                    "PORT": "4317",
                    "EXPLORER_CENTURION_DATABASE": f"{home}/data/centurion.db",
                    "EXPLORER_SOCKET": f"{home}/data/centurion.db.sock",
                    "EXPLORER_DAEMON_COMMAND": f"{home}/bin/centuriond",
                    "EXPLORER_DAEMON_IDLE_EXIT": "5m",
                })

    def test_explorer_launcher_keeps_what_is_already_set(self):
        home = self.write_config("""\
            [daemon]
            database = "db/work.db"
            idle_exit = "90s"
            [explorer]
            port = 5123
            """)
        preset = {
            "PORT": "9",
            "EXPLORER_CENTURION_DATABASE": "/p/c.db",
            "EXPLORER_SOCKET": "/p/s.sock",
            "EXPLORER_DAEMON_COMMAND": "/p/centuriond",
            "EXPLORER_DAEMON_IDLE_EXIT": "1h",
        }
        self.assertEqual(self.run_launcher(home, **preset), preset)

    def test_explorer_launcher_derives_the_socket_from_a_preset_database(self):
        home = self.write_config('[daemon]\ndatabase = "db/work.db"\n')
        values = self.run_launcher(home, EXPLORER_CENTURION_DATABASE="/p/c.db")
        self.assertEqual(values["EXPLORER_SOCKET"], "/p/c.db.sock")
        values = self.run_launcher(home, EXPLORER_SOCKET="/p/s.sock")
        self.assertEqual(values["EXPLORER_SOCKET"], "/p/s.sock")
        self.assertEqual(values["EXPLORER_CENTURION_DATABASE"], f"{home}/db/work.db")


    def make_remote_with_vendor_submodule(self):
        """Build bare remotes under tmp/remotes: owner/lib.git, whose
        vendor/x/ tree ships its own .gitattributes that makes a committed
        CRLF file show as modified after checkout, and owner/app.git, which
        has lib as a submodule. app is tagged v1.0.0. Returns the GIT_BASE."""
        remotes = os.path.join(self.tmp, "remotes")
        ident = ["-c", "user.name=t", "-c", "user.email=t@example.invalid"]

        def commit_all(path, message, *paths):
            git(path, "add", *(paths or ["-A"]))
            git(path, *ident, "commit", "-q", "-m", message)

        lib = os.path.join(self.tmp, "lib-work")
        os.makedirs(os.path.join(lib, "vendor", "x"))
        git(lib, "init", "-q", "-b", "main")
        with open(os.path.join(lib, "vendor", "x", "a.txt"), "wb") as f:
            f.write(b"one\r\ntwo\r\n")
        commit_all(lib, "vendored file with CRLF")
        # Added after the file, so the CRLF blob is stored as is; on checkout
        # `text eol=crlf` makes git see the file as changed.
        with open(os.path.join(lib, "vendor", "x", ".gitattributes"), "w") as f:
            f.write("*.txt text eol=crlf\n")
        # Only the attributes file is staged: `add -A` would run the new rule
        # over the CRLF file and store it with LF.
        commit_all(lib, "vendored attributes", "vendor/x/.gitattributes")
        os.makedirs(os.path.join(remotes, "owner"))
        git(self.tmp, "clone", "-q", "--bare", lib, os.path.join(remotes, "owner", "lib.git"))

        app = os.path.join(self.tmp, "app-work")
        os.makedirs(app)
        git(app, "init", "-q", "-b", "main")
        with open(os.path.join(app, "README"), "w") as f:
            f.write("app\n")
        commit_all(app, "app")
        # The submodule is added by a local path; git refuses the file
        # transport for submodules unless protocol.file.allow says so.
        git(app, "-c", "protocol.file.allow=always", "submodule", "add", "-q",
            os.path.join(remotes, "owner", "lib.git"), "extern/lib")
        commit_all(app, "add the submodule")
        git(app, *ident, "tag", "-a", "-m", "v1.0.0", "v1.0.0")
        git(self.tmp, "clone", "-q", "--bare", app, os.path.join(remotes, "owner", "app.git"))
        return "file://" + remotes + "/"

    def test_source_reuses_a_checkout_whose_submodule_ships_vendor_attributes(self):
        base = self.make_remote_with_vendor_submodule()
        env = dict(self.env, GIT_BASE=base,
                   GIT_CONFIG_COUNT="1", GIT_CONFIG_KEY_0="protocol.file.allow",
                   GIT_CONFIG_VALUE_0="always")
        dest = os.path.join(self.tmp, "src", "app-v1.0.0")
        argv = ["sh", os.path.join(self.repo, "release", "source.sh"), "owner/app", "v1.0.0", dest]
        first = subprocess.run(argv, env=env, capture_output=True, text=True)
        self.assertEqual(first.returncode, 0, first.stderr)
        self.assertEqual(first.stdout.strip(), dest)
        second = subprocess.run(argv, env=env, capture_output=True, text=True)
        self.assertEqual(second.returncode, 0, second.stderr)
        self.assertIn("reusing", second.stderr)
        self.assertEqual(second.stdout.strip(), dest)


if __name__ == "__main__":
    unittest.main()
