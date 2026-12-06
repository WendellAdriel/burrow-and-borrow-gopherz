GO ?= go
GOLANGCI_LINT ?= golangci-lint
GOVULNCHECK ?= govulncheck
GOHAWK ?= gohawk

.PHONY: fmt fmt-check lint hawk test test-race vuln verify build check

fmt:
	$(GOLANGCI_LINT) fmt

fmt-check:
	$(GOLANGCI_LINT) fmt --diff

lint:
	$(GOLANGCI_LINT) run ./...

hawk:
	$(GOHAWK) -enable-all ./...

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

vuln:
	$(GOVULNCHECK) ./...

verify:
	$(GO) mod verify

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o app .

check: fmt-check lint hawk verify test vuln
