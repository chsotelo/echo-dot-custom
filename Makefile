VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
FLAGS   := -trimpath -ldflags "-s -w -X main.version=$(VERSION)"
TARGETS := linux/amd64 linux/arm64 darwin/arm64 darwin/amd64 windows/amd64

.PHONY: build check install dist
build:
	CGO_ENABLED=0 go build $(FLAGS) -o bin/edc ./cmd/edc

check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test -race ./...

install: build
	mkdir -p $(HOME)/.local/bin
	install -m755 bin/edc $(HOME)/.local/bin/edc

# One file per system, and their checksums, in dist/.
dist:
	rm -rf dist && mkdir dist
	set -e; for t in $(TARGETS); do \
	  os=$${t%/*}; arch=$${t#*/}; ext=; [ $$os = windows ] && ext=.exe; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build $(FLAGS) -o dist/edc-$$os-$$arch$$ext ./cmd/edc; \
	done
	cd dist && sha256sum * > SHA256SUMS
