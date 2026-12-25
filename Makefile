SHELL = /usr/bin/env bash -eo pipefail

PKG           := github.com/antgroup/hugescm
SOURCE_DIR    := $(abspath $(dir $(lastword ${MAKEFILE_LIST})))
BUILD_DIR     := ${SOURCE_DIR}/_build
BUILD_TIME    := $(shell date +'%Y-%m-%dT%H:%M:%S%z')
BUILD_COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo 'none')
BUILD_VERSION := $(shell cat VERSION || echo '0.30.0')
GO_PACKAGES   := $(shell go list ./... | grep -v '^${PKG}/mock/' | grep -v '^${PKG}/proto/')
GO_LDFLAGS    := -ldflags '-X ${PKG}/pkg/version.version=${BUILD_VERSION} -X ${PKG}/pkg/version.buildTime=${BUILD_TIME} -X ${PKG}/pkg/version.buildCommit=${BUILD_COMMIT}'

# The desktop client's release build. Its version is stamped into the
# internal/serow symbols the About card reads; SEROW_TARGET/SEROW_ARCH
# default to this host, so `make serow` needs no flags.
SEROW_VERSION ?= ${BUILD_VERSION}
SEROW_TARGET  ?= $(shell go env GOOS)
SEROW_ARCH    ?= $(shell go env GOARCH)
SEROW_EXT     := $(if $(filter windows,$(SEROW_TARGET)),.exe,)
SEROW_NAME    := serow-$(SEROW_VERSION)-$(SEROW_TARGET)-$(SEROW_ARCH)
SEROW_DIST    := ${SOURCE_DIR}/dist
SEROW_STAGE   := ${BUILD_DIR}/$(SEROW_NAME)
# The link flags without the -ldflags wrapper: bali's crate.toml carries
# the single -ldflags token and expands this string from the environment.
# The desktop client has no console on Windows; -H rides the same string
# because bali cannot scope flags per target.
SEROW_LINK_FLAGS := -s -w -X ${PKG}/internal/serow.buildVersion=$(SEROW_VERSION) -X ${PKG}/internal/serow.buildCommitStamp=${BUILD_COMMIT} -X ${PKG}/internal/serow.buildTimeStamp=${BUILD_TIME}
SEROW_LDFLAGS := -ldflags '$(SEROW_LINK_FLAGS)$(if $(filter windows,$(SEROW_TARGET)), -H windowsgui)'
# Serow is native UI only: drop mygo's WebKit/web-view support on macOS and
# Linux (mygo 1.0.0-beta.11+).
SEROW_TAGS    ?= mygo_nowebview


.PHONY: all
all: zeta zeta-mc hot

.PHONY: build
build: zeta zeta-mc hot

.PHONY: zeta
zeta:
	GOOS=${BUILD_TARGET} GOARCH=${BUILD_ARCH} go build -C cmd/zeta ${GO_LDFLAGS} -o ${CURDIR}/bin/zeta

.PHONY: zeta-mc
zeta-mc:
	GOOS=${BUILD_TARGET} GOARCH=${BUILD_ARCH} go build -C cmd/zeta-mc ${GO_LDFLAGS} -o ${CURDIR}/bin/zeta-mc

.PHONY: hot
hot:
	GOOS=${BUILD_TARGET} GOARCH=${BUILD_ARCH} go build -C cmd/hot ${GO_LDFLAGS} -o ${CURDIR}/bin/hot

.PHONY: zeta-serve
zeta-serve:
	GOOS=${BUILD_TARGET} GOARCH=${BUILD_ARCH} go build -C cmd/zeta-serve ${GO_LDFLAGS} -o ${CURDIR}/bin/zeta-serve

# Build and package zeta-serve independently from the client.
# Uses cmd/zeta-serve/bali.toml + cmd/zeta-serve/crate.toml so the
# server package does not mix with the client/hot crates that the root
# bali.toml ships.  Outputs to out/zeta-serve/.
# Target-specific defaults so `make zeta-serve-package` works with no
# flags.  BUILD_TARGET/BUILD_ARCH default to the current host's GOOS /
# GOARCH via `go env`; BUILD_VERSION defaults to "1" (the RPM release
# number of the first iteration of ${version from crate.toml}).
# Override with command-line backups:
#   make zeta-serve-package BUILD_TARGET=linux BUILD_ARCH=amd64
#   make zeta-serve-package BUILD_VERSION=2 PACK_FORMAT=sh
PACK_FORMAT ?= tar,rpm
.PHONY: zeta-serve-package
zeta-serve-package: BUILD_TARGET ?= $(shell go env GOOS)
zeta-serve-package: BUILD_ARCH ?= $(shell go env GOARCH)
zeta-serve-package: BUILD_VERSION = 1
zeta-serve-package:
	bali -M cmd/zeta-serve build \
	  -T ${BUILD_TARGET} -A ${BUILD_ARCH} \
	  --release ${BUILD_VERSION} \
	  --pack ${PACK_FORMAT} \
	  -D ${CURDIR}/out/zeta-serve

# The same suites CI runs, for a local green check before a push.
.PHONY: test
test:
	go test -timeout=30m ./cmd/serow/ ./internal/... ./pkg/zeta/... ./modules/patchview/ ./modules/strengthen/ ./modules/vt/...

