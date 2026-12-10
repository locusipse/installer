# installer

Installs Centurion and Centurion Explorer into `~/.centurion` from pinned
releases with one command, and updates them with another
(`centurion-update`). It is one POSIX shell script, its release manifest and
tests, and the `make` targets that build and publish releases from the
owner's Mac. It holds no product code and does not manage the daemon. This
repository is private.

## Status

Status (2026-12-09): `install.sh`, `centurion-update` and both manifest
formats are built and tested against local releases (`--from-dir`). The
`make` targets that build and publish releases are written but have not
been run, so there are no published releases yet. Reading `config.toml` and
`CENTURION_HOME` in the components, the on-demand daemon and
`centurion self update` are not built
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

Until then, to try the script on a local release, see
[the release manifest](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md#the-release-manifest-releasetxt) and run
`sh install.sh --from-dir <dir>`.

## Layout

| Path | What it holds |
|---|---|
| [install.sh](install.sh) | The installer, and the `centurion-update` script it writes |
| [release/](release/README.md) | `make` targets and scripts that build and publish a release from the owner's Mac |
| [tests/](tests/test_install.py) | Tests against fake local releases |

## Documentation

| Document | What it covers |
|---|---|
| [Spec](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md) | Options, layout, both manifests, `config.toml`, updating, what is not built yet |
| [Architecture](https://github.com/locusipse/products/blob/main/utilities/installer/architecture/architecture.md) | How the script works, with diagrams |
| [Decisions](https://github.com/locusipse/products/blob/main/utilities/installer/adrs/README.md) | Why choices were made |
| [Cutting a release](release/README.md) | Building and publishing a release: targets, pins, toolchain image |
| [AGENTS.md](AGENTS.md) | Rules and routing for agents and people working here; read it first |
