APP_NAME=shhh
APP_PACKAGE=github.com/rfizzle/shhh
GOCMD=go
GOTEST=$(GOCMD) test
GOVET=$(GOCMD) vet
# Every check runs in one environment, whether a person types the target or
# the quality gate runs it under containment. Nothing inherits a provider
# route, credentials, terminal palette, or executable Git fsmonitor hook from
# the shell that launched it, and the tool caches live under TMPDIR — which a
# contained session already points at its private scratch space, so the gate
# neither needs permission to touch a shared cache nor takes a different
# branch because a developer happened to export a local setting. Git stops
# looking for a repository at TMPDIR, in both its plain and its link-resolved
# spelling, so a temp directory under a checkout is not part of that checkout;
# a bare go test gets the same from internal/hostgit/hostgittest. A contained
# session's TMPDIR is under shhh's own data directory, whose paths shhh's
# readers refuse, so the data directory is pinned inside TMPDIR where no
# sibling temp directory is under it; a bare go test gets the same from
# internal/storage/datadir/datadirtest.
HERMETIC_ENV=env -u SHHH_API_KEY -u SHHH_BASE_URL -u NO_COLOR GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.fsmonitor GIT_CONFIG_VALUE_0= XDG_DATA_HOME=$${TMPDIR:-/tmp}/shhh-test-data GIT_CEILING_DIRECTORIES=$${TMPDIR:-/tmp}:$$(cd $${TMPDIR:-/tmp} && pwd -P) TMPDIR=$${TMPDIR:-/tmp} XDG_CACHE_HOME=$${TMPDIR:-/tmp}/shhh-cache GOLANGCI_LINT_CACHE=$${TMPDIR:-/tmp}/shhh-golangci-lint
# The build tags the other test tiers live behind. vet reads them so a
# contract or integration file that stopped compiling fails here, in the
# gate, rather than in the one CI job that selects it. hostlists is the
# snapshot-age check host-lists-check selects.
TIER_TAGS=contract,integration,hostlists
# gofmt ships with the toolchain but is not always on PATH — a Go installed
# through a version manager leaves it in GOROOT and nowhere else. Falling back
# to GOROOT is what keeps `make fmt` and the gofmt gate from quietly doing
# nothing on a machine where the binary is right there.
# The toolchain's own gofmt is asked first: two Go releases can align the same
# literal differently, so the gofmt that happens to be on PATH can pass a file
# the pinned toolchain (CI's, and prepush's) rejects.
GOFMT ?= $(shell g="$$(go env GOROOT)/bin/gofmt"; if [ -x "$$g" ]; then echo "$$g"; else command -v gofmt 2>/dev/null || echo "$$g"; fi)
GOIMPORTS=goimports
GOLANGCI_LINT=golangci-lint
# Pinned the way golangci-lint is (test.yml spells its version out): a scan whose
# own version floats reports a different set on the same tree. Install it with
# `go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)`.
GOVULNCHECK_VERSION=v1.8.0
GOVULNCHECK=govulncheck
# `make fmt` rewrites files, so its list is a find rather than the index: a Go
# file that has been written but not yet added still has to be formatted. It
# skips dotted directories because a checkout can hold whole working trees
# underneath one — `git worktree` puts them wherever it is told, and a tool
# directory is a common place — and rewriting a file in somebody else's tree is
# precisely the stranger this list must not carry.
PROJECT_GOFILES=$(shell find . -type f -name '*.go' -not -path "./vendor/*" -not -path "./.*")
# The gate only reads, and what it reads is what a commit would carry, so it
# asks git rather than the filesystem. A nested working tree or a scratch file
# beside the source cannot then fail a build for the person who never wrote it.
TRACKED_GOFILES=$(shell git ls-files '*.go')
PROJECT_PACKAGES=$(shell go list ./...)

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS=-s -w -X '$(APP_PACKAGE)/internal/cli.version=$(VERSION)'