.PHONY: test-race
test-race:
	go test -race -timeout=40m ./cmd/serow/ ./internal/... ./pkg/zeta/... ./modules/patchview/ ./modules/strengthen/ ./modules/vt/...

# The module-governance gate (docs/desktop/modules.md): dependency DAG,
# file ownership, size ratchet and bridge/helper naming.
.PHONY: arch
arch:
	go test ./internal/serow -run 'TestModule' -count=1

# Classify the suite's skips (docs/desktop/quality.md §1.1): a green run
# still has to say what it did not run. The artifact keeps the raw
# test2json output for tools/skipaudit. -max-gap pins the known-issue
# skips; both footer contracts are back, so any new one fails.
SKIP_AUDIT_PKGS     ?= ./cmd/serow/ ./internal/... ./pkg/zeta/... ./modules/patchview/ ./modules/strengthen/ ./modules/vt/...
SKIP_AUDIT_MAX_GAP  ?= 0
.PHONY: skip-audit
skip-audit:
	mkdir -p $(CURDIR)/bin
	@if go test -json -timeout=30m $(SKIP_AUDIT_PKGS) > $(CURDIR)/bin/test-skips.json; then status=0; else status=1; fi; \
	 if go run ./tools/skipaudit -max-gap=$(SKIP_AUDIT_MAX_GAP) $(CURDIR)/bin/test-skips.json; then audit=0; else audit=1; fi; \
	 [ $$status -eq 0 ] || exit $$status; exit $$audit

# Build the desktop client for this host into bin/serow/.
.PHONY: serow
serow:
	mkdir -p $(CURDIR)/bin/serow
	GOOS=$(SEROW_TARGET) GOARCH=$(SEROW_ARCH) go build -C cmd/serow -tags '$(SEROW_TAGS)' ${SEROW_LDFLAGS} -o $(CURDIR)/bin/serow/serow$(SEROW_EXT)

# Package the desktop client: dist/serow-<version>-<os>-<arch>.tar.gz with
# the binary, the project documents and VERSION. Linux also ships the
# .desktop entry and app icon; darwin ships a Serow.app bundle (unsigned).
# No signing, notarizing or updater: a tarball a person can unpack and run.
.PHONY: serow-package
serow-package:
	rm -rf $(SEROW_STAGE)
	mkdir -p $(SEROW_STAGE) $(SEROW_DIST)
	if [ "$(SEROW_TARGET)" = "darwin" ]; then \
	  mkdir -p $(SEROW_STAGE)/Serow.app/Contents/MacOS $(SEROW_STAGE)/Serow.app/Contents/Resources; \
	  GOOS=$(SEROW_TARGET) GOARCH=$(SEROW_ARCH) go build -C cmd/serow -tags '$(SEROW_TAGS)' ${SEROW_LDFLAGS} -o $(SEROW_STAGE)/Serow.app/Contents/MacOS/serow; \
	  sed 's/@VERSION@/$(SEROW_VERSION)/g' ${SOURCE_DIR}/packaging/darwin/Info.plist > $(SEROW_STAGE)/Serow.app/Contents/Info.plist; \
	  cp ${SOURCE_DIR}/packaging/darwin/serow.icns $(SEROW_STAGE)/Serow.app/Contents/Resources/serow.icns; \
	else \
	  GOOS=$(SEROW_TARGET) GOARCH=$(SEROW_ARCH) go build -C cmd/serow -tags '$(SEROW_TAGS)' ${SEROW_LDFLAGS} -o $(SEROW_STAGE)/serow$(SEROW_EXT); \
	fi
	cp ${SOURCE_DIR}/README.md ${SOURCE_DIR}/LEGAL.md ${SOURCE_DIR}/LICENSE ${SOURCE_DIR}/CHANGELOG.md ${SOURCE_DIR}/VERSION $(SEROW_STAGE)/
	if [ "$(SEROW_TARGET)" = "linux" ]; then cp ${SOURCE_DIR}/packaging/serow.desktop ${SOURCE_DIR}/packaging/serow.svg $(SEROW_STAGE)/; fi
	tar -C ${BUILD_DIR} -czf $(SEROW_DIST)/$(SEROW_NAME).tar.gz $(SEROW_NAME)
	@echo "wrote $(SEROW_DIST)/$(SEROW_NAME).tar.gz"

# Build and package Serow through bali (cmd/serow/bali.toml +
# crate.toml). SEROW_LDFLAGS carries the whole -ldflags argument: bali
# cannot merge repeated -ldflags pairs. Outputs to out/serow/.
SEROW_BALI ?= bali
.PHONY: serow-bali-package
serow-bali-package: BUILD_TARGET ?= $(shell go env GOOS)
serow-bali-package: BUILD_ARCH ?= $(shell go env GOARCH)
serow-bali-package: SEROW_BALI_PACK ?= $(if $(filter windows,$(BUILD_TARGET)),zip,tar)
serow-bali-package:
	BUILD_VERSION=$(SEROW_VERSION) \
	  SEROW_LDFLAGS='$(SEROW_LINK_FLAGS)$(if $(filter windows,$(BUILD_TARGET)), -H windowsgui)' \
	  $(SEROW_BALI) -M cmd/serow build \
	  -T $(BUILD_TARGET) -A $(BUILD_ARCH) \
	  --release 1 --pack $(SEROW_BALI_PACK) \
	  -D $(CURDIR)/out/serow
