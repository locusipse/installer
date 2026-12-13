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
