.PHONY: check gate hook e2e-affected gen gen-check fmt format lint typecheck behaviours designdoc rules guard eval-gate test ui dev eval eval-affected e2e-ui e2e-sandbox e2e-jobs race stress app e2e-app e2e-window

BIN = node_modules/.bin
GOFMT = $(shell cd backend && go env GOROOT)/bin/gofmt

# make check runs scripts/check, the same gate the Stop hook runs.
check:
	@scripts/check

# Fail-fast, cheapest first. Prints how long it took, pass or fail: the target is about a minute.
gate:
	@start=$$(date +%s); $(MAKE) gen-check fmt lint typecheck behaviours designdoc rules guard eval-gate test; s=$$?; \
	echo "make check: $$(($$(date +%s) - start)) s"; exit $$s

# The Stop hook's fast subset (scripts/check --hook): the cheap stages (Biome errors only), then the
# untagged tests the change touches (scripts/affected --quick, REEF_HOOK in scripts/gotest).
hook: BIOME_FLAGS = --diagnostic-level=error
hook: gen-check fmt lint typecheck behaviours designdoc rules guard
	@REEF_HOOK=1 scripts/affected --quick

# Before a PR: the tests the change touches, all tags but eval and window (scripts/affected). Then
# the tests the branch adds are repeated, which only reports (scripts/repeat-new); also after a failure,
# as some tests can't pass on Linux, but not after Ctrl-C (130).
e2e-affected:
	@scripts/affected; s=$$?; [ $$s -eq 130 ] || scripts/repeat-new; exit $$s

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
	$(BIN)/biome format $(BIOME_FLAGS) .

format: node_modules
	$(GOFMT) -w backend
	$(BIN)/biome check --write .

lint: node_modules
	cd backend && go vet -tags ui,jobs,sandbox,eval,window ./... && go tool golangci-lint run --allow-serial-runners --build-tags ui,jobs,sandbox,eval,window ./...
	$(BIN)/biome lint $(BIOME_FLAGS) .

typecheck: node_modules
	cd engine && ../$(BIN)/tsc -p .
	cd web && ../$(BIN)/tsc -p .
	cd e2e && ../$(BIN)/tsc -p .

behaviours:
	@scripts/behaviours

designdoc:
	@scripts/designdoc

rules:
	@scripts/rules

# The guard runs from main, so a branch can't weaken it. Not in CI: there .github/workflows/guard.yml
# runs it, and a PR it stops can go on once the owner approves.
guard:
	@git fetch -q origin main 2>/dev/null || true
	@if [ -n "$$GITHUB_ACTIONS" ]; then echo "guard: skipped, the guard workflow runs it"; \
	elif git cat-file -e origin/main:scripts/guard 2>/dev/null; then git show origin/main:scripts/guard | sh; \
	else echo "guard: skipped, origin/main has no scripts/guard yet"; fi

# A branch that changes what an eval case reads must carry a baseline with that case recorded.
# Runs origin/main's scripts/eval-gate, as guard does, so a branch can't weaken its own gate.
eval-gate:
	@if git cat-file -e origin/main:scripts/eval-gate 2>/dev/null; then git show origin/main:scripts/eval-gate | bash -s; \
	else echo "eval-gate: origin/main has no scripts/eval-gate yet, running this branch's"; scripts/eval-gate; fi

ENGINE = engine/dist/reef-engine

# Rebuilt only when engine/ changes. The tests run the compiled binary, as the app does.
$(ENGINE): node_modules $(shell find engine/src -type f) engine/package.json
	cd engine && bun build --compile src/main.ts --outfile dist/reef-engine

# Safety nets at 3-5x each suite's time on this Mac; CI's 3-core runner is slower and passes its
# own (ci.yml).
TEST_TIMEOUT = 300s
UI_TIMEOUT = 10m
JOBS_TIMEOUT = 5m
SANDBOX_TIMEOUT = 2m
RACE_TIMEOUT = 15m

