
# NOTE: These variables may be hardcoded or set via env vars.

# compiler minimal minor version, 16 if not set
# NOTE: At least 13 is supported. Use >=16 to support darwin/arm64.
#       Will be used to cross-compile for all platforms.
GOMINVER := ${GOMINVER}

# android NDK path to llvm, no android build if unset
ANDROID_NDK := ${ANDROID_NDK}
# android NDK clang version, 35 if not set
ANDROID_NDK_VER := ${ANDROID_NDK_VER}
# if set to 1, android SO of the form libtrace_depend.so is built
ANDROID_JNI := ${ANDROID_JNI}

########################################################################

# package name
PKGNAME := go.bfi.io/yourorg/trace_depend

# latest known version
VTAG ?= devel
VTAGGIT := $(shell \
	git describe --abbrev=0 2>/dev/null | \
	sed 's:^v::' \
)
ifneq ($(VTAGGIT),)
	VTAG := $(VTAGGIT)
endif

# current version, if any
CTAG ?=
CTAGGIT := $(shell \
	git tag --points-at HEAD 2>/dev/null | \
	sed 's:^v::' \
)
ifneq ($(CTAGGIT),)
	CTAG := $(CTAGGIT)
endif

# revision
VREV ?= 00000000-0000000
VREVGIT := $(shell \
	git log --pretty=format:'%ad-%h' -n1 --date=format:%Y%m%d \
		2>/dev/null \
)
ifneq ($(VREVGIT),)
	VREV := $(VREVGIT)
endif

# check if current commit is a release, used for release dir
VREL ?= latest
ifeq ($(VTAG),$(CTAG))
	VREL := v$(VTAG)
endif

# ensure minimal version is set
ifeq ($(GOMINVER),)
	GOMINVER := 16
endif

# check compiler minor version
GOVER := $(shell \
	go version 2>/dev/null | cut -d' ' -f3 | cut -d. -f2 \
)
ifeq ($(GOVER),)
	GOVER := $(GOMINVER)
endif

# version-dependent build flags
BUILDFLAGS :=
ifeq ($(shell expr $(GOVER) \>= 18), 1)
	BUILDFLAGS := -buildvcs=false
endif

# default platform
GOOS ?= linux
GOARCH ?= amd64

# binary extension if any, not to be confused with local XEXT for
# cross-compilation
EXT :=
ifeq ($(GOOS),windows)
	EXT = .exe
endif

# default android NDK version
ifeq ($(ANDROID_NDK_VER),)
	ANDROID_NDK_VER = 35
endif

# default android jni enabling
ifeq ($(ANDROID_JNI),)
	ANDROID_JNI = 0
endif

# coverage dir
COVDIR := docs/coverage

### all and build

all: dist

deps:
	@# deps are auto if using go mod
	@#go get -v ./...
	@#go mod tidy

build:
	@# quick build for development
	go build -o trace_depend ./cmd/trace_depend

### install

# where the short command goes
BINDIR ?= $(HOME)/.local/bin

install:
	@mkdir -p $(BINDIR)
	go build -o $(BINDIR)/trcd ./cmd/trace_depend

### dist

dist-gccgo:
	@# gccgo, dynamically linked to glibc and libgo, no -X flag support;
	@# requires libgo14 or higher on debian systems
	@#
	@# DO NOT USE ON PRODUCTION
	@#
	@# example usage: docker-gcctest -r 'make dist-gccgo' 10.
	go build -o trace_depend-gccgo -compiler gccgo \
		-trimpath \
		-gccgoflags " \
			-s -w \
		" ./cmd/trace_depend

dist:
	@# all platforms are build by hdist
	go build \
		$(BUILDFLAGS) \
		-tags release \
		-trimpath \
		-ldflags " \
			-s -w \
			-X $(PKGNAME).Version=$(VTAG) \
			-X $(PKGNAME).Revision=$(VREV) \
		" ./cmd/trace_depend
	@$(call xupx,$(GOOS),$(GOARCH),trace_depend$(EXT))

### cross-compilation

