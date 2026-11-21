PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
FORCE ?=

.PHONY: build install test lint dev fixed frontend backend e2e typecheck hotkey

# Args for bin/devhub in `make dev` / `make fixed` (see COMMANDS.md).
DEVHUB_ARGS ?= daemon

# Belt-and-suspenders: process APIs are ps/lsof (no CGO). Keep CGO off in make.
export CGO_ENABLED := 0

build:
	go build -o bin/devhub ./cmd/devhub

hotkey:
	@mkdir -p bin
	swiftc -O -o bin/devhub-hotkey hotkey/main.swift hotkey/TapDetector.swift hotkey/PanelPid.swift hotkey/ClientLookup.swift -framework Cocoa -framework ApplicationServices
	codesign -s - -f --identifier com.rushikesh.devhub.hotkey bin/devhub-hotkey

install: build hotkey
	@set -e; \
	if mkdir -p "$(BINDIR)" 2>/dev/null && [ -w "$(BINDIR)" ]; then dest="$(BINDIR)"; \
	elif mkdir -p "$(HOME)/bin" && [ -w "$(HOME)/bin" ]; then dest="$(HOME)/bin"; echo "PREFIX $(BINDIR) not writable; using $$dest"; \
	else echo "could not write $(BINDIR) or $(HOME)/bin; binary is at ./bin/devhub"; exit 1; fi; \
	install -m 755 bin/devhub "$$dest/devhub"; \
	echo "installed $$dest/devhub"; \
	if [ -f bin/devhub-hotkey ]; then install -m 755 bin/devhub-hotkey "$$dest/devhub-hotkey"; echo "installed $$dest/devhub-hotkey"; fi; \
	homebin="$(HOME)/bin"; \
	if [ "$$dest" != "$$homebin" ] && mkdir -p "$$homebin" 2>/dev/null && [ -w "$$homebin" ]; then \
		install -m 755 bin/devhub "$$homebin/devhub"; echo "installed $$homebin/devhub"; \
		if [ -f bin/devhub-hotkey ]; then install -m 755 bin/devhub-hotkey "$$homebin/devhub-hotkey"; echo "installed $$homebin/devhub-hotkey"; fi; \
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
