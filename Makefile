# Development tasks. Tools are pinned here and built into ./bin, never into ~/go/bin.

GOLANGCI_LINT_VERSION := v2.16.0

BIN := $(CURDIR)/bin
GOLANGCI_LINT := $(BIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)

.PHONY: all lint test cover e2e ci

all: lint test

$(GOLANGCI_LINT):
	GOBIN=$(BIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	mv $(BIN)/golangci-lint $@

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

e2e:
	go test -race -count=1 ./e2e/...

ci: lint test cover e2e
