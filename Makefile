VERSION ?= 0.7.0
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX ?= $(HOME)/.local

# Everything built for an app or a package goes in here. Set it to build elsewhere: make app DIST=/some/folder
DIST ?= dist

.PHONY: all web build dev demo check test install app app-only app-types install-app \
	packages parts fetch-parts windows mac linux dmg deb appimage phones android iphone phone-parts test-inside test-own shell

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
	$(MAKE) test test-own
	@if [ "$$(uname -sm)" = "Darwin arm64" ]; then $(MAKE) test-inside; else echo "The tests as on a phone need a Mac."; fi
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
PARTS := $(DIST)/parts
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
	$(call put-app,$(STAGE),$(DIST)/Serifu.app)
	@echo "Built $(DIST)/Serifu.app, version $(VERSION)."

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
	$(call put-app,$(DIST)/Serifu.app,/Applications/Serifu.app)

# ---- Packages to send to someone. docs/PACKAGING.md says how a release is made.
#
# `make packages` makes what this computer can: a Mac makes all but the AppImage, Linux all but the dmg.
# The page is taken as it was last built. What is built stands in $(PACKAGES), with nothing else in it.

PACKAGES := $(DIST)/packages
PACK := go run ./packaging/pack
ART := $(PARTS)/art
WIN := $(PARTS)/windows
MAC := $(PARTS)/mac
DEB := $(PARTS)/deb
APPDIR := $(PARTS)/Serifu.AppDir
FFMPEG := $(PARTS)/ffmpeg
ON := $(shell uname)
PACKAGE_BUILD := CGO_ENABLED=0 go build -trimpath
LICENCES := anime-offline-database encode-sans solid-js hls.js Go
OWN_SHELL := -modfile=$(abspath $(PARTS))/phone/mod/go.mod

