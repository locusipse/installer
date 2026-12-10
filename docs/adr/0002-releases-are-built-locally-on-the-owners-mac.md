# ADR 0002 — Releases are built locally on the owner's Mac, per component

**Status** · Proposed (2026-12-08). The owner chose local builds driven by
`make` over CI workflows and self-hosted runners for now, and that nothing
is built until the owner says so.

## Context

[ADR-0001](0001-one-shell-script-installs-a-pinned-release-into-centurion-home.md)
installs pinned archives of centurion and centurion-explorer, but no
repository builds them. Releases are needed for Apple silicon macOS and for
Linux on arm64 and x86_64.

centurion is C++26 with `import std`, built with clang 23 and its own libc++,
so each platform needs a native toolchain; it does not cross-compile in
practice. The repositories are private, so GitHub-hosted macOS minutes cost
ten times Linux ones. The owner has one Apple silicon Mac with Docker
Desktop and Rosetta, and other work running on it.

## Decision

1. **No CI workflows for releases.** `make` targets in this repository
   build, check and publish a release from the owner's Mac. Self-hosted
   runners may run the same targets later.
2. **darwin-arm64 builds natively** with the Homebrew LLVM that development
   uses. **Linux builds in containers** from one pinned toolchain image
   (Ubuntu 24.04, apt.llvm.org LLVM, Kitware CMake), for linux/arm64 natively
   and linux/amd64 under Rosetta.
3. **Each component's archives go to its own repository's release**, at a
   tag pushed in that repository. The installer's release holds only
   `release.txt`, `install.sh` and `SHA256SUMS`.
4. **Builds start from pushed tags**, in fresh clones, never from a working
   copy.
5. **Publishing never replaces a file.** An asset already published with
   different content stops the run; publishing is a dry run unless
   `PUBLISH=1`.
6. **Every pin is in `release/versions.env`**, including the bundled
   Node.js and its SHA-256s.
7. **The release tooling lives here,** not in each component's repository,
   so one place knows how a release is assembled. It calls the components'
   own builds (centurion's `dist` preset, Explorer's `npm run build`) and
   adds no build logic of their own.

## Consequences

- A release can be cut only while the owner's Mac is available, and it
  takes the machine for the build.
- Linux x86_64 builds are slower under Rosetta.
- `make release-doctor` tells whether the machine is ready without
  building.
- If centurion's or Explorer's build changes shape (a preset's name, what it
  installs, a file the server reads at run time), the scripts here change
  with it. The tests here can't catch that; the first real build of each
  release does.
- Moving to runners or CI later means running these targets there, not
  rewriting them.

## Alternatives considered

1. **GitHub-hosted runners with release workflows.** Simplest to trigger,
   but macOS minutes are expensive on private repositories, and the owner
   chose not to add workflows now.
2. **Self-hosted runners on the Mac** (containers for Linux, a host process
   for macOS). The same builds, plus runner registration, an org admin
   token and a security boundary to keep. Deferred; these targets are what
   they would run.
3. **A macOS VM (Tart) for darwin-arm64.** Clean builds, but a VM image takes
   25–50 GB and the Mac has about 40 GB free. Rejected for now.
4. **Release tooling in each component's repository.** Each would own its
   packaging, but the parts must agree on one archive layout and one
   manifest. Rejected for now; it can move into each repository if they
   start publishing independently.
