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
# No icon packs are shipped: comms-mail draws desktop-ui's own icons (the
# Classic and Sharp sets) or a set the user installed, and its logo
# (logo-normal.png). The upstream packs of desktop-ui-icons went on
# 2026-11-13 (the owner: no third-party notices).

GO        ?= go
BIN       ?= bin
GOFRAMEWORK ?= $(HOME)/go/src/goframework.io

.PHONY: all build demo install test vet clean workspace

all: build

build:
	$(GO) build -o $(BIN)/comms-maild ./cmd/comms-maild
	$(GO) build -o $(BIN)/comms-mail ./cmd/comms-mail
	$(GO) build -o $(BIN)/comms-mail-tui ./cmd/comms-mail-tui
	$(GO) build -o $(BIN)/comms-mail-wui ./cmd/comms-mail-wui

# demo builds comms-mail-demo (the daemon and the window in one process,
# over a seeded in-memory store): for trying it out and for screenshots.
# It is not part of the release, so build and install leave it out.
demo:
	$(GO) build -o $(BIN)/comms-mail-demo ./cmd/comms-mail-demo

install:
	$(GO) install ./cmd/comms-maild ./cmd/comms-mail ./cmd/comms-mail-tui ./cmd/comms-mail-wui

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

clean:
	rm -rf $(BIN)

# workspace writes go.work: this module and every module of the goframework.io
# workspace at $(GOFRAMEWORK), with the workspace's own replacements. Run it
# again when the workspace gains a module.
workspace:
	python3 '$(GOFRAMEWORK)/tools/app-workspace.py' .
