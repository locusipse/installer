include release/versions.env

JOBS ?= 4
CENTURION_TAG ?=
EXPLORER_TAG ?=
RELEASE ?=
DIST := build/dist/$(RELEASE)
CENTURION_SRC = build/src/centurion-$(CENTURION_TAG)
EXPLORER_SRC = build/src/centurion-explorer-$(EXPLORER_TAG)
LINUX_PLATFORMS := $(filter linux-%,$(PLATFORMS))
DARWIN_PLATFORMS := $(filter darwin-%,$(PLATFORMS))

.PHONY: help check test lint release-doctor toolchain-image dist-centurion \
	dist-explorer release-manifest release-publish release need-release \
	need-centurion-tag need-explorer-tag

help:
	@printf '%s\n' \
	  'make check            Lint the scripts and run the tests' \
	  'make test             Run the tests' \
	  'make lint             Run shellcheck on every script' \
	  '' \
	  'Releases (release/README.md). Build and publish only on the owner'"'"'s go-ahead.' \
	  'make release-doctor   Check this machine can build and publish; builds nothing' \
	  'make toolchain-image  Build the Linux toolchain images (linux/arm64, linux/amd64)' \
	  'make dist-centurion   Build centurion archives: RELEASE=... CENTURION_TAG=v...' \
	  'make dist-explorer    Build Explorer archives: RELEASE=... EXPLORER_TAG=v...' \
	  'make release-manifest Write release.txt, install.sh and SHA256SUMS: RELEASE=...' \
	  'make release          dist-centurion, dist-explorer and release-manifest' \
	  'make release-publish  Dry run of publishing RELEASE=...; PUBLISH=1 publishes' \
	  '' \
	  'PLATFORMS="$(PLATFORMS)" JOBS=$(JOBS)'

check: lint test

test:
	python3 -m unittest discover -s tests -v

lint:
	shellcheck -s sh -x -P SCRIPTDIR install.sh release/*.sh

release-doctor:
	@sh release/doctor.sh "$(CENTURION_TAG)" "$(EXPLORER_TAG)"

toolchain-image:
	for arch in arm64 amd64; do \
	  docker buildx build --platform linux/$$arch --load \
	    --build-arg UBUNTU_IMAGE=$(UBUNTU_IMAGE) \
	    --build-arg LLVM_MAJOR=$(LLVM_MAJOR) \
	    --build-arg CMAKE_VERSION=$(CMAKE_VERSION) \
	    --build-arg CMAKE_SHA256_AARCH64=$(CMAKE_SHA256_AARCH64) \
	    --build-arg CMAKE_SHA256_X86_64=$(CMAKE_SHA256_X86_64) \
	    -t $(TOOLCHAIN_IMAGE):$(TOOLCHAIN_TAG)-$$arch release/toolchain || exit 1; \
	done

need-release:
	@test -n "$(RELEASE)" || { echo 'set RELEASE, for example RELEASE=2026.12.0' >&2; exit 1; }
need-centurion-tag:
	@test -n "$(CENTURION_TAG)" || { echo 'set CENTURION_TAG, for example CENTURION_TAG=v0.2.0' >&2; exit 1; }
need-explorer-tag:
	@test -n "$(EXPLORER_TAG)" || { echo 'set EXPLORER_TAG, for example EXPLORER_TAG=v0.1.0' >&2; exit 1; }

dist-centurion: need-release need-centurion-tag
	sh release/source.sh $(CENTURION_REPO) $(CENTURION_TAG) $(CENTURION_SRC) >/dev/null
	mkdir -p $(DIST)
	set -e; v=$$(echo $(CENTURION_TAG) | sed 's/^v//'); \
	for p in $(DARWIN_PLATFORMS); do \
	  JOBS=$(JOBS) sh release/build-centurion.sh $(CENTURION_SRC) $$v $$p $(DIST); \
	done; \
	for p in $(LINUX_PLATFORMS); do \
	  case $$p in linux-arm64) d=arm64 ;; linux-x86_64) d=amd64 ;; esac; \
	  docker run --rm --platform linux/$$d --user $$(id -u):$$(id -g) \
	    -e JOBS=$(JOBS) \
	    -v "$(CURDIR)/release:/release:ro" \
	    -v "$(CURDIR)/$(CENTURION_SRC):/src" \
	    -v "$(CURDIR)/$(DIST):/out" \
	    $(TOOLCHAIN_IMAGE):$(TOOLCHAIN_TAG)-$$d \
	    sh /release/build-centurion.sh /src $$v $$p /out; \
	done

dist-explorer: need-release need-explorer-tag
	sh release/source.sh $(EXPLORER_REPO) $(EXPLORER_TAG) $(EXPLORER_SRC) >/dev/null
	sh release/build-explorer.sh $(EXPLORER_SRC) $$(echo $(EXPLORER_TAG) | sed 's/^v//') $(DIST) $(PLATFORMS)

release-manifest: need-release
	sh release/manifest.sh $(RELEASE) $(DIST)

release: dist-centurion dist-explorer release-manifest

release-publish: need-release
	sh release/publish.sh $(RELEASE) $(DIST)
