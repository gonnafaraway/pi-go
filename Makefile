.PHONY: build test lint
build:
	go build -o bin/pi ./cmd/pi

test:
	go test ./...

lint:
	go vet ./...
	golangci-lint run ./...
