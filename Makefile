# Development tasks. Tools are pinned here and built into ./bin, never into ~/go/bin.

GOLANGCI_LINT_VERSION := v2.16.0
GREMLINS_VERSION := v0.9.0

BIN := $(CURDIR)/bin
GOLANGCI_LINT := $(BIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)
GREMLINS := $(BIN)/gremlins-$(GREMLINS_VERSION)

.PHONY: all lint test cover mutation e2e ci

all: lint test

$(GOLANGCI_LINT):
	GOBIN=$(BIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	mv $(BIN)/golangci-lint $@

$(GREMLINS):
	GOBIN=$(BIN) go install github.com/go-gremlins/gremlins/cmd/gremlins@$(GREMLINS_VERSION)
	mv $(BIN)/gremlins $@

lint: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run ./...
	# Files for other platforms only build there.
	GOOS=linux $(GOLANGCI_LINT) run ./...
	# tools/icon is excluded from builds (go:build ignore), so ./... doesn't reach it.
	$(GOLANGCI_LINT) run tools/icon/main.go

test:
	go test -race -count=1 ./internal/... ./cmd/...

# Every function must be fully covered by the unit tests, or listed in coverage-exclude.txt with a reason.
# -coverpkg counts code a test in another package reaches, as when cli's tests run the store.
cover:
	mkdir -p $(BIN)
	go test -count=1 -coverpkg=./internal/...,./cmd/... -coverprofile=$(BIN)/cover.out ./internal/... ./cmd/...
	go tool cover -func=$(BIN)/cover.out > $(BIN)/cover.txt
	go run ./tools/covercheck -func $(BIN)/cover.txt -exclude coverage-exclude.txt

# Mutation testing: gremlins changes the code one mutant at a time (a flipped comparison, a negated
# condition) and runs the tests, which should fail. Efficacy is the share of mutants they catch. Some
# mutants can't be caught because they don't change behaviour, so the gate is a floor, not 100%.
# testagent is a test helper, not product code.
MUTATION_EFFICACY := 87
mutation: $(GREMLINS)
	$(GREMLINS) unleash --threshold-efficacy $(MUTATION_EFFICACY) --exclude-files 'testagent/' \
		-S lt ./internal/...

e2e:
	go test -race -count=1 ./e2e/...

ci: lint test cover e2e mutation
