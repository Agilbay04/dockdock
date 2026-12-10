GO ?= go
BINARY ?= bin/dockdock

.PHONY: build test race vet check
build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags='-s -w' -o $(BINARY) ./cmd/dockdock

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

check: test race vet

# Local artifacts only; intentionally no upload/install/PATH targets.
PYTHON ?= python3
.PHONY: release tooling-test
release:
	$(PYTHON) scripts/release.py --go "$(GO)"

tooling-test:
	$(PYTHON) -m unittest discover -s scripts -p 'test_*.py' -v