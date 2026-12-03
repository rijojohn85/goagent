GO ?= go
.PHONY: check build
check:
	$(GO) vet ./...
	$(GO) test ./... -count=1
build:
	$(GO) build  -o bin/goagent .
