BIN := bin/kipitid
VERSION ?= $(shell cat VERSION)
# The cover targets run with -count=1: on a test cache lookup, go test merges the cached profile into -coverprofile
# before checking that the entry is still valid (expired, or from older code), so a cached run adds stale or
# duplicate blocks and the total drifts (#19).

# Only goes up: raise it when coverage does. COVERAGE_FLOOR is the server's, SOCIAL_COVERAGE_FLOOR the social
# module's, CLIENT_COVERAGE_FLOOR the client module's, ACCOUNTS_COVERAGE_FLOOR the accounts module's.
COVERAGE_FLOOR := 96.0
SOCIAL_COVERAGE_FLOOR := 90.8
CLIENT_COVERAGE_FLOOR := 98.6
ACCOUNTS_COVERAGE_FLOOR := 94.0
GOLANGCI_LINT_VERSION := v2.15.0
GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
PLAYWRIGHT_VERSION = $(shell node -p "require('./web/app/node_modules/@playwright/test/package.json').version")
DEV_ENV := KIPITID_ADDR=:8080 KIPITID_DATA_DIR=./data KIPITID_LOG_LEVEL=debug KIPITID_APP_URL=http://localhost:5173 \
	KIPITID_SETUP_TOKEN=dev-setup-token KIPITID_SMTP_HOST=localhost KIPITID_SMTP_PORT=1025 KIPITID_SMTP_FROM="kipitid <id@kipitid.localhost>"

.PHONY: all build ui ui-deps ui-accounts ui-stub dev-api dev-web dev-mail demo test cover lint e2e e2e-demo docker clean \
	test-server cover-server lint-server test-social cover-social lint-social \
	test-client cover-client lint-client test-accounts cover-accounts lint-accounts

all: build

ui: ui-deps
	cd web/app && pnpm build

# web/app takes @kipit-labs/accounts from web/accounts (file:../accounts), not from npm, so one PR can change both: the
# package is built first, then pnpm install copies its dist in.
ui-accounts:
	cd web/accounts && pnpm install --frozen-lockfile && pnpm build

ui-deps: ui-accounts
	cd web/app && pnpm install --frozen-lockfile

# go:embed needs web/app/dist to exist; stub it when the UI hasn't been built.
ui-stub:
	@test -f web/app/dist/index.html || (mkdir -p web/app/dist && \
		echo '<!doctype html><p>UI not built. Run <code>make ui</code> or use the Vite dev server.</p>' > web/app/dist/index.html)

build: ui
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o $(BIN) ./cmd/kipitid

# Go API on :8080, emailing Mailpit (make dev-mail, http://localhost:8025); run `make dev-web` alongside for the
# Vite dev server on :5173 (proxies /api).
dev-api: ui-stub
	$(DEV_ENV) go run ./cmd/kipitid

dev-web: ui-deps
	cd web/app && pnpm dev

dev-mail:
	docker compose up -d mailpit

# The website's demo's server, for the browser: web/app's `pnpm pages` puts it in web/app/pages/demo.
demo:
	mkdir -p web/app/src/demo/gen
	GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o web/app/src/demo/gen/server.wasm ./cmd/kipitid
	gzip -9 -n -c web/app/src/demo/gen/server.wasm > web/app/src/demo/gen/server.bin
	rm web/app/src/demo/gen/server.wasm
	cp -f "$$(go env GOROOT)/lib/wasm/wasm_exec.js" web/app/src/demo/gen/

test: test-server test-social test-client test-accounts
cover: cover-server cover-social cover-client cover-accounts
lint: lint-server lint-social lint-client lint-accounts

test-server: ui-stub ui-deps
	go test ./...
	cd web/app && pnpm test

# Every server test with the race detector and coverage of internal/; fails under COVERAGE_FLOOR.
cover-server: ui-stub
	CGO_ENABLED=1 go test -race -count=1 -coverpkg=./internal/... -coverprofile=cover.out ./...
	@go tool cover -func=cover.out | awk -v floor=$(COVERAGE_FLOOR) '/^total:/ { sub("%", "", $$3); print "server coverage " $$3 "% (floor " floor "%)"; if ($$3 + 0 < floor) exit 1 }'