xupx = \
	COMPRESS=1 && \
	if test x$(1) = xdarwin -o x$(1) = xandroid; then \
		COMPRESS=0; \
	fi && \
	if test $(1) = linux -a $(2) = arm64 -a $(GOVER) -lt 18; then \
		COMPRESS=0; \
	fi && \
	if test $$COMPRESS = 1; then \
		upx -q5 $(3) >/dev/null; \
	fi

xbuild = @\
	XEXT=""; \
	if test $(1) = windows; then \
		XEXT=.exe; \
	fi; \
	\
	FNAME=dist/$(VREL)/trace_depend_$(VREL)_$(1)-$(2)$$XEXT; \
	FLTST=dist/latest/trace_depend_latest_$(1)-$(2)$$XEXT; \
	\
	if test $(1) = darwin -a $(2) = arm64 -a $(GOVER) -lt 16; then \
		echo no: $$FNAME; \
		return; \
	fi; \
	\
	export GOOS=$(1); \
	export GOARCH=$(2); \
	export CGO_ENABLED=0; \
	if test $(1) = android; then \
		if test x$$ANDROID_NDK != x -a -d $$ANDROID_NDK; then \
			export CC=$$ANDROID_NDK/bin/$(4); \
			export CGO_ENABLED=1; \
		else \
			echo no: $$FNAME; \
			return; \
		fi; \
	fi; \
	\
	go build \
		-o $$FNAME \
		$(BUILDFLAGS) \
		-tags release \
		-trimpath \
		-ldflags " \
			-s -w \
			-X $(PKGNAME).Version=$(VTAG) \
			-X $(PKGNAME).Revision=$(VREV) \
		" \
		./cmd/trace_depend && \
	\
	$(call xupx,$(1),$(2),$$FNAME) && \
	\
	if test x$(VREL) != xlatest; then \
		mkdir -p dist/latest && \
		cp -f $$FNAME $$FLTST; \
	fi && \
	\
	echo ok: $$FNAME; \
	\
	if test x$(1) = xandroid -a x$(ANDROID_JNI) = x1; then \
		ANAME=dist/$(VREL)/android/$(3)/libtrace_depend.so; \
		mkdir -p dist/$(VREL)/android/$(3) && \
		cp -fr $$FNAME $$ANAME && \
		chmod 0644 $$ANAME && \
		echo "   " $$ANAME; \
	fi

# linux
dist-linux-amd64:
	$(call xbuild,linux,amd64)
dist-linux-386:
	$(call xbuild,linux,386)
dist-linux-arm:
	$(call xbuild,linux,arm)
dist-linux-arm64:
	@# NOTE: upx support on >=1.18
	$(call xbuild,linux,arm64)
dist-linux-all: \
	dist-linux-386 \
	dist-linux-amd64 \
	dist-linux-arm \
	dist-linux-arm64

# windows
dist-windows-amd64:
	$(call xbuild,windows,amd64)
dist-windows-386:
	$(call xbuild,windows,386)
dist-windows-all: \
	dist-windows-amd64 \
	dist-windows-386

# darwin
### NOTE: upx not available
dist-darwin-amd64:
	$(call xbuild,darwin,amd64)
dist-darwin-arm64:
	@# NOTE: arm64 on >=1.16
	$(call xbuild,darwin,arm64)
dist-darwin-all: \
	dist-darwin-amd64 \
	dist-darwin-arm64

# android
### NOTE: requires ANDROID_NDK be set
### platform-specific android compilers
CCARM   := armv7a-linux-androideabi$(ANDROID_NDK_VER)-clang
CCARM64 := aarch64-linux-android$(ANDROID_NDK_VER)-clang
CC386   := i686-linux-android$(ANDROID_NDK_VER)-clang
CCAMD64 := x86_64-linux-android$(ANDROID_NDK_VER)-clang
dist-android-386:
	$(call xbuild,android,386,x86,$(CC386))
dist-android-amd64:
	$(call xbuild,android,amd64,x86_64,$(CCAMD64))
dist-android-arm:
	$(call xbuild,android,arm,armeabi-v7a,$(CCARM))