ifneq (,$(findstring 256color, ${TERM}))
	RED     := $(shell tput -Txterm setaf 1)
	GREEN   := $(shell tput -Txterm setaf 2)
	YELLOW  := $(shell tput -Txterm setaf 3)
	CYAN    := $(shell tput -Txterm setaf 6)
	MAGENTA := $(shell tput -Txterm setaf 5)
	RESET   := $(shell tput -Txterm sgr0)
else
	RED     :=
	GREEN   :=
	YELLOW  :=
	CYAN    :=
	MAGENTA :=
	RESET   :=
endif

# The shared skills (project-docs, sound-patterns, go-conformance-suite) are
# copies from this sibling repository, recorded in .agents/skills/shared.sum.
SKILLS_SOURCE ?= ../skills

.PHONY: vulncheck prepush prepush-skips prepush-go hooks ci-container all build fmt fmt-check vet lint test test-contract test-integration docs docs-check skills-sync skills-check cross ci eval eval-baseline host-lists host-lists-check third-party-licenses tui-shot tui-check tui-longpath design golden-summary help

all: help

## Build:
# One platform: the released matrix is goreleaser's (.goreleaser.yaml), and
# `make cross` is how a change is checked against it without building it.
build: fmt ## Build the binary for this platform
	@echo "${MAGENTA}Building $(APP_NAME)...${RESET}"
	@CGO_ENABLED=0 $(GOCMD) build -ldflags "$(LDFLAGS)" -o $(APP_NAME) ./cmd/shhh

## Check:
fmt: ## Rewrite every Go file with gofmt and goimports
	@echo "${MAGENTA}Running gofmt...${RESET}"
	@$(GOFMT) -e -s -w $(PROJECT_GOFILES)
	@if command -v $(GOIMPORTS) >/dev/null 2>&1; then \
		echo "${MAGENTA}Running goimports...${RESET}"; \
		$(GOIMPORTS) -e -format-only -w -d $(PROJECT_GOFILES); \
	else \
		echo "${YELLOW}goimports not found, skipping (install: go install golang.org/x/tools/cmd/goimports@latest)${RESET}"; \
	fi

# The same two formatters `make fmt` runs, asked rather than told. A tree that
# is not clean at rest turns the next person's `make fmt` into a diff of
# somebody else's file, which they then either carry into their commit or spend
# a round reverting out of it — so the drift fails here instead, in the build
# that introduced it. Both checks are hard: unlike `make fmt`, this refuses to
# run when a formatter is missing, because a gate that skips itself reports the
# same green as a gate that passed.
fmt-check: ## Fail if any tracked Go file is not gofmt- and goimports-clean
	@echo "${MAGENTA}Checking gofmt...${RESET}"
	@command -v $(GOFMT) >/dev/null 2>&1 || { echo "${RED}gofmt not found at $(GOFMT) — it ships with the Go toolchain${RESET}"; exit 1; }
	@drift="$$($(GOFMT) -e -s -l $(TRACKED_GOFILES))"; \
	if [ -n "$$drift" ]; then \
		echo "${RED}Not gofmt-clean. Run make fmt:${RESET}"; \
		echo "$$drift"; \
		exit 1; \
	fi
	@echo "${MAGENTA}Checking goimports...${RESET}"
	@command -v $(GOIMPORTS) >/dev/null 2>&1 || { echo "${RED}goimports not found (install: go install golang.org/x/tools/cmd/goimports@latest)${RESET}"; exit 1; }
	@drift="$$($(GOIMPORTS) -e -format-only -l $(TRACKED_GOFILES))"; \
	if [ -n "$$drift" ]; then \
		echo "${RED}Imports are not grouped as goimports leaves them. Run make fmt:${RESET}"; \
		echo "$$drift"; \
		exit 1; \
	fi

vet: ## Run go vet over every tier's files
	@echo "${MAGENTA}Running go vet...${RESET}"
	@$(HERMETIC_ENV) $(GOVET) -mod=readonly -tags $(TIER_TAGS) $(PROJECT_PACKAGES)

