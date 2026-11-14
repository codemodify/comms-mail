# comms-mail's window is built on goframework.io's desktop-ui. What
# uitoolkit chose with build tags, desktop-ui chooses by import, in
# cmd/comms-mail and cmd/comms-mail-demo (and mailui's tests): every
# window system (desktop-ui-platform-all), every theme engine
# (desktop-ui-themes-all), so the window follows the theme chosen for all
# desktop-ui apps (~/.config/goframework-desktop-ui/look.json) or its own
# (Settings › Appearance), and complex text with colour emoji
# (desktop-ui-text-complex): mail comes in every script, so a rune the
# interface face lacks is borrowed from an installed face, Arabic, Hebrew
# and the Indic scripts are shaped and laid out right to left, lines break
# where Unicode allows, and emoji are drawn in colour. The daemon has no
# window and imports none of it.
#
# Until goframework.io publishes desktop-ui, comms-mail builds against a
# local checkout of the goframework.io workspace, beside this one under
# ~/go/src, through a go.work that uses every module of it (`make
# workspace` writes it, with the workspace's tools/app-workspace.py; it is
# this machine's, so it stays out of git). Build offline (GOPROXY=off), so a
# module the workspace lacks fails instead of coming from the last
# published release.
#
# The icon packs come from desktop-ui-icons and go beside the binaries, in
# $(BIN)/../share/comms-mail/icons/<set>/, where comms-mail looks for them
# after the user's own icon sets (mailui.UseShippedArt). Nothing is copied
# into ~/.config: that directory is the user's.

GO        ?= go
BIN       ?= bin
SHARE     ?= $(BIN)/../share/comms-mail
ICON_SETS ?= heroicons lucide material-symbols phosphor tabler
ICONS      = goframework.io/desktop-ui-icons
GOFRAMEWORK ?= $(HOME)/go/src/goframework.io

.PHONY: all build demo icons install test vet clean workspace

all: build

build:
	$(GO) build -o $(BIN)/comms-maild ./cmd/comms-maild
	$(GO) build -o $(BIN)/comms-mail ./cmd/comms-mail
	$(GO) build -o $(BIN)/comms-mail-tui ./cmd/comms-mail-tui
	$(GO) build -o $(BIN)/comms-mail-wui ./cmd/comms-mail-wui
	$(MAKE) --no-print-directory icons SHARE='$(SHARE)'

# demo builds comms-mail-demo (the daemon and the window in one process,
# over a seeded in-memory store): for trying it out and for screenshots.
# It is not part of the release, so build and install leave it out.
demo:
	$(GO) build -o $(BIN)/comms-mail-demo ./cmd/comms-mail-demo

# The module cache is read-only, so the copies are made writable for the
# next build to replace.
icons:
	@src=$$($(GO) list -m -f '{{.Dir}}' $(ICONS)); \
	if [ -z "$$src" ]; then $(GO) mod download $(ICONS) && src=$$($(GO) list -m -f '{{.Dir}}' $(ICONS)); fi; \
	chmod -R u+w '$(SHARE)/icons' 2>/dev/null; rm -rf '$(SHARE)/icons'; \
	mkdir -p '$(SHARE)/icons' && \
	for s in $(ICON_SETS); do cp -R "$$src/$$s" '$(SHARE)/icons/' || exit 1; done && \
	chmod -R u+w '$(SHARE)/icons' && \
	echo "icons: $(ICON_SETS) from $$src -> $(SHARE)/icons"

install:
	$(GO) install ./cmd/comms-maild ./cmd/comms-mail ./cmd/comms-mail-tui ./cmd/comms-mail-wui
	@gobin=$$($(GO) env GOBIN); [ -n "$$gobin" ] || gobin=$$($(GO) env GOPATH)/bin; \
	$(MAKE) --no-print-directory icons SHARE="$$gobin/../share/comms-mail"

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

clean:
	rm -rf $(BIN)
	chmod -R u+w '$(SHARE)' 2>/dev/null; rm -rf '$(SHARE)'

# workspace writes go.work: this module and every module of the goframework.io
# workspace at $(GOFRAMEWORK), with the workspace's own replacements. Run it
# again when the workspace gains a module.
workspace:
	python3 '$(GOFRAMEWORK)/tools/app-workspace.py' .
