BINARY ?= bin/wire
VERSION ?= 1.3.0
GOOS ?= linux
GOARCH ?= $(shell go env GOARCH)
DIST ?= dist
APPIMAGETOOL ?=
GOFLAGS := -trimpath
LDFLAGS := -s -w -X wire/internal/model.Version=$(VERSION)

.PHONY: all build static test vet run run-tui run-gui snapshot snapshots export clean fmt         package-bin deb rpm appimage packages smoke-packages checksums clean-dist container

all: build

build:
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/wire

static: build
	@file $(BINARY)
	@ldd $(BINARY) 2>&1 || true

test:
	go test ./...

vet:
	go vet ./...

run: build
	./$(BINARY)

run-tui: build
	./$(BINARY) tui

run-gui: build
	./$(BINARY) gui

snapshot: build
	./$(BINARY) gui --snapshot docs/screenshots/gui-overview.png --width 1440 --height 900

snapshots: build
	./$(BINARY) gui --snapshot docs/screenshots/gui-overview.png --width 1440 --height 900
	WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:sda WIRE_SNAPSHOT_LINKED=1 \
		./$(BINARY) gui --snapshot docs/screenshots/gui-linked.png --width 1440 --height 900
	WIRE_SNAPSHOT_SELECT=mnt:65 WIRE_SNAPSHOT_ISOLATION=direct \
		./$(BINARY) gui --snapshot docs/screenshots/gui-isolate.png --width 1440 --height 900
	WIRE_SNAPSHOT_SELECT=mnt:65 WIRE_SNAPSHOT_ISOLATION=deps \
		./$(BINARY) gui --snapshot docs/screenshots/gui-isolate-deps.png --width 1440 --height 900
	WIRE_SNAPSHOT_SELECT=pci:0000:00:1f.3 WIRE_SNAPSHOT_ISOLATION=direct WIRE_SNAPSHOT_LINKED=1 \
		./$(BINARY) gui --snapshot docs/screenshots/gui-isolate-linked.png --width 1440 --height 900
	WIRE_SNAPSHOT_GROUPS=boot WIRE_SNAPSHOT_SELECT=boot:mode \
		./$(BINARY) gui --snapshot docs/screenshots/gui-boot.png --width 1440 --height 900
	WIRE_SNAPSHOT_GROUPS=boot WIRE_SNAPSHOT_SELECT=bios:0 WIRE_SNAPSHOT_HOVER=480,487 \
		./$(BINARY) gui --snapshot docs/screenshots/gui-tooltip.png --width 1440 --height 900
	WIRE_SNAPSHOT_OVERLAY=systems \
		./$(BINARY) gui --snapshot docs/screenshots/gui-subsystem-tree.png --width 1440 --height 900
	WIRE_SNAPSHOT_SUBSYSTEM=/sys/class/sound \
		./$(BINARY) gui --snapshot docs/screenshots/gui-subsystem.png --width 1440 --height 900
	WIRE_SNAPSHOT_GROUPS=hardware,audio,modules,storage WIRE_SNAPSHOT_SELECT=alsa:card1 WIRE_SNAPSHOT_ISOLATION=related \
		./$(BINARY) gui --snapshot docs/screenshots/gui-module-chain.png --width 1440 --height 900
	WIRE_SNAPSHOT_SEARCH=nvme \
		./$(BINARY) gui --snapshot docs/screenshots/gui-search.png --width 1440 --height 900
	WIRE_SNAPSHOT_GROUPS=services WIRE_SNAPSHOT_SELECT=unit:sshd.service \
		./$(BINARY) gui --snapshot docs/screenshots/gui-services.png --width 1440 --height 900
	WIRE_SNAPSHOT_GROUPS=services,processes WIRE_SNAPSHOT_SELECT=unit:ssh.service WIRE_SNAPSHOT_ISOLATION=direct \
		./$(BINARY) gui --snapshot docs/screenshots/gui-processes.png --width 1440 --height 900
	WIRE_SNAPSHOT_GROUPS=services WIRE_SNAPSHOT_SELECT=unit:sshd.service WIRE_SNAPSHOT_CONTEXT=unit:sshd.service \
		./$(BINARY) gui --snapshot docs/screenshots/gui-context-menu.png --width 1440 --height 900
	WIRE_SNAPSHOT_OVERLAY=help \
		./$(BINARY) gui --snapshot docs/screenshots/gui-help.png --width 1440 --height 900

export: build
	./$(BINARY) export wire-export

fmt:
	gofmt -w cmd internal

# ---- Linux release packaging -------------------------------------------------

package-bin: build
	mkdir -p $(DIST)
	install -m 0755 $(BINARY) $(DIST)/wire-linux-$(GOARCH)

deb: build
	mkdir -p $(DIST)
	VERSION="$(VERSION)" GOARCH="$(GOARCH)" BINARY="$(BINARY)" OUT="$(DIST)" bash packaging/build-deb.sh

rpm: build
	mkdir -p $(DIST)
	VERSION="$(VERSION)" GOARCH="$(GOARCH)" BINARY="$(BINARY)" OUT="$(DIST)" bash packaging/build-rpm.sh

appimage: build
	mkdir -p $(DIST)
	VERSION="$(VERSION)" GOARCH="$(GOARCH)" BINARY="$(BINARY)" OUT="$(DIST)" APPIMAGETOOL="$(APPIMAGETOOL)" bash packaging/build-appimage.sh

checksums:
	cd "$(DIST)" && find . -maxdepth 1 -type f -name 'wire*' ! -name 'checksums.txt' -printf '%f\n' | sort | xargs sha256sum > checksums.txt

packages: package-bin deb rpm appimage
	$(MAKE) checksums DIST="$(DIST)"

smoke-packages: packages
	VERSION="$(VERSION)" GOARCH="$(GOARCH)" bash packaging/smoke-test.sh "$(DIST)" "$(VERSION)" "$(GOARCH)"

clean-dist:
	rm -rf $(DIST) build

container:
	docker build \
		--build-arg VERSION="$(VERSION)" \
		--build-arg REVISION="$$(git rev-parse --short HEAD 2>/dev/null || echo unknown)" \
		-t wire:local .

clean:
	rm -rf bin wire-export dist build
