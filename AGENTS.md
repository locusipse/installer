# installer

Installs Centurion and Centurion Explorer into `~/.centurion` from pinned
releases, and updates them. One POSIX shell script, its release manifest
and its tests, and the `make` targets that build and publish releases. No
product code: the release scripts call each component's own build.

Follow [project-standards](https://github.com/locusipse/project-standards).
The [workspace guide](https://github.com/locusipse/workspace/blob/main/AGENTS.md)
also applies. This guide adds only what is specific to this repository.

## Context routing table

| If the work is about… | Read first |
|---|---|
| What is here, and the install command | [README.md](README.md) |
| What the script does: options, layout, `release.txt`, `manifest.json`, `config.toml`, updating, what is not built yet | [the spec](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md), in products |
| How it works: fetch order, install and update flows, tests | [the architecture](https://github.com/locusipse/products/blob/main/utilities/installer/architecture/architecture.md), in products |
| Why it is shaped this way | [the ADR index](https://github.com/locusipse/products/blob/main/utilities/installer/adrs/README.md), in products (`installer-NNNN`) |
| Building and publishing a release: targets, pins, toolchain image, where archives go | [release/README.md](release/README.md) |
| The on-demand daemon, idle retirement and holds | [centurion-engine ADR-0026](https://github.com/locusipse/products/blob/main/centurion/adrs/centurion-engine-0026-on-demand-daemon-and-idle-retirement.md) (not decided here) |
| Why Centurion exists, for whom and in what order | [Centurion PRD](https://github.com/locusipse/products/blob/main/centurion/prd.md) (private; link, never copy) |
| Raising a need or handing off work | [Centurion's inbox](https://github.com/locusipse/products/tree/main/centurion/inbox), per [the inbox pattern](https://github.com/locusipse/project-standards/blob/main/general/inbox.md) |
| Git, writing and agent-guide rules | [project-standards/general](https://github.com/locusipse/project-standards/tree/main/general) |

Register every new top-level directory or document in this table.

## Owning product

Centurion owns this repository. Priorities go to Centurion's inbox in the
products repository, not into this repository's docs.

## Rules

- **POSIX sh only** in `install.sh`: no bash features, and nothing on the
  target machine beyond a shell, `tar`, `awk`, `sed`, `sha256sum` or
  `shasum`, and `gh` or `curl`. `shellcheck -s sh` must pass.
- **Verify before changing.** Every archive is checked against its SHA-256
  and unpacked before `current`, `bin/` or `manifest.json` changes. A failed
  install leaves the previous one working.
- **Never touch what isn't ours.** `config.toml` is written once.
  `data/` is never written or removed. A `bin/` entry the installer did not
  create is never replaced.
- **Private until the owner says otherwise.** Every repository stays private
  until an open-source readiness audit. Downloads go through an
  authenticated `gh`; the public curl path must keep working for later, but
  never publish anything publicly.
- **The installer doesn't manage the daemon.** Lifecycle belongs to the
  engine and Centurion (engine ADR-0026).
- **Formats are versioned.** A change to `release.txt` or `manifest.json`
  that an older reader can't follow bumps its `format`, and the latest
  `install.sh` reads every older installed layout.
- **Builds and publishing need the owner's go-ahead.** `make
  toolchain-image`, `dist-*`, `release` and `release-publish PUBLISH=1` take
  the owner's Mac or change GitHub; run them only when the owner says so in
  the session. `make release-doctor` and the publish dry run are always
  safe.
- **Every pin lives in `release/versions.env`**, with its SHA-256 where there
  is a download.
- **Tests never download.** They build fake releases and use `--from-dir`
  and `CENTURION_PLATFORM`.

## Workflow

Follow [git.md](https://github.com/locusipse/project-standards/blob/main/general/git.md):
branch by intent, never commit to `main` after the initial commit, open
draft pull requests, and the owner merges. Sign off every commit
(`git commit -s`).

Before reporting work done, run `make check` (shellcheck and the tests).
For a change to the release scripts, also run `make release-doctor`.