lint: ## Run golangci-lint
	@echo "${MAGENTA}Running golangci-lint...${RESET}"
	@$(HERMETIC_ENV) $(GOLANGCI_LINT) run --modules-download-mode=readonly

vulncheck: ## Fail on a known vulnerability the binary reaches (needs govulncheck and the network)
	@echo "${MAGENTA}Running govulncheck $(GOVULNCHECK_VERSION)...${RESET}"
	@# The source-mode scan loads the whole program and was killed at 3 GiB on
	@# a 6 GiB host; the binary scan reads the built symbol table in under
	@# 100 MB and names the same advisories by the symbols the binary links.
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && $(GOCMD) build -o "$$tmp/shhh" ./cmd/shhh && $(GOVULNCHECK) -mode=binary "$$tmp/shhh"

## Test:
# The run stays cacheable on purpose: nothing here adds -count=1, and a test
# must not chdir (scripts/check-docs.py refuses one). A run that cannot be
# cached re-runs every package against a tree nothing has touched. The reader
# it runs through only reads the -json stream, and -json is a cacheable flag;
# it ends the output on a count per skip reason, which the gate carries.
test: ## Run the hermetic tier: every package, no listener, clipboard, daemon or network
	@echo "${MAGENTA}Running tests...${RESET}"
	@$(HERMETIC_ENV) $(GOCMD) run -mod=readonly ./scripts/gotest $(GOTEST) -mod=readonly -json $(PROJECT_PACKAGES)

test-contract: ## Run the loopback contract tier (needs a host that can bind a listener)
	@echo "${MAGENTA}Running loopback contract tests...${RESET}"
	@$(HERMETIC_ENV) $(GOTEST) -mod=readonly -tags=contract -count=1 -v ./internal/cli ./internal/eval ./internal/observe ./internal/reports

test-integration: ## Run the containment tier (needs the host's sandbox mechanism)
	@echo "${MAGENTA}Running sandbox integration checks...${RESET}"
	@$(HERMETIC_ENV) $(GOTEST) -mod=readonly -tags=integration -count=1 -v ./internal/sandbox

## Docs:
# The settings reference in docs/capabilities/configuration.md is written from
# the settings table rather than by hand: a default stated in prose and a
# default in the code are two places to be wrong, and the prose is the one
# that goes stale, because nothing fails when it does. The generator is a test
# so that it lives beside the table; running it without the variable is the
# staleness check, and `make ci` therefore performs it too.
# `docs` writes one package at a time: the settings table and the keymap
# reference are two regions of one document, and two packages rewriting it
# at once would each write back the other's region as it found it. The
# departures page's count is written by the docs checker, which reads it back.
docs: ## Rewrite the documentation sections generated from the code
	@echo "${MAGENTA}Writing the generated documentation sections...${RESET}"
	@SHHH_UPDATE_DOCS=1 $(GOTEST) -p 1 -count=1 -run "TestReference|TestDocs_RefusedKeys" ./internal/config ./internal/ui/keys ./internal/project
	@python3 scripts/check-docs.py --write

docs-check: ## Verify every docs/ citation resolves and every generated section is current
	@echo "${MAGENTA}Checking documentation citations...${RESET}"
	@python3 scripts/check-docs.py
	@echo "${MAGENTA}Checking the generated documentation sections...${RESET}"
	@$(HERMETIC_ENV) $(GOTEST) -mod=readonly -count=1 -run "TestReference|TestDocs_RefusedKeys" ./internal/config ./internal/ui/keys ./internal/project
	@echo "${MAGENTA}Checking the document set against the project-docs standard...${RESET}"
	@$(HERMETIC_ENV) $(GOCMD) run ./scripts/docscheck

skills-sync: ## Refresh the shared skills from $(SKILLS_SOURCE); add new ones with SKILLS="a b" (local only)
	@$(SKILLS_SOURCE)/scripts/sync -C . $(SKILLS)