# scripts/gotest: one heavy suite at a time, gotestsum's output, records in .test-results/check/.
test: $(ENGINE)
	REEF_ENGINE=$(CURDIR)/$(ENGINE) scripts/gotest check -shuffle=on -timeout=$(TEST_TIMEOUT) ./...

UI = backend/cmd/reefd/ui/index.html

ui: $(UI)

# Rebuilt only when web/ changes. reefd embeds backend/cmd/reefd/ui.
$(UI): node_modules $(shell find web -path web/node_modules -prune -o -path web/dist -prune -o -type f -print)
	cd web && bun x vite build
	find backend/cmd/reefd/ui -mindepth 1 ! -name .gitkeep -delete
	cp -R web/dist/. backend/cmd/reefd/ui/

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
# each on temp homes (backend/e2e/*_eval_test.go). RUN picks the eval tests: none runs both,
# affected the cases scripts/eval-gate todo lists, tidy or tidy/<case id> the tidy cases, grader the grader's calibration
# against the owner's labels, anything else the scenarios whose name has it (setup, brief_ledger;
# spaces are _). go test exits 0 when -run matches nothing, so each RUN names a test that exists and
# TestEval and TestEvalTidy fail when no case ran, unless REEF_EVAL_AREAS filtered every case out (they
# log it, and scripts/eval-gate record then finds no results). They write their results as JSON to
# REEF_EVAL_OUT, with the -run filter so a partial run shows. scripts/eval-gate record reads them.
# scripts/eval-spend caps what a PR spends: it refuses a run that doesn't fit, before the last results
# are removed, and drops the cases the cap stopped (backend/e2e/eval_spend_test.go) from the new ones.
EVAL_RUN = $(if $(RUN),$(if $(filter affected,$(RUN)),$(or $(shell scripts/eval-gate pattern),^$$),$(if $(filter tidy,$(RUN)),^TestEvalTidy$$,$(if $(filter tidy/%,$(RUN)),^TestEvalTidy$$/^tidy_held-out$$/^$(RUN:tidy/%=%),$(if $(filter grader,$(RUN)),^TestGraderCalibration$$,^TestEval$$/scenarios/$(RUN))))),^(TestEval|TestEvalTidy)$$)

# The dollars one PR may spend on evals; only the owner's yes raises it (make eval EVAL_CAP=45).
EVAL_CAP = 30

eval: $(ENGINE)
	left=$$(EVAL_CAP=$(EVAL_CAP) scripts/eval-spend left '$(RUN)') && \
	rm -rf .test-results/eval && \
	mkdir -p .test-results/eval && if [ -n "$$REEF_EVAL_PERSONA" ]; then echo calibration-persona; else scripts/eval-gate hash; fi > .test-results/eval/inputs && \
	{ (cd backend && REEF_EVAL_LEFT=$$left REEF_EVAL_LEDGER="$$(../scripts/eval-spend ledger)" REEF_EVAL_BRANCH="$$(../scripts/eval-spend branch)" \
		REEF_ENGINE=$(CURDIR)/$(ENGINE) REEF_EVAL_OUT=$(CURDIR)/.test-results/eval go test -tags eval -count=1 -parallel 3 -timeout=60m -v -run '$(EVAL_RUN)' ./e2e); st=$$?; \
	if [ -f .test-results/eval/capped ]; then scripts/eval-spend trim; else exit $$st; fi; }

# The cases whose inputs this branch changes against origin/main (evals/areas) and that are not recorded
# since, as make eval runs them. scripts/eval-gate todo prints the list without running them.
eval-affected:
	@todo=$$(scripts/eval-gate todo) || exit 1; \
	if [ -z "$$todo" ]; then echo "eval-affected: no eval case is left to run for this branch's diff"; exit 0; fi; \
	printf 'eval-affected: running these cases\n%s\n' "$$todo"; \
	$(MAKE) eval RUN=affected

CHROMIUM = e2e/node_modules/.chromium

$(CHROMIUM): node_modules e2e/package.json
	cd e2e && bun x playwright install --only-shell chromium
	@touch $@