# gofmt, vet, the layer rules and file length (.golangci.yml); oxlint, types and the web tests.
lint-server: ui-stub ui-deps
	$(GOLANGCI_LINT) run ./...
	cd web/app && pnpm lint && pnpm typecheck && pnpm test

test-social:
	cd social && go test ./...

# Every test of the social module with the race detector; fails under SOCIAL_COVERAGE_FLOOR.
cover-social:
	cd social && CGO_ENABLED=1 go test -race -count=1 -coverpkg=./... -coverprofile=cover.out ./...
	@cd social && go tool cover -func=cover.out | awk -v floor=$(SOCIAL_COVERAGE_FLOOR) '/^total:/ { sub("%", "", $$3); print "social coverage " $$3 "% (floor " floor "%)"; if ($$3 + 0 < floor) exit 1 }'

lint-social:
	cd social && $(GOLANGCI_LINT) run --config ../.golangci.yml ./...

test-client:
	cd client && go test ./...

# Every test of the client module with the race detector; fails under CLIENT_COVERAGE_FLOOR.
cover-client:
	cd client && CGO_ENABLED=1 go test -race -count=1 -coverpkg=./... -coverprofile=cover.out ./...
	@cd client && go tool cover -func=cover.out | awk -v floor=$(CLIENT_COVERAGE_FLOOR) '/^total:/ { sub("%", "", $$3); print "client coverage " $$3 "% (floor " floor "%)"; if ($$3 + 0 < floor) exit 1 }'

lint-client:
	cd client && $(GOLANGCI_LINT) run --config ../.golangci.yml ./...

test-accounts:
	cd accounts && go test ./...

# Every test of the accounts module with the race detector; fails under ACCOUNTS_COVERAGE_FLOOR. With the
# server's Go: a downloaded 1.26.0, the module's own, has no covdata tool (golang/go#75031).
cover-accounts: export GOTOOLCHAIN = go$(shell sed -n 's/^go //p' go.mod)+auto
cover-accounts:
	cd accounts && CGO_ENABLED=1 go test -race -count=1 -coverpkg=./... -coverprofile=cover.out ./...
	@cd accounts && go tool cover -func=cover.out | awk -v floor=$(ACCOUNTS_COVERAGE_FLOOR) '/^total:/ { sub("%", "", $$3); print "accounts coverage " $$3 "% (floor " floor "%)"; if ($$3 + 0 < floor) exit 1 }'

lint-accounts:
	cd accounts && $(GOLANGCI_LINT) run --config ../.golangci.yml ./...

# UI tests in real browsers (WebKit at phone size, Chromium desktop), in Playwright's image: no browser to install.
e2e: build
	docker run --rm --network host --ipc host -u $$(id -u):$$(id -g) -e HOME=/tmp -e CI -e E2E_PORT \
		-v $(CURDIR):$(CURDIR) -w $(CURDIR)/web/app mcr.microsoft.com/playwright:v$(PLAYWRIGHT_VERSION)-noble \
		node_modules/.bin/playwright test $(ARGS)

# The website as published, its demo opened in WebKit, Chromium and Firefox.
e2e-demo: build demo
	cd web/app && pnpm pages
	docker run --rm --network host --add-host localhost:::1 --ipc host -u $$(id -u):$$(id -g) -e HOME=/tmp -e CI -e E2E_PORT \
		-v $(CURDIR):$(CURDIR) -w $(CURDIR)/web/app mcr.microsoft.com/playwright:v$(PLAYWRIGHT_VERSION)-noble \
		node_modules/.bin/playwright test -c playwright.demo.config.ts $(ARGS)

docker:
	docker build --build-arg VERSION=$(VERSION) -t kipitid -t ghcr.io/kipit-labs/kipitid:dev .

clean:
	rm -rf bin web/app/dist web/accounts/dist