skills-check: ## Fail if a vendored shared skill differs from the copy recorded in .agents/skills/shared.sum
	@echo "${MAGENTA}Checking the shared skills against shared.sum...${RESET}"
	@$(HERMETIC_ENV) $(GOCMD) run ./scripts/skillscheck

# The design book is on demand and not part of `docs`: it is the goldens and
# the scenes laid out for reading, 15 MB of HTML under a gitignored directory,
# and nothing in the gate reads it.
design: ## Build the design book under docs/design from the goldens and the scenes
	@echo "${MAGENTA}Building the design book...${RESET}"
	@python3 -I scripts/design/book.py

# A golden change is up to eight files per case; this reads it as one line per
# case. ARGS goes to git diff (default: the working tree against HEAD).
golden-summary: ## One line per changed golden case (ARGS=<git diff args>)
	@python3 -I scripts/golden-summary.py $(ARGS)

## Pipeline:
# The platforms goreleaser ships. A Unix-only syscall compiles perfectly on the
# machine that introduced it and breaks a release nobody builds until they tag
# one — which is how Windows was broken for four months. vet rather than build,
# because it covers the test files too, and those are where a platform symbol
# usually gets named first.
cross: ## Check every released platform still compiles
	@echo "${MAGENTA}Cross-compiling for every released platform...${RESET}"
	@for os in darwin linux windows; do \
		echo "  $$os"; \
		GOOS=$$os $(GOVET) -tags $(TIER_TAGS) $(PROJECT_PACKAGES) || exit 1; \
	done

# The CI pipeline, and nothing but the targets above in one order: the same
# spelling a person runs is the one the runner runs. The quality gate
# (.shhh/quality.json) is test, vet, lint, fmt-check and docs-check; cross, the
# driven scenes and the host-snapshot age check are what CI adds, because a
# scene wants a terminal a contained session has not got. vulncheck is not here
# because it needs the network and a scan whose answer moves with the advisory
# database would make this target unhermetic; test.yml runs it as its own step
# after this one, and make prepush runs it locally.
ci: cross fmt-check docs-check skills-check test vet lint host-lists-check tui-check ## The gate, a cross-platform vet, the host-list age check and the driven TUI scenes

# Everything CI runs that this host can run, on CI's Go. The pin is the version
# go.mod names: a `toolchain` line equal to the `go` line is refused under
# -mod=readonly and a toolchain line is only a minimum, so the host's own newer
# Go cannot be pinned down by go.mod. GOTOOLCHAIN does it, and it is what makes
# a golden captured here byte-equal to the one CI compares. CI resolves the same
# version through go-version-file: go.mod.
PREPUSH_GO=go$(shell awk '$$1=="toolchain"{t=$$2; sub(/^go/,"",t)} $$1=="go"{g=$$2} END{print (t!=""?t:g)}' go.mod)

# Which tiers this host cannot run, one "skip" line each. A tier that is not
# run is named, never reported green: test-integration needs bubblewrap that
# works or macOS seatbelt, tui-check needs tmux and python3, and the container
# form and the sandbox-session job need an engine. Only a check that ran can
# fail the target.
define prepush_skips
mech=none; \
if command -v bwrap >/dev/null 2>&1 && bwrap --unshare-user --ro-bind / / true >/dev/null 2>&1; then mech=bwrap; fi; \
if [ -x /usr/bin/sandbox-exec ]; then mech=seatbelt; fi; \
if [ "$$mech" = none ]; then echo "skip test-integration: no working bubblewrap and no seatbelt on this host"; fi; \
if ! command -v tmux >/dev/null 2>&1 || ! command -v python3 >/dev/null 2>&1; then echo "skip tui-check: tmux or python3 is missing"; fi; \
if ! command -v docker >/dev/null 2>&1 && ! command -v podman >/dev/null 2>&1; then echo "skip ci-container: no docker or podman engine"; fi; \
if ! command -v $(GOVULNCHECK) >/dev/null 2>&1; then echo "skip vulncheck: govulncheck is not installed (go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION))"; fi; \
echo "ci-only: the macOS seatbelt tier and the sandbox-session job (docker) run in CI alone"
endef

