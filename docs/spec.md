# Installer specification

What the installer does, as built on this branch. Why it is shaped this way
is in the [ADRs](adr/README.md). How it works inside is in
[architecture.md](architecture.md).

Status (2026-12-08): `install.sh`, `centurion-update` and both manifest
formats are built and tested against local releases (`--from-dir`). There are
no published releases yet: centurion and centurion-explorer do not build
release archives, and this repository has no release workflow. See
[What is not built yet](#what-is-not-built-yet).

## Installing

While the repositories are private, the GitHub CLI fetches everything. Sign
in once with `gh auth login`, then:

```sh
gh api -H 'Accept: application/vnd.github.raw' \
  repos/locusipse/installer/contents/install.sh | sh
```

Pass options after `sh -s --`, for example `| sh -s -- --modify-path`. When
the repositories become public, the same script works with curl alone:

```sh
curl -fsSL https://github.com/locusipse/installer/releases/latest/download/install.sh | sh
```

Without an authenticated `gh`, the script falls back to curl and public
release URLs, so nothing in it changes when the repositories are made public.

| Option | Effect |
|---|---|
| `--home DIR` | Install into `DIR` (absolute). Default: `$CENTURION_HOME`, else `~/.centurion`. |
| `--release NAME` | Install release `NAME` (tag `vNAME` of this repository) instead of the latest. |
| `--from-dir DIR` | Read `release.txt`, the archives and `install.sh` from `DIR` instead of GitHub. For testing and local builds. |
| `--modify-path` | Append `export PATH="DIR/bin:$PATH"` to the shell's startup file (`.zshrc`, `.bashrc` or `.profile`) once. Without it, the script only prints that line. |
| `--check` | Say whether a different release is available. Changes nothing. |
| `--uninstall` | Stop the daemon if the CLI can, remove the programs, `versions/`, `current` and `manifest.json`. Keep `data/` and `config.toml`. |

The script needs only a POSIX shell, `tar`, `awk`, `sed`, `sha256sum` or
`shasum`, and `gh` or `curl`. Supported platforms: `darwin-arm64`,
`darwin-x86_64`, `linux-arm64` and `linux-x86_64`, as far as a release ships
archives for them.

## Updating

Every install writes `DIR/bin/centurion-update`. It reads the source recorded
in `manifest.json`, fetches the latest `install.sh` from there (the
installer's latest release, or the same `--from-dir` directory) and runs it on
the same directory:

| Command | Effect |
|---|---|
| `centurion-update` | Move to the latest release. |
| `centurion-update --release NAME` | Move to release `NAME`, newer or older. |
| `centurion-update --check` | Report the installed and the available release. |

An update downloads and verifies every archive before it changes anything.
A failed download, a checksum mismatch or a bad archive leaves the installed
release in place. The release before the current one is kept, so moving back
to it needs no download. Older releases are removed. `config.toml` and
`data/` are never touched.

## Layout

```
~/.centurion/
  bin/                  on PATH: one symlink per program, plus centurion-update
    centurion   -> ../current/centurion/bin/centurion
    centuriond  -> ../current/centurion/bin/centuriond
    centurion-explorer -> ../current/centurion-explorer/bin/centurion-explorer
    centurion-update    a small script, rewritten by every install
  current -> versions/<release>
  versions/
    <release>/          one directory per component, as its archive unpacked
      centurion/bin/...
      centurion-explorer/bin/...   (and its bundled Node.js runtime)
      .complete         written last; a release without it is never used
    <previous release>/
  manifest.json         what is installed (see below)
  config.toml           written once, never overwritten
  data/
    centurion.db        the default database
    centurion.db.sock, .serve.lock, .serve.log   the daemon's, beside it
```

`bin/` entries the installer did not create are never replaced: an install
that would clash with one fails before it changes anything.

## The release manifest: `release.txt`

Each installer release (tag `v<release>`) carries `release.txt` and
`install.sh` as assets. `release.txt` is line-based so that a POSIX shell
can read it without `jq`:

```
# Comments and blank lines are ignored.
format 1
release 2026.12.0
asset centurion          0.2.0 darwin-arm64 locusipse/centurion          v0.2.0 centurion-0.2.0-darwin-arm64.tar.gz          <sha256>
asset centurion-explorer 0.1.0 darwin-arm64 locusipse/centurion-explorer v0.1.0 centurion-explorer-0.1.0-darwin-arm64.tar.gz <sha256>
```

The first non-comment line must be `format 1`. An `asset` line has seven
fields: component, version, platform, repository (`owner/name`), tag, file
name and lowercase hex SHA-256. Component, version, tag and file use only
letters, digits and `. _ + -` and don't start with a dot. The archive is a
gzipped tar whose top level holds `bin/`. Every file in `bin/` becomes a
program on `PATH`. Two components may not ship programs of the same name, and
none may ship `centurion-update`.

## The installed manifest: `manifest.json`

Written last on every install, replacing the previous one in one rename:

```json
{
  "format": 1,
  "home": "/Users/me/.centurion",
  "release": "2026.12.0",
  "previous_release": "2026.11.1",
  "platform": "darwin-arm64",
  "source": "github:locusipse/installer",
  "installed_at": "2026-12-08T21:00:00Z",
  "components": [
    {"name": "centurion", "version": "0.2.0", "repo": "locusipse/centurion",
     "tag": "v0.2.0", "file": "centurion-0.2.0-darwin-arm64.tar.gz",
     "sha256": "…", "bin": ["centurion", "centuriond"]}
  ]
}
```

`source` is `github:<owner>/<name>` or `dir:<absolute path>`.
`previous_release` is empty after a first install. Other programs, such as a
future `centurion self update`, may read this file but never write it.

## `config.toml`

Written on the first install only:

```toml
[daemon]
idle_exit = "5m"                 # on-demand centuriond cooldown
database = "data/centurion.db"   # relative to the home directory

[explorer]
port = 4317
```

The installer only writes this file. The programs read it. See
[What is not built yet](#what-is-not-built-yet).

## The daemon, which the installer does not manage

The installer never starts, stops or registers a daemon, except that
`--uninstall` asks `centurion serve stop` first. `centurion` starts
`centuriond` on demand, and `centuriond` retires after `idle_exit` with
nothing to do. Running work, armed timers and holds keep it up, and Explorer
takes a hold while a browser is connected. All of this is
[centurion-engine ADR-0026](https://github.com/locusipse/centurion-engine/blob/master/docs/adr/0026-on-demand-daemon-and-idle-retirement.md)
and Centurion's roadmap step 4b.

## What is not built yet

- **Release archives** of centurion (`centurion`, `centuriond`) and
  centurion-explorer (a launcher plus a bundled Node.js runtime) for each
  platform, built by a release workflow in each repository.
- **A release workflow here** that writes `release.txt` from those releases
  and publishes it with `install.sh`.
- **Reading `config.toml` and `CENTURION_HOME`** in `centurion`,
  `centuriond` and Explorer, so that all three default to
  `~/.centurion/data/centurion.db`.
- **The on-demand daemon** itself (engine ADR-0026, proposed) and Explorer
  starting and holding it.
- **`centurion self update`**, which would run `centurion-update`.
