# installer

This repository is public. See [Contributing](CONTRIBUTING.md) and the [MIT license](LICENSE).

Installs Centurion, Centurion Explorer, Forma and Forma Explorer into
`~/.centurion` from pinned releases, and updates them. One Go program,
`centurion-update`, also the command `ctrn`; a POSIX shell bootstrap,
`install.sh`, that fetches it; their tests; and the `make` targets that build
and publish releases. No product code: the release scripts call each
component's own build.

Follow [project-standards](https://github.com/locusipse/project-standards).
## Context routing table

| If the work is about… | Read first |
|---|---|
| What is here, and the install command | [README.md](README.md) |
| Platforms and component versions in each release | [Changelog](CHANGELOG.md) |
| What the installer does: installing, updating, options, uninstalling | [README.md](README.md) |
| The `release.txt`, `manifest.json` and `config.toml` formats | [internal/release/](internal/release/), [internal/manifest/](internal/manifest/), [internal/install/](internal/install/install.go) |
| How it works: fetch order, install and update flows, tests | [Installation transaction](internal/install/install.go) |
| Building and publishing a release: targets, pins, toolchain image, where archives go | [release/README.md](release/README.md) |
| The program's code: entry point, packages, unit tests | [cmd/centurion-update/](cmd/centurion-update/main.go), [internal/](internal/); the packages are listed in [README.md](README.md#layout) |
| Go rules: layout, errors, tests, the gate | [project-standards' Go guide](https://github.com/locusipse/project-standards/blob/main/go/README.md) |
| End-to-end tests and the frozen shell installer they update from | [tests/](tests/test_install.py), [tests/legacy/install.sh](tests/legacy/install.sh) |
| The on-demand daemon, idle retirement and holds | [Centurion](https://github.com/locusipse/centurion) |
| Git, writing and agent-guide rules | [project-standards/general](https://github.com/locusipse/project-standards/tree/main/general) |
| Contribution and licensing | [Contributing](CONTRIBUTING.md), [License](LICENSE) |

Register every new top-level directory or document in this table.

## Rules

- **The program does the work; the bootstrap only fetches it**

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
- **Public downloads.** Verify that a new installation and update work
  without GitHub credentials. Keep release publishing authenticated.
- **The installer doesn't manage the daemon.** Lifecycle belongs to the
  engine and Centurion, whose on-demand daemon starts when a command needs
  it and retires by itself when idle.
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
