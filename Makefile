# Короткие команды для Ubuntu-сервера. GO и DATA можно переопределить.
GO ?= go
BIN := bin/mail2one
DATA ?= ./data

.PHONY: build test vet deps run tidy

build:
	$(GO) build -trimpath -o $(BIN) ./cmd/mail2one

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

deps:
	$(GO) run ./tools/checkdeps

run: build
	$(BIN) -mode all -addr 127.0.0.1:8090 -data $(DATA)

tidy:
	$(GO) mod tidy
