PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
FORCE ?=
SIGN_ID ?= devhub-dev

.PHONY: build install test lint dev fixed frontend backend e2e typecheck hotkey

# Args for bin/devhub in `make dev` / `make fixed` (see COMMANDS.md).
DEVHUB_ARGS ?= daemon

# Belt-and-suspenders: process APIs are ps/lsof (no CGO). Keep CGO off in make.
export CGO_ENABLED := 0

HOTKEY_SRCS := hotkey/main.swift hotkey/TapDetector.swift hotkey/PanelPid.swift hotkey/ClientLookup.swift

build:
	go build -o bin/devhub ./cmd/devhub

hotkey: bin/devhub-hotkey

bin/devhub-hotkey: $(HOTKEY_SRCS)
	@mkdir -p bin
	swiftc -O -o $@ $(HOTKEY_SRCS) -framework Cocoa -framework ApplicationServices
	@if security find-identity -v -p codesigning 2>/dev/null | grep -F '"$(SIGN_ID)"' >/dev/null; then \
		codesign -s "$(SIGN_ID)" -f --identifier com.rushikesh.devhub.hotkey --timestamp=none $@; \
	else \
		echo 'devhub-dev signing identity not found; Accessibility will be re-requested after each rebuild. See docs/hotkey.md'; \
		codesign -s - -f --identifier com.rushikesh.devhub.hotkey $@; \
	fi

install: build bin/devhub-hotkey
	@set -e; \
	if mkdir -p "$(BINDIR)" 2>/dev/null && [ -w "$(BINDIR)" ]; then dest="$(BINDIR)"; \
	elif mkdir -p "$(HOME)/bin" && [ -w "$(HOME)/bin" ]; then dest="$(HOME)/bin"; echo "PREFIX $(BINDIR) not writable; using $$dest"; \
	else echo "could not write $(BINDIR) or $(HOME)/bin; binary is at ./bin/devhub"; exit 1; fi; \
	install -m 755 bin/devhub "$$dest/devhub"; \
	echo "installed $$dest/devhub"; \
	copy_hotkey() { \
		d="$$1"; \
		if [ -f "$$d/devhub-hotkey" ] && [ "$$(shasum -a 256 bin/devhub-hotkey | awk '{print $$1}')" = "$$(shasum -a 256 "$$d/devhub-hotkey" | awk '{print $$1}')" ]; then \
			echo "devhub-hotkey up to date"; \
		else \
			cp -p bin/devhub-hotkey "$$d/devhub-hotkey"; \
			echo "installed $$d/devhub-hotkey"; \
		fi; \
	}; \
	copy_hotkey "$$dest"; \
	homebin="$(HOME)/bin"; \
	if [ "$$dest" != "$$homebin" ] && mkdir -p "$$homebin" 2>/dev/null && [ -w "$$homebin" ]; then \
		install -m 755 bin/devhub "$$homebin/devhub"; echo "installed $$homebin/devhub"; \
		copy_hotkey "$$homebin"; \
	fi; \
	devlink="$$dest/dev"; \
	if [ -L "$$devlink" ]; then \
		target=$$(readlink "$$devlink"); \
		if [ "$$target" = "devhub" ] || [ "$$target" = "$$dest/devhub" ]; then \
			echo "symlink $$devlink -> $$target"; \
			exit 0; \
		fi; \
		if [ -z "$(FORCE)" ]; then \
			echo "warning: $$devlink is a symlink to $$target; skip (FORCE=1 to overwrite)"; \
			exit 0; \
		fi; \
	elif [ -e "$$devlink" ]; then \
		if [ -z "$(FORCE)" ]; then \
			echo "warning: $$devlink exists; skip (FORCE=1 to overwrite)"; \
			ls -l "$$devlink"; \
			exit 0; \
		fi; \
	fi; \
	found=$$(command -v dev 2>/dev/null || true); \
	if [ -n "$$found" ] && [ "$$found" != "$$devlink" ] && [ -z "$(FORCE)" ]; then \
		echo "warning: 'dev' already on PATH at $$found; skip symlink (FORCE=1 to create $$devlink anyway)"; \
		ls -l "$$found" 2>/dev/null || true; \
		exit 0; \
	fi; \
	ln -sfn devhub "$$devlink"; \
	echo "linked $$devlink -> devhub"

test:
	go test ./...

lint:
	go vet ./...

typecheck:
	go build ./...

# Common commands (COMMANDS.md). dev/backend rebuild and restart on change; fixed builds once.
dev:
	@./scripts/dev.sh $(DEVHUB_ARGS)

backend: dev

fixed: build
	./bin/devhub $(DEVHUB_ARGS)

frontend:
	@echo "agent-api has no frontend (Go CLI + daemon); not applicable."

e2e:
	@echo "agent-api has no e2e suite; nothing to run."
