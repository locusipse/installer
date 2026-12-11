"""Builds centurion-update once per test run, outside the source tree, and
names the platform it runs on, as install.sh does. Standard library only."""
import atexit
import os
import platform as _platform
import shutil
import subprocess
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
_BUILD = tempfile.mkdtemp(prefix="installer-program-")
atexit.register(shutil.rmtree, _BUILD, ignore_errors=True)
_built = {}


def build(version="test"):
    """Build the program with VERSION set as main.version; return its path."""
    if version not in _built:
        out = os.path.join(_BUILD, f"centurion-update-{version}")
        subprocess.run(
            ["go", "build", "-trimpath", "-ldflags", f"-X main.version={version}",
             "-o", out, "./cmd/centurion-update"],
            cwd=ROOT, check=True, env=dict(os.environ, CGO_ENABLED="0"),
        )
        _built[version] = out
    return _built[version]


def host_platform():
    """This machine's platform name, as install.sh works it out."""
    system = {"Darwin": "darwin", "Linux": "linux"}[_platform.system()]
    machine = {"arm64": "arm64", "aarch64": "arm64", "x86_64": "x86_64",
               "amd64": "x86_64"}[_platform.machine().lower()]
    return f"{system}-{machine}"
