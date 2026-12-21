# installer

Installs Centurion and Centurion Explorer into `~/.centurion` from pinned
releases with one command, and updates them with another
(`centurion-update`). It is a Go program, `centurion-update`, that
installs, updates and uninstalls; a short POSIX shell script, `install.sh`,
that downloads the program and checks its checksum; their tests; and the
`make` targets that build and publish releases from the owner's Mac. It
holds no product code and does not manage the daemon. This repository is
private.

## Status

Status (2026-12-13): the Go program, the bootstrap `install.sh` and both
manifest formats are built and tested against local releases
(`--from-dir`), including updating an installation the earlier shell
installer made. An archive may carry `share/`, whose entries are copied
into the home's `share/` as directories the installer owns, so their paths
stay valid across updates; and the Explorer launcher exports the database,
socket, daemon command and idle exit from `config.toml`. The `make` targets that build and
publish releases are written but have not been run, so there are no
published releases yet. `centurion self update` is not built
([What is not built yet](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md#what-is-not-built-yet)).

## Getting started

Once a release is published, while the repositories are private:

```sh
gh auth login    # once; the repositories are private for now
gh api -H 'Accept: application/vnd.github.raw' \
  repos/locusipse/installer/contents/install.sh | sh
"$HOME/.centurion/bin/centurion-update"  # update the base release
```

Until then, to try it on a local release, see
[the release manifest](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md#the-release-manifest-releasetxt) and run
`sh install.sh --from-dir <dir>`; the directory needs
`centurion-update-<platform>` and `SHA256SUMS` beside `release.txt`.

## Centralized local installation

Use `ctrn` as the single public command. Start with a base installation of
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

- `ctrn check` and `ctrn update` check and update the base release.
  Repeat the build and install steps above to update the local tools.
  Earlier local builds remain in the tools directory.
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
| [cmd/centurion-update/](cmd/centurion-update/main.go) | The program's entry point |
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
