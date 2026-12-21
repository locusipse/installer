# Cutting a release

Releases are built on the owner's Apple silicon Mac with `make`, not by CI
([ADR-0002](https://github.com/locusipse/products/blob/main/utilities/installer/adrs/installer-0002-releases-are-built-locally-on-the-owners-mac.md)).
macOS arm64 builds natively. Linux arm64 and x86_64 build in Docker
containers from one toolchain image, and x86_64 runs under Rosetta.

Building takes the Mac's CPU and memory for a while. **Run the build and
publish steps only on the owner's go-ahead**; `release-doctor` and the dry
run of publishing are safe at any time.

## What goes where

| Repository | Release | Assets |
|---|---|---|
| centurion | its tag `vX.Y.Z` | `centurion-X.Y.Z-<platform>.tar.gz` for each platform: `bin/centurion` and `bin/centuriond` (the build fails without either), `share/centurion/` (Centurion's plugin, copied by the installer to the directory `<home>/share/centurion`) and on macOS `lib/` with the LLVM runtime |
| centurion-explorer | its tag `vX.Y.Z` | `centurion-explorer-X.Y.Z-<platform>.tar.gz`: `bin/centurion-explorer`, `app/`, `node/` |
| forma | its tag `vX.Y.Z` | `forma-X.Y.Z-<platform>.tar.gz` contains `bin/forma` with the tagged Forma Explorer embedded |
| installer | `v<release>`, for example `v2026.12.0` | `release.txt`, `install.sh`, `centurion-update-<platform>` for each platform, and `SHA256SUMS` of all of them |

An installer release is a bill of materials: `release.txt` pins each
component's tag, file and SHA-256. A `forma-explorer VERSION` line records
the embedded viewer version and requires all three component archives on
each platform. A new viewer build requires a new Forma archive version.
The installer binary also implements `ctrn`, so the command and updater
share the installer version. The checksums cover the release manifest and
the installer program. Legacy manifests remain readable.

Use exact pushed tags for all four source repositories. The commands below
use shell variables for the chosen tags and release number.

## Steps

1. **Check the machine.** This builds nothing:

   ```sh
   make release-doctor CENTURION_TAG="$CENTURION_TAG" EXPLORER_TAG="$EXPLORER_TAG" \
     FORMA_TAG="$FORMA_TAG" FORMA_EXPLORER_TAG="$FORMA_EXPLORER_TAG"
   ```

2. **Tag the components** in their own repositories and push the tags. A
   release is built only from pushed tags, in fresh clones under
   `build/src/`, never from a working copy.

3. **Build the Linux toolchain images**, once, and again after a pin in
   [versions.env](versions.env) changes:

   ```sh
   make toolchain-image
   ```

4. **Build the archives** into `build/dist/<release>/`:

   ```sh
   make release RELEASE="$RELEASE" CENTURION_TAG="$CENTURION_TAG" EXPLORER_TAG="$EXPLORER_TAG" \
     FORMA_TAG="$FORMA_TAG" FORMA_EXPLORER_TAG="$FORMA_EXPLORER_TAG"
   ```

   This runs `dist-installer`, `dist-centurion`, `dist-explorer`, `dist-forma` and
   `release-manifest`, which can also be run one by one. `dist-installer`
   cross-compiles the Go program for every platform on the Mac, with no
   container, in a few seconds. `PLATFORMS="darwin-arm64"` limits the
   platforms. `JOBS=2` lowers parallelism when Docker has little memory.

5. **Try it** before publishing:

   ```sh
   trial=$(mktemp -d)
   HOME="$trial" sh "build/dist/$RELEASE/install.sh" --from-dir "$PWD/build/dist/$RELEASE" --home "$trial/.centurion"
   HOME="$trial" CENTURION_HOME="$trial/.centurion" "$trial/.local/bin/ctrn" check
   ```

6. **Publish.** The dry run reads GitHub and prints what it would do:

   ```sh
   make release-publish RELEASE="$RELEASE"             # dry run
   make release-publish RELEASE="$RELEASE" PUBLISH=1   # publish
   ```

   It creates each component's release at its pushed tag, or uploads the
   archives that are missing there. A file that is already published with
   different content stops it. Then it creates the installer release at the
   installer's current, pushed commit. `PRERELEASE=1` marks new releases as
   pre-releases.

## The scripts

| Script | Does |
|---|---|
| [versions.env](versions.env) | Every pin: platforms, the toolchain image's LLVM and CMake, Zig, the bundled Node.js and their SHA-256s |
| [doctor.sh](doctor.sh) | `make release-doctor` |
| [toolchain/Dockerfile](toolchain/Dockerfile) | The Linux toolchain image: Ubuntu 24.04, clang, libc++ and libunwind from apt.llvm.org, CMake from Kitware |
| [source.sh](source.sh) | Clone a repository at a pushed tag, with submodules; reuses a clean checkout of the tag. It adds `vendor/** -text` to the `info/attributes` of the repository and of each submodule that has a `vendor/` directory, so a vendored package's own line-ending rules don't make the checkout look modified |
| [build-forma.sh](build-forma.sh) | Build the tagged Forma Explorer, embed only the two public assets and cross-compile the vendored Forma CLI with Go. Record the viewer version for the manifest generator. |
| [build-centurion.sh](build-centurion.sh) | centurion's `dist` preset for one platform, installed into a stage and archived as `bin/`, `share/` (when the build installs it) and, on macOS, `lib/`. It fails when the stage lacks `bin/centurion` or `bin/centuriond`. On macOS it copies the LLVM runtime into `lib/` and rewrites the load paths; on Linux it checks that the C++ runtime is linked statically |
| [build-explorer.sh](build-explorer.sh) | Explorer's build once, then one archive per platform with the pinned Node.js; `tar` runs with `COPYFILE_DISABLE=1` so no `._` entries are archived |
| [explorer-launcher.sh](explorer-launcher.sh) | `bin/centurion-explorer` in the Explorer archive. From the home's `config.toml` it exports `PORT`, `EXPLORER_CENTURION_DATABASE`, `EXPLORER_SOCKET`, `EXPLORER_DAEMON_COMMAND` (`<home>/bin/centuriond`) and `EXPLORER_DAEMON_IDLE_EXIT`, each only when not already set, so Explorer reaches the same database as `centurion` and starts and holds `centuriond` ([spec](https://github.com/locusipse/products/blob/main/utilities/installer/specs/spec.md#the-explorer-launcher)) |
| [manifest.sh](manifest.sh) | `release.txt`, `install.sh` and `SHA256SUMS` from the archives and the programs; refuses a release missing the program for a platform |
| [publish.sh](publish.sh) | The GitHub releases; a dry run unless `PUBLISH=1` |

## Not yet tried

Status (2026-12-13): the build steps have not been run, except that the
program cross-compiles for all three platforms. The manifest,
publishing dry run, `build-centurion.sh`'s checks and the launcher are
tested with fake archives and stand-in tools
([tests/test_release.py](../tests/test_release.py)). Expect to adjust the first real
build:

- centurion has never been built for Linux with apt.llvm.org's LLVM. The
  `dist` preset's static libc++ link may need libunwind or `-lpthread`
  adjustments.
- The macOS step that copies the runtime and rewrites load paths has not
  run against a real binary.
- centurion builds without the Impulsor session library on Linux, because
  centurion's CMake allows it only on arm64 macOS.
- The build scripts' new checks (both programs present, `share/` archived)
  and the Explorer launcher's settings are tested with a stand-in `cmake`
  and `node`; no real archive has carried `share/` yet.
