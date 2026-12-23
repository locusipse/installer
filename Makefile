include release/versions.env

JOBS ?= 4
CENTURION_TAG ?=
EXPLORER_TAG ?=
FORMA_TAG ?=
FORMA_EXPLORER_TAG ?=
FORMA_SRC = build/src/forma-$(FORMA_TAG)
FORMA_EXPLORER_SRC = build/src/forma-explorer-$(FORMA_EXPLORER_TAG)
RELEASE ?=
DIST := build/dist/$(RELEASE)
CENTURION_SRC = build/src/centurion-$(CENTURION_TAG)
EXPLORER_SRC = build/src/centurion-explorer-$(EXPLORER_TAG)
LINUX_PLATFORMS := $(filter linux-%,$(PLATFORMS))
DARWIN_PLATFORMS := $(filter darwin-%,$(PLATFORMS))

.PHONY: help check test go-check lint release-doctor toolchain-image \
	dist-installer dist-centurion dist-explorer dist-forma release-manifest \
	release-publish release need-release need-centurion-tag need-explorer-tag

help:
	@printf '%s\n' \
	  'make check            The Go gate, shellcheck and the end-to-end tests' \
	  'make go-check         gofmt, go vet, staticcheck and go test -race' \
	  'make test             Run the end-to-end tests (builds the program)' \
	  'make lint             Run shellcheck on every script' \
	  '' \
	  'Releases (release/README.md). Build and publish only on the owner'"'"'s go-ahead.' \
	  'make release-doctor   Check this machine can build and publish; builds nothing' \
	  'make toolchain-image  Build the Linux toolchain images (linux/arm64, linux/amd64)' \
	  'make dist-installer   Build centurion-update for every platform: RELEASE=...' \
	  'make dist-centurion   Build centurion archives: RELEASE=... CENTURION_TAG=v...' \
	  'make dist-explorer    Build Explorer archives: RELEASE=... EXPLORER_TAG=v...' \
	  'make dist-forma       Build Forma with Forma Explorer: RELEASE=... FORMA_TAG=v... FORMA_EXPLORER_TAG=v...' \
	  'make release-manifest Write release.txt, install.sh and SHA256SUMS: RELEASE=...' \
	  'make release          dist-installer, dist-centurion, dist-explorer, dist-forma, release-manifest' \
	  'make release-publish  Dry run of publishing RELEASE=...; PUBLISH=1 publishes' \
	  '' \
	  'PLATFORMS="$(PLATFORMS)" JOBS=$(JOBS)'

check: go-check lint test

go-check:
	test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...
	go test -race -count=1 ./...

test:
	python3 -m unittest discover -s tests -v

lint:
	shellcheck -s sh -x -P SCRIPTDIR install.sh release/*.sh

release-doctor:
	@sh release/doctor.sh "$(CENTURION_TAG)" "$(EXPLORER_TAG)" "$(FORMA_TAG)" "$(FORMA_EXPLORER_TAG)"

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

dist-forma: need-release
	@test -n "$(FORMA_TAG)" && test -n "$(FORMA_EXPLORER_TAG)" || { echo 'set FORMA_TAG and FORMA_EXPLORER_TAG'; exit 1; }
	sh release/source.sh $(FORMA_REPO) $(FORMA_TAG) $(FORMA_SRC) >/dev/null
	sh release/source.sh $(FORMA_EXPLORER_REPO) $(FORMA_EXPLORER_TAG) $(FORMA_EXPLORER_SRC) >/dev/null
	sh release/build-forma.sh $(FORMA_SRC) $(FORMA_TAG) $(FORMA_EXPLORER_SRC) $(FORMA_EXPLORER_TAG) $(DIST) $(PLATFORMS)

# The installer program, cross-compiled for every platform without
# containers: Go builds a static binary for any of them on one machine
# (project-standards go:static-build).
dist-installer: need-release
	mkdir -p $(DIST)
	set -e; for p in $(PLATFORMS); do \
	  os=$${p%%-*}; arch=$${p#*-}; \
	  case $$arch in x86_64) arch=amd64 ;; esac; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath \
	    -ldflags "-s -w -X main.version=$(RELEASE)" \
	    -o $(DIST)/centurion-update-$$p ./cmd/centurion-update; \
	done

release-manifest: need-release
	sh release/manifest.sh $(RELEASE) $(DIST)

release: dist-installer dist-centurion dist-explorer dist-forma
	sh release/manifest.sh $(RELEASE) $(DIST)

release-publish: need-release
	sh release/publish.sh $(RELEASE) $(DIST)

# Keep the optional entry point outside the release-managed Centurion tree.
.PHONY: build-ctrn
build-ctrn:
	mkdir -p build
	CGO_ENABLED=0 go build -trimpath -o build/ctrn ./cmd/ctrn