prepush-go: ## Print the Go version prepush pins (go.mod's)
	@echo $(PREPUSH_GO)

prepush-skips: ## Say which tiers this host cannot run
	@$(prepush_skips)

prepush: ## Run every CI check this host can run, on CI's Go, naming what it skipped
	@export GOTOOLCHAIN=$(PREPUSH_GO); \
	echo "${MAGENTA}prepush under $$GOTOOLCHAIN${RESET}"; \
	skips="$$($(prepush_skips))"; \
	failed=""; \
	for t in cross fmt-check docs-check test vet lint vulncheck host-lists-check third-party-licenses tui-check test-contract test-integration; do \
		if printf '%s\n' "$$skips" | grep -q "^skip $$t:"; then echo "${YELLOW}skipped $$t${RESET}"; continue; fi; \
		$(MAKE) --no-print-directory $$t || failed="$$failed $$t"; \
	done; \
	echo ""; echo "$$skips"; \
	if [ -n "$$failed" ]; then echo "${RED}prepush failed:$$failed${RESET}"; exit 1; fi; \
	echo "${GREEN}prepush passed every check that ran${RESET}"

# The CI job's own environment: docker/ci/Dockerfile installs what test.yml
# installs, the tree is mounted at the same path (and the repository's git
# directory too, because a worktree's .git file names it by absolute path), and
# make ci, make test-contract and make test-integration run inside. The
# sandbox-session job needs docker inside the container and is skipped here; the
# macOS seatbelt job cannot run in a container at all. The security options are
# bubblewrap's needs under Docker, explained in the Dockerfile. The image tag
# carries the Go and golangci-lint versions the Dockerfile pins, so a bump
# builds a new image.
CI_ENGINE ?= $(shell command -v docker 2>/dev/null || command -v podman 2>/dev/null)
CI_GO=$(shell sed -n 's/^ARG GO_VERSION=//p' docker/ci/Dockerfile)
CI_LINT=$(shell sed -n 's/^ARG GOLANGCI_LINT_VERSION=//p' docker/ci/Dockerfile)
CI_IMAGE=shhh-ci:go$(CI_GO)-golangci$(CI_LINT)
CI_GITDIR=$(shell cd "$$(git rev-parse --git-common-dir)" && pwd)

ci-container: ## Run make ci, test-contract and test-integration in a replica of CI's image (needs docker or podman)
	@if [ -z "$(CI_ENGINE)" ]; then \
		echo "${RED}No container engine (docker or podman) on this host.${RESET}"; \
		echo "Run ${YELLOW}make prepush${RESET} instead: it runs what this host can on CI's Go and names what it skipped."; \
		exit 1; \
	fi
	@echo "${MAGENTA}Building $(CI_IMAGE)...${RESET}"
	@$(CI_ENGINE) build -t $(CI_IMAGE) docker/ci
	@echo "${YELLOW}skipped: the sandbox-session job (needs docker inside the container) and the macOS seatbelt job run in CI alone${RESET}"
	@$(CI_ENGINE) run --rm \
		--security-opt seccomp=unconfined --security-opt systempaths=unconfined --security-opt apparmor=unconfined \
		--user "$$(id -u):$$(id -g)" -e HOME=/tmp/ci-home -e GOCACHE=/tmp/ci-home/go-build -e GOMODCACHE=/tmp/ci-home/mod -e GOFLAGS=-buildvcs=false \
		-v "$(CURDIR):$(CURDIR)" -v "$(CI_GITDIR):$(CI_GITDIR)" -w "$(CURDIR)" \
		$(CI_IMAGE) sh -c 'mkdir -p $$HOME && make ci && make test-contract && make test-integration'

