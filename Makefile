.PHONY: check gate gen gen-check fmt format lint typecheck behaviours guard test app

BIN = node_modules/.bin
GOFMT = $(shell cd backend && go env GOROOT)/bin/gofmt

# make check runs scripts/check, the same gate the Stop hook runs.
check:
	@scripts/check

# Fail-fast, cheapest first.
gate: gen-check fmt lint typecheck behaviours guard test

GEN = engine/src/protocol.gen.ts web/src/api.gen.ts

gen:
	cd backend && go tool tygo generate

# Generates into a temp dir and compares, so a stale .gen.ts fails until `make gen` runs.
gen-check:
	@d=$$(mktemp -d) && trap 'rm -r "$$d"' EXIT && \
	sed -e "s#\.\./engine/src/#$$d/#" -e "s#\.\./web/src/#$$d/#" backend/tygo.yaml > $$d/tygo.yaml && \
	(cd backend && go tool tygo --config $$d/tygo.yaml generate) && \
	for f in $(GEN); do cmp -s $$d/$$(basename $$f) $$f || { echo "$$f is stale: run make gen"; exit 1; }; done

node_modules: package.json bun.lock $(wildcard */package.json)
	bun install --frozen-lockfile
	@touch $@

fmt: node_modules
	@files=$$($(GOFMT) -l backend); [ -z "$$files" ] || { echo "not gofmt-ed: $$files"; exit 1; }
	$(BIN)/biome format .

format: node_modules
	$(GOFMT) -w backend
	$(BIN)/biome check --write .

lint: node_modules
	cd backend && go vet ./... && go tool golangci-lint run ./...
	$(BIN)/biome lint .

typecheck: node_modules
	cd engine && ../$(BIN)/tsc -p .

behaviours:
	@scripts/behaviours

# The guard runs from main, so a branch can't weaken it.
guard:
	@if git cat-file -e origin/main:scripts/guard 2>/dev/null; then git show origin/main:scripts/guard | sh; \
	else echo "guard: skipped, origin/main has no scripts/guard yet"; fi

ENGINE = engine/dist/reef-engine

# Rebuilt only when engine/ changes. The tests run the compiled binary, as the app does.
$(ENGINE): node_modules $(shell find engine/src -type f) engine/package.json
	cd engine && bun build --compile src/main.ts --outfile dist/reef-engine

test: $(ENGINE)
	cd backend && REEF_ENGINE=$(CURDIR)/$(ENGINE) go test -shuffle=on -timeout=60s ./...

# The sidecars are named for the host triple; Tauri strips it in the bundle.
TRIPLE = $(shell rustc -vV | sed -n 's/^host: //p')
BINARIES = desktop/src-tauri/binaries

app: $(ENGINE)
	mkdir -p $(BINARIES)
	cd backend && go build -o ../$(BINARIES)/reefd-$(TRIPLE) ./cmd/reefd
	cp $(ENGINE) $(BINARIES)/reef-engine-$(TRIPLE)
	cd desktop && bunx tauri build --bundles app
