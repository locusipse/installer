# installer

Installs Centurion and Centurion Explorer into `~/.centurion` from pinned
releases, and updates them. A Go program, `centurion-update`, a POSIX
shell bootstrap, `install.sh`, that fetches it, their tests, and the `make`
targets that build and publish releases. No product code: the release
scripts call each component's own build.

Follow [project-standards](https://github.com/locusipse/project-standards).
The [workspace guide](https://github.com/locusipse/workspace/blob/main/AGENTS.md)
also applies. This guide adds only what is specific to this repository.

## Context routing table

| If the work is about… | Read first |
|---|---|
| What is here, and the install command | [README.md](README.md) |
| Platforms and component versions in each release | [Changelog](CHANGELOG.md) |
| What the installer does: options, layout, `release.txt`, `manifest.json`, `config.toml`, updating, what is not built yet | [the spec](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md), in products |
| How it works: fetch order, install and update flows, tests | [the architecture](https://github.com/locusipse/products/blob/main/utilities/installer/architecture/architecture.md), in products |
| Why it is shaped this way | [the ADR index](https://github.com/locusipse/products/blob/main/utilities/installer/adrs/README.md), in products (`installer-NNNN`) |
| Building and publishing a release: targets, pins, toolchain image, where archives go | [release/README.md](release/README.md) |
| The program's code: entry point, packages, unit tests | [cmd/centurion-update/](cmd/centurion-update/main.go), [internal/](internal/); the packages are listed in [README.md](README.md#layout) |
| Go rules: layout, errors, tests, the gate | [project-standards' Go guide](https://github.com/locusipse/project-standards/blob/main/go/README.md) |
| End-to-end tests and the frozen shell installer they update from | [tests/](tests/test_install.py), [tests/legacy/install.sh](tests/legacy/install.sh) |
| The on-demand daemon, idle retirement and holds | [centurion-engine ADR-0026](https://github.com/locusipse/products/blob/main/centurion/adrs/centurion-engine-0026-on-demand-daemon-and-idle-retirement.md) (not decided here) |
| Why Centurion exists, for whom and in what order | [Centurion PRD](https://github.com/locusipse/products/blob/main/centurion/prd.md) (private; link, never copy) |
| Raising a need or handing off work | [Centurion's inbox](https://github.com/locusipse/products/tree/main/centurion/inbox), per [the inbox pattern](https://github.com/locusipse/project-standards/blob/main/general/inbox.md) |
| Git, writing and agent-guide rules | [project-standards/general](https://github.com/locusipse/project-standards/tree/main/general) |

Register every new top-level directory or document in this table.

## Owning product

Centurion owns this repository. Priorities go to Centurion's inbox in the
products repository, not into this repository's docs.

## Rules

- **The program does the work; the bootstrap only fetches it**
  ([ADR 0003](https://github.com/locusipse/products/blob/main/utilities/installer/adrs/installer-0003-a-go-program-installs-and-updates-fetched-by-a-bootstrap-script.md)).
  `install.sh` works out the platform, downloads `centurion-update-<platform>`
  and `SHA256SUMS`, refuses a program whose checksum is missing or wrong,
  and runs `centurion-update install`. Anything more goes in the program.
- **POSIX sh only** in `install.sh`: no bash features, and nothing on the
  target machine beyond a shell, `uname`, `awk`, `sha256sum` or `shasum`,
  and `gh` or `curl`. `shellcheck -s sh` must pass.
- **Go follows project-standards' Go guide**: standard library only, a
  static binary (`CGO_ENABLED=0`), `cmd/` and `internal/`, errors wrapped,
  every network call and child process with a deadline. `make go-check` is
  the gate.
- **An install is a transaction.** It holds the lock on the home directory,
  removes staging left by an earlier run, and checks every archive and
  every `bin/` and `share/` name before it changes anything outside
  staging (each `share/` entry is copied beside its slot as
  `share/.<name>.new` before the switch); a later failure puts back
  `current`, the `bin/` links, the `share/` entries and `manifest.json`.
  A change that adds a step after the switch adds it to the putting back,
  with a test.
- **Verify before changing.** Every archive is checked against its SHA-256
  and unpacked before `current`, `bin/`, `share/` or `manifest.json` changes. A failed
  install leaves the previous one working.
- **Never touch what isn't ours.** `config.toml` is written once.
  `data/` is never written or removed. A `bin/` or `share/` entry the
  installer did not create is never replaced: a `share/` entry is ours
  when `manifest.json` lists it or it is a link into `../current/`.
- **Private until the owner says otherwise.** Every repository stays private
  until an open-source readiness audit. Downloads go through an
  authenticated `gh`; the public curl path must keep working for later, but
  never publish anything publicly.
- **The installer doesn't manage the daemon.** Lifecycle belongs to the
  engine and Centurion (engine ADR-0026).
- **Formats are versioned.** A change to `release.txt` or `manifest.json`
  that an older reader can't follow bumps its `format` (a new optional
  field an older reader ignores, such as a component's `share`, does not), and the latest
  program reads every older installed layout, including installations the
  shell installer made ([tests/legacy/install.sh](tests/legacy/install.sh)
  stays as it was).
- **Builds and publishing need the owner's go-ahead.** `make
  toolchain-image`, `dist-*`, `release` and `release-publish PUBLISH=1` take
  the owner's Mac or change GitHub; run them only when the owner says so in
  the session. `make release-doctor` and the publish dry run are always
  safe.
- **Every pin lives in `release/versions.env`**, with its SHA-256 where there
  is a download.
- **Tests never download.** They build fake releases and use `--from-dir`
  and `CENTURION_PLATFORM`; Go tests serve GitHub from `httptest`. The
  end-to-end tests build the program from this tree (with `go`) into a
  temporary directory. Only `make go-check` fetches staticcheck, at the
  version `release/versions.env` pins.

## Workflow

Follow [git.md](https://github.com/locusipse/project-standards/blob/main/general/git.md):
branch by intent, never commit to `main` after the initial commit, open
draft pull requests, and the owner merges. Sign off every commit
(`git commit -s`).

Before reporting work done, run `make check` (the Go gate, shellcheck and
the end-to-end tests).
For a change to the release scripts, also run `make release-doctor`.