# Opt-in: nothing installs this on its own. core.hooksPath is shared by every
# worktree of the clone; remove it with `git config --unset core.hooksPath`.
hooks: ## Install the pre-push hook that runs make prepush (opt-in)
	@cur="$$(git config --get core.hooksPath || true)"; \
	if [ -n "$$cur" ] && [ "$$cur" != scripts/git ]; then \
		echo "${RED}core.hooksPath is already $$cur; not replacing it${RESET}"; exit 1; \
	fi; \
	git config core.hooksPath scripts/git; \
	echo "${MAGENTA}pre-push hook installed (git push --no-verify skips it)${RESET}"

## Live:
# Costs real requests: 30 cases, 4 scripted and free; every other case puts a
# task or a question to the model, which is several minutes a run, and more
# with --repeat. It is not part of `make ci` for that reason, and the workflow
# that runs it (.github/workflows/eval.yml) is one a person triggers. The four
# scripted cases cost nothing and run without an account at all, so
# `make eval EVAL_ARGS="--case close-gate"` is a free thing to ask for.
#
# Every run is read against evals/baseline.json; `make eval-baseline` is how
# that file is replaced, which is a commit somebody reviews.
eval: build ## Run the eval suite against the configured model (costs real requests)
	@echo "${MAGENTA}Running the eval suite...${RESET}"
	@./$(APP_NAME) eval $(EVAL_ARGS)

eval-baseline: build ## Rewrite evals/baseline.json from a fresh run (costs real requests)
	@echo "${MAGENTA}Refreshing the eval baseline...${RESET}"
	@./$(APP_NAME) eval --refresh-baseline $(EVAL_ARGS)

# cache-check, the live prompt-cache check, lives in the llm module: make integration there.

# model-data, the generator of the built-in price snapshot, lives in the llm module.

host-lists: ## Regenerate the built-in host-list snapshots from the public lists
	@echo "${MAGENTA}Regenerating internal/web/hosts/...${RESET}"
	@python3 scripts/host-lists.py

# The shipped snapshots are the floor under the per-list download, and this
# fails when either is older than its bound (snapshot_age_test.go states it).
# CI and the release workflow run it; the quality gate does not, because a
# date is not a fact about the change under test. -count=1 because a cached
# PASS would be a date read on some earlier day.
host-lists-check: ## Fail if a shipped host-list snapshot is older than its bound
	@echo "${MAGENTA}Checking the age of internal/web/hosts/...${RESET}"
	@$(HERMETIC_ENV) $(GOTEST) -mod=readonly -tags=hostlists -count=1 -run TestShippedHostSnapshotsAreFresh ./internal/web

# The license text of every module the binary links, for the release archive.
# Generated at release by goreleaser's before hook and gitignored: the file is
# never committed, so it cannot fall behind go.mod.
third-party-licenses: ## Write THIRD_PARTY_LICENSES from go-licenses (needs the network)
	@echo "${MAGENTA}Writing THIRD_PARTY_LICENSES...${RESET}"
	@sh scripts/third-party-licenses.sh THIRD_PARTY_LICENSES

