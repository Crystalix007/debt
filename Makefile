GO ?= go
BIN ?= bin
GOFMT_FILES := $(shell find . -name '*.go' -not -path './.git/*' -not -path './.jj/*' -not -path './$(BIN)/*')

.PHONY: fmt vet test build e2e clean

fmt:
	gofmt -w $(GOFMT_FILES)

vet:
	$(GO) vet ./...

test:
	$(GO) test -count=1 ./...

build:
	@mkdir -p $(BIN)
	$(GO) build -o $(BIN)/debt ./cmd/debt

e2e: build
	./scripts/e2e.sh

clean:
	rm -rf $(BIN)
