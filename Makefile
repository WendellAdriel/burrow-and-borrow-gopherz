GO ?= go
GOLANGCI_LINT ?= golangci-lint
GOVULNCHECK ?= govulncheck
GOHAWK ?= gohawk

.PHONY: protocol-sync fmt fmt-check lint hawk test test-race vuln verify build check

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

PROTOCOL_SOURCE ?= ../burrow-and-borrow/protocol

# Copies the shared protocol from a sibling checkout of the client repo. Never edit protocol/ by hand.
protocol-sync:
	@test -f $(PROTOCOL_SOURCE)/PROTOCOL.md || { echo "protocol-sync: $(PROTOCOL_SOURCE) not found, clone WendellAdriel/burrow-and-borrow next to this repo"; exit 1; }
	rm -rf protocol/vectors protocol/maps protocol/map.json
	mkdir -p protocol
	cp -R $(PROTOCOL_SOURCE)/PROTOCOL.md $(PROTOCOL_SOURCE)/maps $(PROTOCOL_SOURCE)/tags.json $(PROTOCOL_SOURCE)/vectors protocol/
