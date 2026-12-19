.PHONY: build test lint fmt
build:
	go build -o bin/pi ./cmd/pi
	go build -o bin/pi-env ./cmd/pi-env

fmt:
	golangci-lint fmt ./...

test:
	go test ./...

lint:
	go vet ./...
	golangci-lint run ./...
