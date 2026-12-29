# installer

Install and update Centurion, its daemon, Centurion Explorer, Forma and
Forma Explorer with one public command, `ctrn`. A unified release includes
the updater in that executable. The default installation keeps a regular
file at `~/.local/bin/ctrn` and all private programs under `~/.centurion`.

## Install and update

The latest release here, 2026.12.3, installs Centurion 0.3.0, Centurion
Explorer 0.3.1, Forma 0.2.0 and Forma Explorer 0.1.0. Newer versions are on the
release pages of [Centurion](https://github.com/locusipse/centurion/releases),
[Centurion Explorer](https://github.com/locusipse/centurion-explorer/releases)
and [Forma](https://github.com/locusipse/forma/releases), which holds Forma
Explorer.

Install on Apple silicon macOS or Linux arm64 or x86_64. Downloads are public.
The bootstrap needs curl and either shasum or sha256sum. On Linux, Centurion
links the system's libcurl, 7.85.0 or later with HTTPS: `libcurl4` on Debian
and Ubuntu, `libcurl` on Fedora and RHEL.

```sh
curl -fsSL https://github.com/locusipse/installer/releases/latest/download/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
ctrn check
ctrn update
```

`ctrn check` reads the available manifest and compares component versions.
It leaves running services, idle timers and the installed files alone.
`ctrn update` verifies and stages the release before switching the components
and replacing the private updater and public command. The release includes
the CLI and daemon together, the private Node runtime with Centurion Explorer,
and Forma Explorer embedded in Forma. The project registry, project folders,
configuration and databases remain in place.

Existing processes continue with their loaded code. Use `ctrn ps` and let
them exit, or use `ctrn stop --all` when idle, then `ctrn explorer` to start
the new versions. To select a specific unified release, use
`ctrn update --release RELEASE`. A legacy release cannot replace a unified
installation. For offline testing, give `--from-dir DIR` to the bootstrap
or either command. That directory becomes the update source after installation.

For the first upgrade from a local build, the installer recognizes the
public command by comparing it to the private copy under `tools/current`.
A release takes precedence over the previous local builds. Explicit
development overrides still apply. An existing public file that has been
changed independently is left in place and the update fails.

## Options and uninstalling

`install.sh` takes these options after `sh -s --` when piped. `ctrn check` and
`ctrn update` take `--home`, `--release` and `--from-dir`, and `ctrn update`
also takes `--modify-path`.

| Option | Effect |
| --- | --- |
| `--home DIR` | Use `DIR`, an absolute path, instead of `$CENTURION_HOME` or `~/.centurion` |
| `--release NAME` | Install this release instead of the latest |
| `--from-dir DIR` | Read the release from `DIR` |
| `--modify-path` | Add the command's directory to `PATH` in the shell's startup file |
| `--check` | Say whether a different release is available and change nothing |
| `--uninstall` | Remove the installed programs, keeping `data/` and `config.toml` |

With a custom home, set `CENTURION_HOME` to it both at installation and at
runtime. Without it at installation, `ctrn` is put in `DIR/commands` instead of
`~/.local/bin`. To uninstall:

```sh
curl -fsSL https://github.com/locusipse/installer/releases/latest/download/install.sh | sh -s -- --uninstall
```

## Local builds on an older installation

`ctrn install-local --forma FILE --explorer DIR`, built with `make build-ctrn`,
works only on a home whose installed release is 2026.12.1 or earlier. On a home
with release 2026.12.2 or later it refuses; use `ctrn update`.

## Product commands

- `ctrn centurion explorer` opens Centurion Explorer.
- `ctrn forma explorer [path]` opens Forma Explorer.
- `ctrn explorer [path]` opens both.
- `ctrn centurion run list` forwards arguments to the installed Centurion CLI.
  Use `ctrn cli` or `ctrn centurion-cli` for unconditional forwarding.
- `ctrn forma lint` forwards to Forma. `CTRN_FORMA_BIN` overrides the managed
  binary. Standalone installations also support a private bin or PATH lookup.

### Register and load Forma projects

```sh
ctrn forma projects add game-engine /path/to/project
ctrn forma projects default game-engine
ctrn forma projects list
ctrn forma explorer --project game-engine
ctrn explorer --project game-engine
ctrn forma --project game-engine lint
ctrn forma projects remove game-engine
```

Registration stores a name and an absolute path in
`~/.centurion/forma-projects.json`. Pass the project directory or its
`graph` folder. Removing a registration leaves project files intact.
An explicit path or `--project` takes precedence over directory discovery.
Without either, Explorer searches the working directory and its parents
before using the registered default, then the legacy `formaProject` setting.
A missing registered folder is reported to the caller. To use a second
project while one is running, pass `--port` to `ctrn forma explorer`.

### Inspect and stop local services

`ctrn ps` lists the daemon for the selected database and the Explorers launched
by ctrn, including custom ports. The countdown shows when the service can
exit if it stays idle. Status uses the daemon's join-only status command and
private Unix sockets under `~/.centurion/run/ctrn/control`. It makes no HTTP requests,
starts no services and leaves the countdown alone. Older Explorer builds
without control sockets must be updated and relaunched to use these commands.

| Command | Stops |
| --- | --- |
| `ctrn stop forma` | Forma Explorer |
| `ctrn stop explorer` | Both Explorers, leaving the daemon running |
| `ctrn stop centurion` | Centurion Explorer and the selected daemon |
| `ctrn stop --all` | Both Explorers and the selected daemon |

The daemon is selected using `EXPLORER_CENTURION_DATABASE` when set,
otherwise the Centurion CLI defaults apply. Use the same environment as at
launch. An idle daemon can still have a workflow waiting for input. Before
stopping a daemon, ctrn checks for unfinished runs, active work, timers,
requests and holds. It refuses an unsafe or unknown state. Append `--force`
to `stop centurion` or `stop --all` only if you intend to interrupt work.
The final status check and stop are separate CLI calls. Avoid submitting
new work during shutdown. Forwarded CLI commands such as `ctrn cli serve stop`
use the CLI's own behavior and bypass these checks.

Explorer commands print loopback URLs. Use `--no-open` before a project
to skip the browser or `--port N` to select a port for one product.
Repeat a command to reopen the same session. A conflicting listener or
different project requires another port. No login job is created.

Optional settings live in `~/.centurion/ctrn.json`. Use absolute paths.
To override the default ports (4317 and 7457), use

```json
{
  "centurionPort": 4319,
  "formaPort": 7457
}
```

For development, set `centurionServer` to an absolute path to a built
`dist/server.js` to use a checkout with Node on PATH.
For a custom database, set `EXPLORER_CENTURION_DATABASE` and the matching
`EXPLORER_CENTURION_STORE`.

## Layout

| Path | What it holds |
|---|---|
| [cmd/centurion-update/](cmd/centurion-update/main.go) | Release entry point for the private updater and public command |
| [cmd/ctrn/](cmd/ctrn/main.go) | Entry point that `make build-ctrn` builds, for local builds on an older installation |
| [internal/ctrn/](internal/ctrn/) | CLI forwarding, Explorer launch, project registry and process controls |
| [internal/](internal/) | The program: `install` (the transaction, linking each archive's `bin/` programs into the home and copying its `share/` entries there as directories), `release` (`release.txt`, `SHA256SUMS`), `manifest` (`manifest.json`), `fetch` (directory and GitHub downloads), `archive` (safe unpacking), `atomicfile`, `cli`; unit tests beside each |
| [install.sh](install.sh) | The bootstrap: downloads the program, checks its checksum, runs `centurion-update install` |
| [release/](release/README.md) | `make` targets and scripts that build and publish a release from the owner's Mac |
| [tests/](tests/test_install.py) | End-to-end tests of the bootstrap and the built program against fake local releases; [tests/legacy/install.sh](tests/legacy/install.sh) is the shell installer as it was, to test updating its installations |

## Documentation

| Document | What it covers |
|---|---|
| [Cutting a release](release/README.md) | Building and publishing a release: targets, pins, toolchain image |
| [AGENTS.md](AGENTS.md) | Rules and routing for agents and people working here; read it first |

## License

[MIT](LICENSE).
