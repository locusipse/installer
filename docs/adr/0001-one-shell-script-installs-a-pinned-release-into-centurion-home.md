# ADR 0001 — One shell script installs a pinned release into `~/.centurion`

**Status** · Proposed (2026-12-08). The owner chose the default directory,
`~/.centurion/bin`, the curl-style install, an update script, a bundled
Node.js runtime for Explorer, a 5-minute daemon cooldown and keeping every
repository private until an open-source readiness audit.

## Context

Centurion is several programs from several private repositories: the
`centurion` CLI and `centuriond` from centurion, and Explorer, a Node.js
service, from centurion-explorer. A user should get all of them, configured
to work together, with one command, and keep them up to date with another.
No repository owns that today, and none of the product repositories should:
installation spans them.

The `centurion` CLI starts `centuriond` on demand, and the daemon retires
when idle. Explorer can start it too and keeps it up while a browser is
connected
([centurion-engine ADR-0026](https://github.com/locusipse/centurion-engine/blob/master/docs/adr/0026-on-demand-daemon-and-idle-retirement.md)).
They find each other through one default database path, so the install
layout is part of that contract.

The repositories are private until an audit; public downloads come later.

## Decision

1. **A separate repository, `installer`,** owns the install script, the
   release manifest and the layout. It holds no product code, and the
   programs' own release archives are built in their repositories.
2. **One POSIX shell script, `install.sh`,** with no dependencies beyond a
   shell, `tar`, `awk`, `sed`, a SHA-256 tool and `gh` or `curl`. It is run
   by piping it to `sh`.
3. **Home is `~/.centurion`,** overridable with `CENTURION_HOME` or
   `--home`. Programs are symlinked into `~/.centurion/bin`, which the user
   puts on `PATH`; the script edits a startup file only with
   `--modify-path`.
4. **A release is pinned by a manifest.** Each installer release publishes
   `release.txt`: for every component and platform, the repository, tag,
   file and SHA-256. A release is installed whole or not at all, and every
   archive is verified before anything is unpacked.
5. **Releases sit side by side** under `versions/`, with `current` pointing
   at one. An update is a symlink switch; the previous release is kept for
   moving back without a download.
6. **The installation records itself** in `manifest.json`. That is what
   `centurion-update` reads to find its source and what other tools read to
   know what is installed.
7. **Updating is the same script.** `bin/centurion-update` fetches the
   latest `install.sh` from the recorded source and runs it on the
   installation.
8. **Private first.** Downloads go through an authenticated GitHub CLI when
   there is one, and public release URLs otherwise. Making the repositories
   public needs no change to the script.
9. **The installer doesn't manage the daemon.** On-demand start, idle
   retirement and holds live in the engine and Centurion. The installer
   writes the default database path and the 5-minute cooldown into
   `config.toml` once.

## Consequences

- The release manifest is plain text and not JSON, so that the script
  needs no JSON parser. It writes `manifest.json` itself and reads back
  only two fields, which it wrote on lines of a fixed shape.
- Each component's release must ship a gzipped tar with a top-level `bin/`
  for each supported platform. Explorer's archive carries its own Node.js
  runtime, so a user needs nothing else installed.
- A user of the private repositories must have `gh` signed in to an account
  that can read them.
- Two releases' worth of disk is used after the first update.
- `config.toml` is the user's after the first install. A later release that
  needs a new setting must have a default in the programs, not rely on the
  file.

## Alternatives considered

1. **Homebrew, apt and other package managers.** They are the right way to
   reach many users later, and each can install the same archives. But they
   need public downloads, and one each per platform. Deferred.
2. **A JSON release manifest.** It would need `jq` or Python on the target
   machine, or a fragile parser in shell. Rejected for the release
   manifest; the installed manifest is JSON because programs read it.
3. **An installer binary** (Go, Zig). Robust parsing and no shell quirks,
   but it has to be built and downloaded per platform before anything else,
   and needs its own bootstrap script anyway. Rejected for now.
4. **Installing into `/usr/local` or `~/.local`.** Shared directories mix
   our files with others', so uninstalling and moving between releases get
   harder. Rejected in favour of one directory the user can delete.
5. **Explorer with the system's Node.js.** Smaller archives, but the user
   must install a specific Node.js version first. Rejected by the owner.
