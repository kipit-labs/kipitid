# Only goes up: raise it when coverage does.
COVERAGE_FLOOR := 90
GOLANGCI_LINT_VERSION := v2.15.0

.PHONY: test cover lint

test:
	cd social && go test ./...

# Every test of the social module with the race detector; fails under COVERAGE_FLOOR.
cover:
	cd social && CGO_ENABLED=1 go test -race -coverpkg=./... -coverprofile=cover.out ./...
	@cd social && go tool cover -func=cover.out | awk -v floor=$(COVERAGE_FLOOR) '/^total:/ { sub("%", "", $$3); print "coverage " $$3 "% (floor " floor "%)"; if ($$3 + 0 < floor) exit 1 }'

# gofmt, vet, the import rules and file length (.golangci.yml).
lint:
	cd social && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run --config ../.golangci.yml ./...
