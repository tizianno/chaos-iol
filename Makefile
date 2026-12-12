# Pinned tool versions. All of them build with Go 1.25.
STATICCHECK_VERSION := v0.7.0
TOOLS_VERSION       := v0.49.0

VERSION ?= dev
LDFLAGS := -X main.version=$(VERSION)

.PHONY: build test lint run tools

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/chaos-iol ./cmd/chaos-iol

test:
	go test -race ./...

# Local quality gate. staticcheck and shadow are not part of CI in the sprint.
lint:
	test -z "$$(gofmt -s -l .)"
	test -z "$$($(HOME)/go/bin/goimports -l .)"
	go vet ./...
	go vet -vettool=$$(command -v shadow || echo $(HOME)/go/bin/shadow) ./...
	$(HOME)/go/bin/staticcheck ./...

run:
	go run ./cmd/chaos-iol $(ARGS)

tools:
	go install honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION)
	go install golang.org/x/tools/cmd/goimports@$(TOOLS_VERSION)
	go install golang.org/x/tools/go/analysis/passes/shadow/cmd/shadow@$(TOOLS_VERSION)
