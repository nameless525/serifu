VERSION ?= 0.4.0
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX ?= $(HOME)/.local

.PHONY: all web build dev demo check test install app app-only app-types install-app

all: web build

web: web/node_modules
	cd web && npm run build
	@touch web/dist/.keep

web/node_modules: web/package-lock.json
	cd web && npm ci
	@touch web/node_modules

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o serifu ./cmd/serifu

# The server on 4652 and Vite on 4653. Add ARGS=--demo for the made-up library.
dev: web/node_modules
	@trap 'kill 0' EXIT INT TERM; \
	go run ./cmd/serifu --port 4652 --no-open $(ARGS) & \
	(cd web && npm run dev) & \
	wait

demo: all
	./serifu --demo

test: web/node_modules
	go test -race ./...
	cd web && npm test

check: web/node_modules
	@test -z "$$(gofmt -l cmd internal web/embed.go)" || { gofmt -l cmd internal web/embed.go; exit 1; }
	go vet ./...
	$(MAKE) test
	cd web && npm run typecheck
	$(MAKE) web
	node web/scripts/budget.mjs
	$(MAKE) app-types

install: all
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 755 serifu $(DESTDIR)$(PREFIX)/bin/serifu

# ---- Serifu.app, on a Mac. DEBUG=1 adds the web inspector and the test rig (app/Rig.swift).

SWIFT := $(wildcard app/*.swift)
SWIFTFLAGS := -swift-version 5 -target $(shell uname -m)-apple-macos14.0
PARTS := dist/parts
STAGE := $(PARTS)/bundle
SHELL_BIN := $(PARTS)/Serifu$(if $(DEBUG),-debug)

# Copies the app file by file. Each is a new file in the place of the old one, so a copy that is
# running keeps what it has open.
define put-app
	install -d $(2)/Contents/MacOS $(2)/Contents/Helpers $(2)/Contents/Resources $(2)/Contents/_CodeSignature
	install -m 755 $(1)/Contents/Helpers/serifu $(2)/Contents/Helpers/serifu
	install -m 755 $(1)/Contents/MacOS/Serifu $(2)/Contents/MacOS/Serifu
	install -m 644 $(1)/Contents/Resources/Serifu.icns $(2)/Contents/Resources/Serifu.icns
	install -m 644 $(1)/Contents/Info.plist $(2)/Contents/Info.plist
	install -m 644 $(1)/Contents/_CodeSignature/CodeResources $(2)/Contents/_CodeSignature/CodeResources
	touch $(2)
	codesign --verify --deep --strict $(2)
endef

app: web
	$(MAKE) app-only

# With the page as it was last built.
app-only: $(SHELL_BIN) $(PARTS)/Serifu.icns
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(PARTS)/serifu-server ./cmd/serifu
	install -d $(STAGE)/Contents/MacOS $(STAGE)/Contents/Helpers $(STAGE)/Contents/Resources
	sed 's/>VERSION</>$(VERSION)</' app/Info.plist > $(STAGE)/Contents/Info.plist
	install -m 755 $(SHELL_BIN) $(STAGE)/Contents/MacOS/Serifu
	install -m 755 $(PARTS)/serifu-server $(STAGE)/Contents/Helpers/serifu
	install -m 644 $(PARTS)/Serifu.icns $(STAGE)/Contents/Resources/Serifu.icns
	codesign --force --sign - --identifier app.serifu.mac.server $(STAGE)/Contents/Helpers/serifu
	codesign --force --sign - $(STAGE)
	$(call put-app,$(STAGE),dist/Serifu.app)
	@echo "Built dist/Serifu.app, version $(VERSION)."

$(SHELL_BIN): $(SWIFT) Makefile
	install -d $(PARTS)
	swiftc -O -wmo $(if $(DEBUG),-D DEBUG) $(SWIFTFLAGS) -Xlinker -dead_strip -o $@ $(SWIFT)
	strip -x $@

$(PARTS)/Serifu.icns: app/icon/draw.swift
	install -d $(PARTS)
	swiftc $(SWIFTFLAGS) -o $(PARTS)/draw app/icon/draw.swift
	$(PARTS)/draw $(PARTS)/Serifu.iconset
	iconutil -c icns -o $@ $(PARTS)/Serifu.iconset

app-types:
	@if [ "$$(uname)" = Darwin ] && command -v swiftc >/dev/null; then \
		swiftc -typecheck -warnings-as-errors $(SWIFTFLAGS) $(SWIFT) && \
		swiftc -typecheck -warnings-as-errors -D DEBUG $(SWIFTFLAGS) $(SWIFT) && \
		swiftc -typecheck -warnings-as-errors $(SWIFTFLAGS) app/icon/draw.swift; \
	else echo "No Swift here, so the Mac app is not checked."; fi

install-app: app
	$(call put-app,dist/Serifu.app,/Applications/Serifu.app)
