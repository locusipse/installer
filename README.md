# installer

Installs Centurion and Centurion Explorer into `~/.centurion` with one
command, and keeps them up to date with another. This repository is private.

```sh
gh auth login    # once; the repositories are private for now
gh api -H 'Accept: application/vnd.github.raw' \
  repos/locusipse/installer/contents/install.sh | sh
export PATH="$HOME/.centurion/bin:$PATH"
centurion-update            # later: move to the latest release
```

There are no published releases yet. To try the script on a local release,
see [docs/spec.md](docs/spec.md#the-release-manifest-releasetxt) and run
`sh install.sh --from-dir <dir>`.

| Path | What it holds |
|---|---|
| [install.sh](install.sh) | The installer, and the `centurion-update` script it writes |
| [docs/spec.md](docs/spec.md) | Options, layout, both manifests, what is not built yet |
| [docs/architecture.md](docs/architecture.md) | How the script works, with diagrams |
| [docs/adr/](docs/adr/README.md) | Decisions |
| [release/](release/README.md) | `make` targets and scripts that build and publish a release from the owner's Mac |
| [tests/](tests/test_install.py) | Tests against fake local releases |

Agents and people working here read [AGENTS.md](AGENTS.md) first.
