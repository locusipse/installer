# Architecture decision records

An ADR records a decision about the layout, the manifests, what the script
depends on or how releases are fetched.

| ADR | Title | Status |
|---|---|---|
| [0001](0001-one-shell-script-installs-a-pinned-release-into-centurion-home.md) | One shell script installs a pinned release into `~/.centurion` | Proposed |
| [0002](0002-releases-are-built-locally-on-the-owners-mac.md) | Releases are built locally on the owner's Mac, per component | Proposed |

The daemon's on-demand start, idle retirement and holds are decided in
[centurion-engine ADR-0026](https://github.com/locusipse/centurion-engine/blob/master/docs/adr/0026-on-demand-daemon-and-idle-retirement.md),
not here.
