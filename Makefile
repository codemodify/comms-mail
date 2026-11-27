# comms-mail's window is built on goframework.io's desktop-ui. What
# uitoolkit chose with build tags, desktop-ui chooses by import, in
# cmd/comms-mail-gui and cmd/comms-mail-demo (and mailui's tests): every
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

# The OAuth clients (the apps registered with Google and Microsoft) that
# let Gmail and Microsoft 365 sign in out of the box. Never written here or
# anywhere in the repository: the release build passes them in its
# environment (make reads environment variables as its own), and they go
# into comms-maild, the one program that signs in, by -ldflags -X.
# docs/oauth.md says what is registered and how. Without them comms-mail
# still builds and runs; a sign-in then wants an id from the environment,
# ~/.config/comms-mail/oauth-clients.json or the account form.
OAUTH_GOOGLE_CLIENT_ID     ?=
OAUTH_GOOGLE_CLIENT_SECRET ?=
OAUTH_MICROSOFT_CLIENT_ID  ?=
MAILCORE := github.com/codemodify/comms-mail/mailcore
OAUTH_LDFLAGS := -X '$(MAILCORE).oauthGoogleClientID=$(OAUTH_GOOGLE_CLIENT_ID)' \
	-X '$(MAILCORE).oauthGoogleClientSecret=$(OAUTH_GOOGLE_CLIENT_SECRET)' \
	-X '$(MAILCORE).oauthMicrosoftClientID=$(OAUTH_MICROSOFT_CLIENT_ID)'

.PHONY: all build demo install test vet clean workspace

all: build

build:
	$(GO) build -ldflags "$(OAUTH_LDFLAGS)" -o $(BIN)/comms-maild ./cmd/comms-maild
	$(GO) build -o $(BIN)/comms-mail-gui ./cmd/comms-mail-gui
	$(GO) build -o $(BIN)/comms-mail-tui ./cmd/comms-mail-tui
	$(GO) build -o $(BIN)/comms-mail-wui ./cmd/comms-mail-wui

# demo builds comms-mail-demo (the daemon and the window in one process,
# over a seeded in-memory store): for trying it out and for screenshots.
# It is not part of the release, so build and install leave it out.
demo:
	$(GO) build -ldflags "$(OAUTH_LDFLAGS)" -o $(BIN)/comms-mail-demo ./cmd/comms-mail-demo

install:
	$(GO) install -ldflags "$(OAUTH_LDFLAGS)" ./cmd/comms-maild
	$(GO) install ./cmd/comms-mail-gui ./cmd/comms-mail-tui ./cmd/comms-mail-wui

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
