.PHONY: build test vet check-cgo install-hooks

BINARY := /tmp/zoorompt-build-check

build:
	CGO_ENABLED=0 go build ./cmd/zoorompt

vet:
	go vet ./...

test:
	go test -race ./...

check-cgo:
	CGO_ENABLED=0 go build -o $(BINARY) ./cmd/zoorompt
	@go version -m $(BINARY) | grep -E 'CGO_ENABLED=0'
	@echo "Linked dynamic libraries (macOS Apple system frameworks/libs only, zero libsqlite3/third-party per N-06):"
	@otool -L $(BINARY)
	@rm -f $(BINARY)

install-hooks:
	chmod +x .githooks/pre-commit
	git config core.hooksPath .githooks
	@echo "Installed .githooks as git core.hooksPath"