dist-android-arm64:
	$(call xbuild,android,arm64,arm64-v8a,$(CCARM64))
dist-android-all: \
	dist-android-386 \
	dist-android-amd64 \
	dist-android-arm \
	dist-android-arm64

dist-all: \
	dist-linux-all \
	dist-windows-all \
	dist-darwin-all \
	dist-android-all

# not container-safe, using `docker-gotest 1.$(GOMINVER)`
# NOTE: Build params are obtained from host in case the repo is a
#       submodule whose parent is not visible from container.
hdist:
	@mkdir -p ./dist
	@rm -fr ./dist/*
	@echo cross-compiling ...
	@if test x$(ANDROID_NDK) != x -a -d $(ANDROID_NDK); then \
		docker-gotest \
			-e VTAG=$(VTAG) -e CTAG=$(CTAG) \
			-e VREL=$(VREL) -e VREV=$(VREV) \
			-e ANDROID_NDK=/tmp/llvm \
			-e ANDROID_JNI=$(ANDROID_JNI) \
			-v $(ANDROID_NDK):/tmp/llvm \
			-r 'make dist-all' 1.$(GOMINVER); \
	else \
		docker-gotest \
			-e VTAG=$(VTAG) -e CTAG=$(CTAG) \
			-e VREL=$(VREL) -e VREV=$(VREV) \
			-r 'make dist-all' 1.$(GOMINVER); \
	fi


### deb

dbuild = @\
	mkdir -p ./build/usr/bin && \
	cp -fr ./scripts/DEBIAN \
		./build && \
	sed -i 's:PACKAGE_VERSION:'$(VTAG)':;' \
		./build/DEBIAN/control && \
	sed -i 's:ARCH:'$(1)':;' \
		./build/DEBIAN/control && \
	cp -fr ./dist/v$(VTAG)/trace_depend_v$(VTAG)_linux-$(1) \
		./build/usr/bin/trace_depend && \
	\
	DSYS=etc/systemd/system && \
	if test -f ./scripts/trace_depend.service; then \
		mkdir -p ./build/$$DSYS && \
		cp -fr ./scripts/trace_depend.service ./build/$$DSYS; \
	fi && \
	\
	dpkg-deb --build --root-owner-group -Zgzip ./build >/dev/null && \
	FNAME=dist/v$(VTAG)/trace_depend_$(VTAG)_$(1).deb && \
	mv -f ./build.deb $$FNAME && \
	rm -fr ./build && \
	echo ok: $$FNAME

# for tagged commit only
dist-deb:
	@if test x$(VTAG) = xdevel; then \
		echo "Version number not found."; \
		exit 1; \
	fi && \
	if test x$(VREL) = xlatest; then \
		echo "Commit is not tagged."; \
		exit 1; \
	fi
	$(MAKE) dist-all
	$(call dbuild,amd64)
	$(call dbuild,arm)
	$(call dbuild,arm64)

# not container-safe, using `docker-gotest 1.$(GOMINVER)`
# NOTE: Build params are obtained from host in case the repo is a
#       submodule whose parent is not visible from container.
hdist-deb:
	@docker-gotest \
		-e VTAG=$(VTAG) -e CTAG=$(CTAG) \
		-e VREL=$(VREL) -e VREV=$(VREV) \
		-r 'make dist-deb' 1.$(GOMINVER)

### tests

lint:
	@# linter; install from go.bfi.io/sysop/golang-codeconv
	bfi-revive ./...

check: tests

tests: lint
	@if [ $(GOVER) -lt $(GOMINVER) ]; then \
		echo "ERROR: Go compiler version must be >=1.$(GOMINVER)."; \
		exit 1; \
	fi
	@mkdir -p $(COVDIR)
	@go test -failfast -p=1 -v -coverprofile $(COVDIR)/coverage.out \
		./...
	@go tool cover -html $(COVDIR)/coverage.out -o \
		$(COVDIR)/index.html
	@goclover -f $(COVDIR)/coverage.out -o $(COVDIR)/coverage.xml

### cleanup

clean:
	git clean -xdf

### phony

.PHONY: dist install
