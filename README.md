# installer

Install and update Centurion, its daemon, Centurion Explorer, Forma and
Forma Explorer with one public command, `ctrn`. A unified release includes
the updater in that executable. The default installation keeps a regular
file at `~/.local/bin/ctrn` and all private programs under `~/.centurion`.

## Install and update

After a unified release has been published, use the bootstrap to install
it. Run this bootstrap once if your current `ctrn` forwards updates to an
older installer that cannot read the Forma Explorer version in the new
manifest. Subsequent upgrades use `ctrn update`. Private releases require
GitHub CLI authentication.

```sh
gh auth login
gh api -H 'Accept: application/vnd.github.raw' \
  repos/locusipse/installer/contents/install.sh | sh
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

## Local builds with a legacy base release

For development before the first unified release, start with a base installation of
Centurion, including the bundled Explorer Node runtime. Build Forma with
`make build-explorer` and Centurion Explorer with `npm run build` in their
respective checkouts. From this checkout, run

```sh
make build-ctrn
build/ctrn install-local --forma ../forma/bin/forma --explorer ../centurion-explorer
export PATH="$HOME/.local/bin:$PATH"
ctrn centurion version
ctrn forma --help
ctrn ps
```

The installer writes a regular executable at `~/.local/bin/ctrn`. Keep the
private `~/.centurion/bin` off PATH. Local tools are staged under
`~/.centurion/tools/build-*`. The private `tools/current` link selects the
active build. The installer copies the built Explorer assets and installed
production dependencies from its lockfile. Running Explorer uses the base
release's Node runtime and needs no checkout. Use trusted build inputs.
With a custom home, set `CENTURION_HOME` at installation and at runtime.

For a previous standalone setup, let the servers exit or run
`ctrn stop explorer` first. Back up the previous standalone executables
outside PATH. The installer refuses to overwrite unrelated files. Migrate
any required ports to `~/.centurion/ctrn.json` and register your projects.
Leave out the old `centurionServer` override to use the local installation.

Until the first unified release, repeat these steps for local build updates.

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
| [internal/ctrn/](internal/ctrn/) | CLI forwarding, Explorer launch, project registry and process controls |
| [internal/](internal/) | The program: `install` (the transaction, linking each archive's `bin/` programs into the home and copying its `share/` entries there as directories), `release` (`release.txt`, `SHA256SUMS`), `manifest` (`manifest.json`), `fetch` (directory and GitHub downloads), `archive` (safe unpacking), `atomicfile`, `cli`; unit tests beside each |
| [install.sh](install.sh) | The bootstrap: downloads the program, checks its checksum, runs `centurion-update install` |
| [release/](release/README.md) | `make` targets and scripts that build and publish a release from the owner's Mac |
| [tests/](tests/test_install.py) | End-to-end tests of the bootstrap and the built program against fake local releases; [tests/legacy/install.sh](tests/legacy/install.sh) is the shell installer as it was, to test updating its installations |

## Documentation

| Document | What it covers |
|---|---|
| [Spec](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md) | Options, layout, both manifests, `config.toml`, updating, what is not built yet |
| [Architecture](https://github.com/locusipse/products/blob/main/utilities/installer/architecture/architecture.md) | How the installer works, with diagrams |
| [Decisions](https://github.com/locusipse/products/blob/main/utilities/installer/adrs/README.md) | Why choices were made |
| [Cutting a release](release/README.md) | Building and publishing a release: targets, pins, toolchain image |
| [AGENTS.md](AGENTS.md) | Rules and routing for agents and people working here; read it first |