e2e-ui: $(UI) $(ENGINE) $(CHROMIUM)
	REEF_ENGINE=$(CURDIR)/$(ENGINE) scripts/gotest e2e-ui -tags ui -count=1 -timeout=$(UI_TIMEOUT) -run TestUI ./e2e

e2e-sandbox: $(ENGINE)
	REEF_ENGINE=$(CURDIR)/$(ENGINE) scripts/gotest e2e-sandbox -tags sandbox -count=1 -timeout=$(SANDBOX_TIMEOUT) -run TestSandbox ./e2e

# The rest of the jobs tests; make check runs the few in TestJobs. Run before each PR.
e2e-jobs: $(ENGINE)
	REEF_ENGINE=$(CURDIR)/$(ENGINE) scripts/gotest e2e-jobs -tags jobs -count=1 -timeout=$(JOBS_TIMEOUT) -run 'TestJobsMore|TestJobsPush|TestJobsResearch|TestJobsArtifacts' ./e2e

# GOFLAGS makes the reefd the e2e tests build race-built too. It skips scripts/gotest, so no test is
# rerun, but takes its lock (every e2e suite builds the same reefd), and fails on any data race in
# the output even when go test exits 0.
race: SHELL = bash
race:
	@. scripts/heavylock race; make -s $(ENGINE) || exit 1; log=$$(mktemp); trap 'heavyfree; rm -rf "$$log"' EXIT; set -o pipefail; st=0; \
	export GOFLAGS=-race REEF_ENGINE=$(CURDIR)/$(ENGINE); cd backend; \
	heavy go test -v -count=1 -timeout=$(RACE_TIMEOUT) ./... 2>&1 | tee -a "$$log" || st=1; \
	heavy go test -v -count=1 -timeout=$(RACE_TIMEOUT) -tags jobs,sandbox -run '^(TestJobs(More|Push|Research|Artifacts)|TestSandbox)$$' ./e2e 2>&1 | tee -a "$$log" || st=1; \
	if grep -q 'WARNING: DATA RACE' "$$log"; then echo "race: data race found"; st=1; fi; exit $$st

# Weekly: each test in scripts/quarantine.txt, 20 times, through its suite's target. Each entry then
# ends in a PR: fix the test, fix the code, or remove the entry.
stress:
	@for s in $$(awk '!/^#/ && NF {print $$1}' scripts/quarantine.txt | sort -u); do \
		REEF_STRESS=1 $(MAKE) $$(if [ $$s = check ]; then echo test; else echo $$s; fi) || st=1; done; exit $${st:-0}

# The sidecars are named for the host triple; Tauri strips it in the bundle.
TRIPLE = $(shell rustc -vV | sed -n 's/^host: //p')
BINARIES = desktop/src-tauri/binaries

app: $(UI) $(ENGINE)
	mkdir -p $(BINARIES)
	cd backend && go build -o ../$(BINARIES)/reefd-$(TRIPLE) ./cmd/reefd
	cp $(ENGINE) $(BINARIES)/reef-engine-$(TRIPLE)
	cd desktop && bunx tauri build --bundles app $(TAURI_ARGS)

APP = $(CURDIR)/desktop/src-tauri/target/release/bundle/macos/Reef Bot.app
IN_APP = REEF_APP="$(APP)" REEF_REEFD="$(APP)/Contents/MacOS/reefd" REEF_ENGINE="$(APP)/Contents/MacOS/reef-engine"

# Every Playwright flow on the reefd and engine inside the app that make app built, in WebKit.
e2e-app: node_modules
	cd e2e && bun x playwright install webkit
	PW_VIDEO=1 REEF_BROWSER=webkit $(IN_APP) scripts/gotest e2e-app -tags ui -count=1 -timeout=$(UI_TIMEOUT) -run TestUI ./e2e

# The same app used through its own window, with real clicks and keys. Only on a GitHub Mac
# (.github/workflows/mac-app.yml): it takes over the screen.
e2e-window:
	$(IN_APP) scripts/gotest e2e-window -tags window -count=1 -timeout=$(UI_TIMEOUT) -run TestWindow ./e2e
