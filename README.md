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
export PATH="$HOME/.centurion/bin:$PATH"
centurion-update            # later: move to the latest release
```

Until then, to try it on a local release, see
[the release manifest](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md#the-release-manifest-releasetxt) and run
`sh install.sh --from-dir <dir>`; the directory needs
`centurion-update-<platform>` and `SHA256SUMS` beside `release.txt`.

## Local Explorer commands

Build the optional command with `make build-ctrn`. Place `build/ctrn` on PATH
as `ctrn`. To add the Centurion shortcut, put a second copy named
`centurion` in a separate user command directory ahead of the installation
on PATH. Leave the original in `~/.centurion/bin`. The shortcut forwards
other arguments to that program, respecting `CENTURION_HOME`. Forma's
`explorer` subcommand uses `ctrn` and the invoking Forma binary.

- `ctrn check` checks the Centurion installer release without applying it.
- `ctrn update` runs the existing updater. Standalone Forma, local workspace builds and the optional ctrn command are maintained separately.
- `centurion explorer` and `ctrn centurion explorer` open Centurion Explorer.
- `forma explorer [project]` and `ctrn forma explorer [project]` open Forma Explorer.
- `ctrn explorer [project]` opens both.
- `ctrn centurion run list` forwards arguments to the installed Centurion CLI.
  Use `ctrn cli` or `ctrn centurion-cli` for unconditional forwarding, including
  commands that share a name with a shortcut.
- `ctrn forma lint` forwards to Forma. The command uses `CTRN_FORMA_BIN`
  when set, then `$CENTURION_HOME/bin/forma`, then a standalone Forma on PATH.

### Inspect and stop local services

`ctrn ps` lists the daemon for the selected database and the Explorers launched
by ctrn, including custom ports. The countdown shows when the service can
exit if it stays idle. Status uses the daemon's join-only status command and
private Unix sockets under `~/.config/ctrn/control`. It makes no HTTP requests,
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

Optional settings live in `~/.config/ctrn/config.json`. Use absolute paths.
The following example uses the current Centurion Explorer workspace build
with Node on PATH. Omit `centurionServer` to use the packaged launcher.
The installed server and viewer must support idle shutdown.

```json
{
  "centurionServer": "/path/to/centurion-explorer/dist/server.js",
  "centurionPort": 4319,
  "formaProject": "/path/to/project",
  "formaPort": 7457
}
```

The default ports are 4317 and 7457. An explicit Forma path takes priority
over a graph in the working directory or its ancestors, then the fallback
project. A local server override uses the default Centurion home data files.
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
