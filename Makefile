BINARY := bin/wire
GOFLAGS := -trimpath
LDFLAGS := -s -w

.PHONY: all build static test vet run run-tui run-gui snapshot snapshots export clean fmt

all: build

build:
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/wire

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
	WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:dm-3 WIRE_SNAPSHOT_ISOLATE=1 \
		./$(BINARY) gui --snapshot docs/screenshots/gui-isolate.png --width 1440 --height 900
	WIRE_SNAPSHOT_SELECT=pci:0000:00:1f.3 WIRE_SNAPSHOT_ISOLATE=1 WIRE_SNAPSHOT_LINKED=1 \
		./$(BINARY) gui --snapshot docs/screenshots/gui-isolate-linked.png --width 1440 --height 900
	WIRE_SNAPSHOT_OVERLAY=help \
		./$(BINARY) gui --snapshot docs/screenshots/gui-help.png --width 1440 --height 900

export: build
	./$(BINARY) export wire-export

fmt:
	gofmt -w cmd internal

clean:
	rm -rf bin wire-export
