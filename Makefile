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
# internal/crane symbols the About card reads; CRANE_TARGET/CRANE_ARCH
# default to this host, so `make crane` needs no flags.
CRANE_VERSION ?= ${BUILD_VERSION}
CRANE_TARGET  ?= $(shell go env GOOS)
CRANE_ARCH    ?= $(shell go env GOARCH)
CRANE_EXT     := $(if $(filter windows,$(CRANE_TARGET)),.exe,)
CRANE_NAME    := crane-$(CRANE_VERSION)-$(CRANE_TARGET)-$(CRANE_ARCH)
CRANE_DIST    := ${SOURCE_DIR}/dist
CRANE_STAGE   := ${BUILD_DIR}/$(CRANE_NAME)
CRANE_LDFLAGS := -ldflags '-s -w -X ${PKG}/internal/crane.buildVersion=$(CRANE_VERSION) -X ${PKG}/internal/crane.buildCommitStamp=${BUILD_COMMIT} -X ${PKG}/internal/crane.buildTimeStamp=${BUILD_TIME}'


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
	go test -timeout=30m ./cmd/crane/ ./internal/... ./pkg/zeta/... ./modules/strengthen/ ./modules/vt/...

.PHONY: test-race
test-race:
	go test -race -timeout=40m ./cmd/crane/ ./internal/... ./pkg/zeta/... ./modules/strengthen/ ./modules/vt/...

# The module-governance gate (docs/desktop/modules.md): dependency DAG,
# file ownership, size ratchet and bridge/helper naming.
.PHONY: arch
arch:
	go test ./internal/crane -run 'TestModule' -count=1

# Build the desktop client for this host into bin/crane/.
.PHONY: crane
crane:
	mkdir -p $(CURDIR)/bin/crane
	GOOS=$(CRANE_TARGET) GOARCH=$(CRANE_ARCH) go build -C cmd/crane ${CRANE_LDFLAGS} -o $(CURDIR)/bin/crane/crane$(CRANE_EXT)

# Package the desktop client: dist/crane-<version>-<os>-<arch>.tar.gz with
# the binary, the project documents and VERSION. Linux also ships the
# .desktop entry and app icon; darwin ships a Crane.app bundle (unsigned).
# No signing, notarizing or updater: a tarball a person can unpack and run.
.PHONY: crane-package
crane-package:
	rm -rf $(CRANE_STAGE)
	mkdir -p $(CRANE_STAGE) $(CRANE_DIST)
	if [ "$(CRANE_TARGET)" = "darwin" ]; then \
	  mkdir -p $(CRANE_STAGE)/Crane.app/Contents/MacOS $(CRANE_STAGE)/Crane.app/Contents/Resources; \
	  GOOS=$(CRANE_TARGET) GOARCH=$(CRANE_ARCH) go build -C cmd/crane ${CRANE_LDFLAGS} -o $(CRANE_STAGE)/Crane.app/Contents/MacOS/crane; \
	  sed 's/@VERSION@/$(CRANE_VERSION)/g' ${SOURCE_DIR}/packaging/darwin/Info.plist > $(CRANE_STAGE)/Crane.app/Contents/Info.plist; \
	  cp ${SOURCE_DIR}/packaging/crane.svg $(CRANE_STAGE)/Crane.app/Contents/Resources/crane.svg; \
	else \
	  GOOS=$(CRANE_TARGET) GOARCH=$(CRANE_ARCH) go build -C cmd/crane ${CRANE_LDFLAGS} -o $(CRANE_STAGE)/crane$(CRANE_EXT); \
	fi
	cp ${SOURCE_DIR}/README.md ${SOURCE_DIR}/LEGAL.md ${SOURCE_DIR}/LICENSE ${SOURCE_DIR}/CHANGELOG.md ${SOURCE_DIR}/VERSION $(CRANE_STAGE)/
	if [ "$(CRANE_TARGET)" = "linux" ]; then cp ${SOURCE_DIR}/packaging/crane.desktop ${SOURCE_DIR}/packaging/crane.svg $(CRANE_STAGE)/; fi
	tar -C ${BUILD_DIR} -czf $(CRANE_DIST)/$(CRANE_NAME).tar.gz $(CRANE_NAME)
	@echo "wrote $(CRANE_DIST)/$(CRANE_NAME).tar.gz"