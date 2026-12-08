.PHONY: check gate gen gen-check fmt format lint typecheck behaviours guard test ui dev eval e2e-ui e2e-sandbox e2e-jobs app release

BIN = node_modules/.bin
GOFMT = $(shell cd backend && go env GOROOT)/bin/gofmt

# make check runs scripts/check, the same gate the Stop hook runs.
check:
	@scripts/check

# Fail-fast, cheapest first. Prints how long it took, pass or fail: the target is about a minute.
gate:
	@start=$$(date +%s); $(MAKE) gen-check fmt lint typecheck behaviours guard test; s=$$?; \
	echo "make check: $$(($$(date +%s) - start)) s"; exit $$s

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
	cd web && ../$(BIN)/tsc -p .
	cd e2e && ../$(BIN)/tsc -p .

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

TEST_LOG = .test/go-test.json

# The package lines, then the output of every test that didn't pass (one cut off by the timeout
# never does), grouped by test and without go's === lines, so a failure is in the Stop hook's tail.
TEST_SHOW = def key: "\(.Package) \(.Test)"; \
	(map(select(.Test and (.Action == "pass" or .Action == "skip")) | key) | INDEX(.)) as $$ok \
	| map(select((.Action == "output" or .Action == "build-output") and .Output)) as $$out \
	| ($$out[] | select(.Test == null) | .Output), \
	  ($$out | map(select(.Test and ($$ok[key] | not))) | sort_by(key)[] | .Output \
	  | select(startswith("=== ") | not))

# The full go test -json goes to TEST_LOG.
test: $(ENGINE)
	@mkdir -p $(dir $(TEST_LOG))
	cd backend && REEF_ENGINE=$(CURDIR)/$(ENGINE) go test -json -shuffle=on -timeout=300s ./... \
		>$(CURDIR)/$(TEST_LOG); s=$$?; jq -rj -s '$(TEST_SHOW)' $(CURDIR)/$(TEST_LOG); exit $$s

UI = backend/cmd/reefd/ui/index.html

ui: $(UI)

# Rebuilt only when web/ changes. reefd embeds backend/cmd/reefd/ui.
$(UI): node_modules $(shell find web -path web/node_modules -prune -o -path web/dist -prune -o -type f -print)
	cd web && bun x vite build
	rsync -a --delete --exclude .gitkeep web/dist/ backend/cmd/reefd/ui/

# Real model, the owner's claude. reefd runs while its stdin is open; Ctrl-C stops it, then the
# trap stops Vite.
dev: $(ENGINE)
	@mkdir -p .dev/home
	cd backend && go build -o ../.dev/reefd ./cmd/reefd
	@token=$$(openssl rand -hex 16); \
	(cd web && exec bun x --bun vite) & vite=$$!; \
	trap 'kill $$vite' EXIT; \
	echo "Open http://localhost:5173/?token=$$token"; \
	REEF_TOKEN=$$token REEF_ENGINE=$(CURDIR)/$(ENGINE) .dev/reefd --home $(CURDIR)/.dev/home --port 7700

# Real model, the owner's claude, real tokens: the mock-up's scenarios with fake Slack, 3 runs
# each on temp homes (backend/e2e/eval_test.go). RUN=setup runs only the scenarios whose name
# starts with it (spaces are _), as docs/design.md's scoped-eval rule says.
eval: $(ENGINE)
	cd backend && REEF_ENGINE=$(CURDIR)/$(ENGINE) go test -tags eval -count=1 -parallel 3 -timeout=60m -v -run 'TestEval$(if $(RUN),$$/scenarios/$(RUN))' ./e2e

CHROMIUM = e2e/node_modules/.chromium

$(CHROMIUM): node_modules e2e/package.json
	cd e2e && bun x playwright install chromium
	@touch $@

e2e-ui: $(UI) $(ENGINE) $(CHROMIUM)
	cd backend && REEF_ENGINE=$(CURDIR)/$(ENGINE) go test -tags ui -count=1 -run TestUI ./e2e

e2e-sandbox: $(ENGINE)
	cd backend && REEF_ENGINE=$(CURDIR)/$(ENGINE) go test -tags sandbox -count=1 -run TestSandbox ./e2e

# The rest of the jobs tests; make check runs the few in TestJobs. Run before each PR.
e2e-jobs: $(ENGINE)
	cd backend && REEF_ENGINE=$(CURDIR)/$(ENGINE) go test -tags jobs -count=1 -run 'TestJobsMore|TestJobsPush|TestJobsResearch|TestJobsArtifacts' ./e2e

# The sidecars are named for the host triple; Tauri strips it in the bundle.
TRIPLE = $(shell rustc -vV | sed -n 's/^host: //p')
BINARIES = desktop/src-tauri/binaries

app: $(UI) $(ENGINE)
	mkdir -p $(BINARIES)
	cd backend && go build -o ../$(BINARIES)/reefd-$(TRIPLE) ./cmd/reefd
	cp $(ENGINE) $(BINARIES)/reef-engine-$(TRIPLE)
	cd desktop && bunx tauri build --bundles app $(TAURI_ARGS)

# make release VERSION=x.y.z builds and publishes a GitHub release (scripts/release).
release:
	@scripts/release $(VERSION)