packages: windows deb $(if $(filter Darwin,$(ON)),dmg,appimage)
	$(PACK) sizes $(PACKAGES)/*

# ---- The apps for phones, docs/SPEC.md section 17. Android needs its SDK with the NDK and Java 17, the
# iPhone a Mac with Xcode. SIGNING is the folder with the key for Android, made once by app/android/key.sh.

SIGNING ?= $(HOME)/Library/Application Support/serifu-signing
PHONE := $(PARTS)/phone
INSIDE := $(OWN_SHELL) -tags inside

phones: android iphone

phone-parts: parts shell
	install -d $(PHONE)/tools $(PACKAGES)
	install -m 644 $(PARTS)/ani-cli $(PHONE)/tools/ani-cli
	$(PACK) licences $(PHONE)/tools/licences.txt $(PARTS) phone ffmpeg GPL-3 $(LICENCES) sh

android: phone-parts | $(FFMPEG)/android-arm64
	SIGNING="$$([ ! -f "$(SIGNING)/key.p12" ] || echo "$(SIGNING)")" \
		app/android/build.sh $(FFMPEG)/android-arm64 $(PHONE)/mod/go.mod $(PHONE)/tools $(PHONE)/android $(VERSION)
	$(PACK) programs $(PHONE)/android/work/apk
	cp "$(PHONE)/android/Serifu for Android.apk" $(PACKAGES)/
	$(PACK) sizes "$(PACKAGES)/Serifu for Android.apk"

iphone: phone-parts | $(FFMPEG)/ios-arm64
	app/ios/build.sh device $(FFMPEG)/ios-arm64 $(PHONE)/mod/go.mod $(PHONE)/tools $(PHONE)/ios $(VERSION)
	$(PACK) programs $(PHONE)/ios
	cp "$(PHONE)/ios/Serifu for iPhone.ipa" $(PACKAGES)/
	$(PACK) sizes "$(PACKAGES)/Serifu for iPhone.ipa"

# All tests again, built as for a phone. Only on a Mac so far, because ffmpeg's libraries have to be there.
test-inside: shell | $(FFMPEG)/darwin-arm64-lib
	export CGO_CFLAGS="-I$(abspath $(FFMPEG))/darwin-arm64-lib/include" CGO_LDFLAGS="-L$(abspath $(FFMPEG))/darwin-arm64-lib/lib"; \
		go vet $(INSIDE) ./internal/... ./cmd/serifu-phone && go test -race $(INSIDE) ./internal/...

# On Windows and on phones ani-cli runs in Serifu's own shell (internal/anicli/within.go). That is a library
# which needs a few corrections, so what has it is built with another go.mod: OWN_SHELL.
shell:
	go run packaging/phone/shell.go $(PARTS)/phone/mod

test-own: shell
	SERIFU_SHELL=own go test -race $(OWN_SHELL) -tags ownshell ./internal/shell ./internal/anicli

# ani-cli and the pieces listed in packaging/parts.txt, and the pictures.
parts:
	$(PACK) parts $(PARTS)
	go run ./packaging/draw $(ART)

# The ffmpegs that the last good run of the workflow built. They take minutes to make.
fetch-parts:
	rm -rf $(PARTS)/fetched
	gh run download $$(gh run list $(REPO) --workflow packages.yml --branch main --status success -L 1 --json databaseId --jq '.[0].databaseId') $(REPO) -n ffmpeg -D $(PARTS)/fetched
	install -d $(FFMPEG)
	cp -R $(PARTS)/fetched/* $(FFMPEG)/
	rm -rf $(PARTS)/fetched
REPO = $(if $(GH_REPO),-R $(GH_REPO))

$(FFMPEG)/%:
	packaging/ffmpeg/build.sh $* $(FFMPEG)/$*.new
	rm -rf $@ && mv $(FFMPEG)/$*.new $@
.PRECIOUS: $(FFMPEG)/%

# makensis on a Mac falls over without a UTF-8 locale.
windows: parts shell | $(FFMPEG)/windows-amd64
	rm -rf $(WIN) "$(PACKAGES)/Serifu for Windows.zip"
	install -d $(WIN)/stage/tools $(PACKAGES)
	go run ./packaging/winres -version $(VERSION) -icon $(ART)/Serifu.ico -o cmd/serifu-app/rsrc_windows_amd64.syso
	GOOS=windows GOARCH=amd64 $(PACKAGE_BUILD) $(OWN_SHELL) -ldflags '$(LDFLAGS) -H windowsgui' -o $(WIN)/stage/Serifu.exe ./cmd/serifu-app; \
		s=$$?; rm -f cmd/serifu-app/rsrc_windows_amd64.syso; exit $$s
	install -m 755 $(PARTS)/ani-cli $(PARTS)/busybox.exe $(FFMPEG)/windows-amd64/ffmpeg.exe $(WIN)/stage/tools
	$(PACK) licences $(WIN)/stage/Licences.txt $(PARTS) ffmpeg GPL-3 GPL-2 $(LICENCES) go-webview2 sh
	$(PACK) programs $(WIN)/stage
	LC_ALL=$(if $(filter Darwin,$(ON)),en_US,C).UTF-8 makensis -V2 -WX -DVERSION=$(VERSION) -DSTAGE=$(abspath $(WIN)/stage) -DART=$(abspath $(ART)) \
		-DWEBVIEW=$(abspath $(PARTS)/webview2.exe) "-DOUT=$(abspath $(WIN))/Serifu Setup.exe" packaging/windows/installer.nsi
	sed 's/$$/\r/' "packaging/windows/How to install.txt" > "$(WIN)/How to install.txt"
	$(PACK) zip "$(PACKAGES)/Serifu for Windows.zip" "$(WIN)/Serifu Setup.exe" "$(WIN)/How to install.txt"

# Both kinds of Mac in one app, and its signature must hold after the app was copied out of the image.
# The page and the catalogue are not in the two programs, but once in Resources (internal/data).
dmg: parts $(PARTS)/Serifu.icns | $(FFMPEG)/darwin-universal
	rm -rf $(MAC) "$(PACKAGES)/Serifu for Mac.dmg"
	install -d $(MAC)/arm64 $(MAC)/amd64 $(MAC)/image/.background $(MAC)/image/Serifu.app/Contents/Resources $(PACKAGES)
	$(PACK) page $(MAC)/image/Serifu.app/Contents/Resources/page.zip web/dist
	install -m 644 internal/find/titles.txt $(MAC)/image/Serifu.app/Contents/Resources/titles.txt
	page=$$($(PACK) describe $(MAC)/image/Serifu.app/Contents/Resources/page.zip) && \
	titles=$$($(PACK) describe $(MAC)/image/Serifu.app/Contents/Resources/titles.txt) && \
	for a in arm64 amd64; do \
		GOOS=darwin GOARCH=$$a $(PACKAGE_BUILD) -tags apart -ldflags "$(LDFLAGS) -X serifu/internal/data.page=$$page -X serifu/internal/data.titles=$$titles" -o $(MAC)/$$a/server ./cmd/serifu && \
		swiftc -O -wmo -swift-version 5 -target $$(echo $$a | sed s/amd64/x86_64/)-apple-macos14.0 -Xlinker -dead_strip -o $(MAC)/$$a/Serifu $(SWIFT) && \
		strip -x $(MAC)/$$a/Serifu || exit 1; done
	install -d $(MAC)/image/Serifu.app/Contents/MacOS $(MAC)/image/Serifu.app/Contents/Helpers $(MAC)/image/Serifu.app/Contents/Resources/tools
	lipo -create $(MAC)/arm64/Serifu $(MAC)/amd64/Serifu -output $(MAC)/image/Serifu.app/Contents/MacOS/Serifu
	lipo -create $(MAC)/arm64/server $(MAC)/amd64/server -output $(MAC)/image/Serifu.app/Contents/Helpers/serifu
	install -m 755 $(FFMPEG)/darwin-universal/ffmpeg $(MAC)/image/Serifu.app/Contents/Helpers/ffmpeg
	strip $(MAC)/image/Serifu.app/Contents/Helpers/ffmpeg 2>/dev/null # the names in it are 30 KB. It is signed below
	install -m 755 $(PARTS)/ani-cli $(MAC)/image/Serifu.app/Contents/Resources/tools/ani-cli
	$(PACK) icon $(MAC)/image/Serifu.app/Contents/Resources/Serifu.icns $(PARTS)/Serifu.icns
	$(PACK) licences $(MAC)/image/Serifu.app/Contents/Resources/Licences.txt $(PARTS) ffmpeg GPL-3 $(LICENCES)
	sed 's/>VERSION</>$(VERSION)</' app/Info.plist > $(MAC)/image/Serifu.app/Contents/Info.plist
	$(PACK) programs $(MAC)/image/Serifu.app
	xattr -cr $(MAC)/image/Serifu.app
	codesign --force --sign - --identifier app.serifu.mac.server $(MAC)/image/Serifu.app/Contents/Helpers/serifu
	codesign --force --sign - --identifier app.serifu.mac.ffmpeg $(MAC)/image/Serifu.app/Contents/Helpers/ffmpeg
	codesign --force --sign - $(MAC)/image/Serifu.app
	codesign --verify --deep --strict $(MAC)/image/Serifu.app
	ln -s /Applications $(MAC)/image/Applications
	cp "packaging/mac/How to install.txt" $(MAC)/image/
	swiftc $(SWIFTFLAGS) -o $(MAC)/background packaging/mac/background.swift
	$(MAC)/background $(MAC)/image/.background/background.tiff
	hdiutil create -quiet -ov -fs HFS+ -format UDRW -volname Serifu -srcfolder $(MAC)/image $(MAC)/rw.dmg
	install -d $(MAC)/mnt
	hdiutil attach -quiet -nobrowse -noautoopen -mountpoint $(MAC)/mnt $(MAC)/rw.dmg
	go run ./packaging/mac $(MAC)/mnt Serifu; s=$$?; rm -rf $(MAC)/mnt/.fseventsd $(MAC)/mnt/.Trashes; \
		hdiutil detach -quiet $(MAC)/mnt || { sleep 3; hdiutil detach -quiet -force $(MAC)/mnt; }; exit $$s
	hdiutil convert -quiet -ov -format ULMO -o "$(PACKAGES)/Serifu for Mac.dmg" $(MAC)/rw.dmg
	rm -f $(MAC)/rw.dmg
	$(PACK) sizes "$(PACKAGES)/Serifu for Mac.dmg"

# What the .deb and the AppImage both hold, under /usr.
define linux-tree
	rm -rf $(1)
	install -d $(1)/usr/bin $(1)/usr/lib/serifu/tools $(1)/usr/share/applications $(1)/usr/share/metainfo $(1)/usr/share/doc/serifu
	GOOS=linux GOARCH=amd64 $(PACKAGE_BUILD) -ldflags '$(LDFLAGS)' -o $(1)/usr/lib/serifu/serifu ./cmd/serifu-app
	install -m 755 $(PARTS)/ani-cli $(FFMPEG)/linux-amd64/ffmpeg $(1)/usr/lib/serifu/tools
	ln -s ../lib/serifu/serifu $(1)/usr/bin/serifu
	install -m 644 packaging/linux/serifu.desktop $(1)/usr/share/applications/
	sed "s/VERSION/$(VERSION)/;s/DATE/$$(date -u +%Y-%m-%d)/" packaging/linux/app.serifu.Serifu.metainfo.xml > $(1)/usr/share/metainfo/app.serifu.Serifu.metainfo.xml
	for s in 16 24 32 48 64 128 256 512; do \
		install -d $(1)/usr/share/icons/hicolor/$${s}x$$s/apps && install -m 644 $(ART)/icon-$$s.png $(1)/usr/share/icons/hicolor/$${s}x$$s/apps/serifu.png || exit 1; done
	$(PACK) programs $(1)/usr/lib/serifu
endef

linux: deb $(if $(filter Linux,$(ON)),appimage)

deb: parts | $(FFMPEG)/linux-amd64
	install -d $(PACKAGES)
	$(call linux-tree,$(DEB))
	install -m 644 packaging/linux/chrome-127.0.0.1__-Default.desktop $(DEB)/usr/share/applications/
	$(PACK) licences $(DEB)/usr/share/doc/serifu/copyright $(PARTS) ffmpeg GPL-3 $(LICENCES)
	cp -R packaging/linux/DEBIAN $(DEB)/DEBIAN
	chmod 755 $(DEB)/DEBIAN/post*
	rm -f $(PACKAGES)/serifu_*_amd64.deb
	$(PACK) deb $(PACKAGES)/serifu_$(VERSION)_amd64.deb $(VERSION) $(DEB)

appimage: parts | $(FFMPEG)/linux-amd64
	install -d $(PACKAGES)
	$(call linux-tree,$(APPDIR))
	$(PACK) licences $(APPDIR)/Licences.txt $(PARTS) ffmpeg GPL-3 AppImage-runtime $(LICENCES)
	ln -s usr/bin/serifu $(APPDIR)/AppRun
	cp packaging/linux/serifu.desktop $(APPDIR)/
	cp $(ART)/icon-256.png $(APPDIR)/serifu.png
	ln -s serifu.png $(APPDIR)/.DirIcon
	mksquashfs $(APPDIR) $(PARTS)/serifu.squashfs -root-owned -noappend -no-progress -quiet -comp zstd -Xcompression-level 22 -b 1M
	cat $(PARTS)/runtime-x86_64 $(PARTS)/serifu.squashfs > "$(PACKAGES)/Serifu for Linux.AppImage"
	chmod 755 "$(PACKAGES)/Serifu for Linux.AppImage"
	rm $(PARTS)/serifu.squashfs