## TUI:
# The golden tests render a surface in-process. These drive the built binary
# in a tmux pane against a scripted model (scripts/tui/), which is the only
# way to see that a key reaches a surface and that the surface reaches the
# screen. A scene is a directory of replies and steps under
# scripts/tui/scenes/; a surface change adds a scene of its own, and every
# scene is run again by tui-check, so a scene is a test for as long as it is
# in the tree. Captures land under bin/tui/<scene>/ and are never committed:
# the scene is the record. To open a scene in this terminal instead:
#
#	SHHH_BIN=$PWD/bin/tui/shhh scripts/tui/drive.sh --attach scripts/tui/scenes/<name>
TUI_BIN=bin/tui/$(APP_NAME)
SCENES=$(sort $(dir $(wildcard scripts/tui/scenes/*/steps.txt)))
SCENE ?= smoke
define tui_build
	CGO_ENABLED=0 $(GOCMD) build -ldflags "$(LDFLAGS)" -o $(TUI_BIN) ./cmd/shhh
endef

# The picture wants agg, which draws the captured cells and wants nothing
# else; a machine without it still gets the cells, and the recipe says so
# rather than failing.
tui-shot: ## Drive one scene and capture every step; with agg, draw them too (SCENE=<name> COLS=<width> ROWS=<height>)
	@$(tui_build)
	@echo "${MAGENTA}Driving the $(SCENE) scene...${RESET}"
	@if command -v agg >/dev/null 2>&1; then \
		SHHH_BIN=$(TUI_BIN) scripts/tui/drive.sh --pictures scripts/tui/scenes/$(SCENE); \
	else \
		echo "${YELLOW}agg not found — cells only, no pictures (brew install agg)${RESET}"; \
		SHHH_BIN=$(TUI_BIN) scripts/tui/drive.sh scripts/tui/scenes/$(SCENE); \
	fi

# TUI_JOBS scenes run at once; scripts/tui/check.sh holds each scene's output
# until it is done, drives every scene whatever fails, and ends on a summary.
# The scripted endpoint's own tests run first: a scene that passes against
# an endpoint answering the wrong request is no reading of the surface.
TUI_JOBS ?= 3
tui-check: ## Drive every scene, TUI_JOBS at a time, re-drive a failure alone, and fail naming each step that never draws what it waits for
	@PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -q -s scripts/tui -p '*_test.py'
	@$(tui_build)
	@SHHH_BIN=$$PWD/$(TUI_BIN) TUI_JOBS=$(TUI_JOBS) scripts/tui/check.sh $(SCENES)
	@$(MAKE) --no-print-directory tui-longpath

# A Unix socket's path is capped at 104 bytes, and a checkout under
# .claude/worktrees/<name>/ has already spent most of them. So the harness
# keeps its tmux socket under $$TMPDIR rather than beside the captures, and
# this drives one scene from a copy of scripts/tui/ whose own path is past
# the cap to hold it there: back under bin/tui/<scene>/ the run fails with
# "File name too long" and every snap times out, which is a failure nobody
# reads as a path being long. Part of tui-check, so the harness that lets an
# agent drive a scene from its worktree is itself tested on every change.
tui-longpath: ## Drive the smoke scene from a checkout path longer than a Unix socket's 104-byte cap
	@$(tui_build)
	@bin=$$PWD/$(TUI_BIN); \
	tmp=$$(mktemp -d "$${TMPDIR:-/tmp}/shhh-longpath.XXXXXX") || exit 1; \
	deep=$$tmp; \
	while [ $${#deep} -lt 104 ]; do deep=$$deep/a-checkout-path-past-the-cap; done; \
	if ! mkdir -p "$$deep/scripts" || ! cp -R scripts/tui "$$deep/scripts/tui"; then \
		echo "${RED}Could not lay a checkout out under $$deep${RESET}"; rm -rf "$$tmp"; exit 1; \
	fi; \
	echo "${MAGENTA}Driving smoke from a $${#deep}-byte checkout...${RESET}"; \
	SHHH_BIN=$$bin "$$deep/scripts/tui/drive.sh" "$$deep/scripts/tui/scenes/smoke"; \
	status=$$?; rm -rf "$$tmp"; exit $$status

## Help:
help: ## Show this help
	@echo ''
	@echo 'Usage:'
	@echo '  ${YELLOW}make${RESET} ${GREEN}<target>${RESET}'
	@echo ''
	@echo 'Targets:'
	@awk 'BEGIN {FS = ":.*?## "} { \
		if (/^[a-zA-Z_-]+:.*?##.*$$/) {printf "    ${YELLOW}%-20s${GREEN}%s${RESET}\n", $$1, $$2} \
		else if (/^## .*$$/) {printf "  ${CYAN}%s${RESET}\n", substr($$1,4)} \
		}' $(MAKEFILE_LIST)
