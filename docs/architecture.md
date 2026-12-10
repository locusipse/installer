# Installer architecture

The installer is one POSIX shell script, [install.sh](../install.sh), and the
release manifest it reads. It has no runtime dependency beyond a shell and
standard tools, because it runs before anything else is installed. What it
does is in [spec.md](spec.md); why is in the [ADRs](adr/README.md).

## Parts

```mermaid
flowchart LR
  user["user: gh api … | sh<br/>or centurion-update"] --> script["install.sh"]
  script -->|"release.txt (latest or vNAME)"| inst["locusipse/installer releases"]
  script -->|"one archive per component"| comp["locusipse/centurion and<br/>centurion-explorer releases"]
  script --> home["~/.centurion<br/>versions/, current, bin/,<br/>manifest.json, config.toml"]
  home -->|"bin/centurion-update"| user
  cli["centurion"] -->|"starts on demand (ADR-0026)"| daemon["centuriond"]
  explorer["centurion-explorer"] -->|"starts on demand, holds"| daemon
  home -.->|"programs on PATH"| cli
  home -.-> explorer
```

`install.sh` reaches GitHub only through `fetch`. `fetch` takes a
repository, a tag (empty for the latest release) and a file name, and copies
from `--from-dir`, downloads with an authenticated `gh`, or downloads a
public release URL with `curl`, in that order. Moving the repositories from
private to public therefore changes which branch of `fetch` runs, not the
script.

## Install flow

```mermaid
sequenceDiagram
  participant S as install.sh
  participant G as GitHub releases
  participant H as ~/.centurion
  S->>G: release.txt (latest or vNAME)
  S->>S: check format, names, sha256s; select this platform
  alt versions/NAME/.complete exists
    S->>S: skip downloads
  else
    loop each component
      S->>G: archive
      S->>S: verify sha256 (mismatch: remove staging, stop)
      S->>H: unpack into versions/.staging-NAME-pid/component
    end
    S->>H: write .complete, rename staging to versions/NAME
  end
  S->>H: check bin/ for clashes, then current -> versions/NAME
  S->>H: relink bin/, rewrite centurion-update
  S->>H: config.toml if missing, data/
  S->>H: manifest.json (write, then rename)
  S->>H: remove releases other than current and previous
```

Nothing under `current`, `bin/` or `manifest.json` changes until every
archive of the new release has been verified and unpacked. A run that dies
partway leaves a `.staging-*` directory, which the next run of the same
release removes, and an unchanged installation.

## Update flow

`centurion-update` is written by `install.sh` from a here-document, so it
needs no separate download. It reads `source` from `manifest.json`, gets
that source's latest `install.sh` (a release asset, or the file in the
`--from-dir` directory), and runs it with `--home` set to its own
installation and any options it was given. The new script, not the old one,
decides how to install the new release, so a later format change only needs
the latest `install.sh` to read the older layout.

## Building a release

The `make` targets in [release/](../release/README.md) produce what
`install.sh` consumes
([ADR-0002](adr/0002-releases-are-built-locally-on-the-owners-mac.md)):

```mermaid
flowchart LR
  tags["pushed tags:<br/>centurion vX, explorer vY"] --> src["source.sh<br/>fresh clones in build/src"]
  src --> mac["build-centurion.sh<br/>on the Mac: darwin-arm64"]
  src --> lin["build-centurion.sh in the toolchain image:<br/>linux-arm64, linux-x86_64 (Rosetta)"]
  src --> exp["build-explorer.sh<br/>one JS build, Node.js per platform"]
  mac --> dist["build/dist/RELEASE/*.tar.gz"]
  lin --> dist
  exp --> dist
  dist --> man["manifest.sh<br/>release.txt, install.sh, SHA256SUMS"]
  man --> pub["publish.sh (dry run unless PUBLISH=1)<br/>archives to each component's release,<br/>release.txt to the installer's"]
```

## Tests

[tests/test_install.py](../tests/test_install.py) builds fake releases in a
temporary directory and drives `install.sh` and `centurion-update` with
`--from-dir` and `CENTURION_PLATFORM`, so nothing is downloaded.
[tests/test_release.py](../tests/test_release.py) runs `manifest.sh`, the
`publish.sh` dry run against a stub `gh` and a local git origin, and the
Explorer launcher, without building or publishing. `make check` runs both and
`shellcheck` over every script. The build scripts themselves are checked
only by `shellcheck` until the first real build.
