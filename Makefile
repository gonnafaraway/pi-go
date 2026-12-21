.PHONY: build test lint fmt bench
build:
	go build -o bin/pi ./cmd/pi
	go build -o bin/pi-env ./cmd/pi-env
	go build -o bin/pi-evals ./cmd/pi-evals
ifeq ($(OS),Windows_NT)
	go build -ldflags "-H=windowsgui" -o bin/pi-app.exe ./cmd/pi-app
endif

fmt:
	golangci-lint fmt ./...

test:
	go test ./...

bench:
	go test -run '^$$' -bench '^BenchmarkAvailableModels$$' -count=5 -benchmem -benchtime=400ms ./internal/api/app
	go test -run '^$$' -bench '^BenchmarkWireStream$$' -count=5 -benchmem -benchtime=400ms ./internal/api/domain/agent
	go test -run '^$$' -bench '^BenchmarkOpenTree$$' -count=5 -benchmem -benchtime=400ms ./internal/api/transport/tui
	go test -run '^$$' -bench '^BenchmarkGrepSparse$$' -count=5 -benchmem -benchtime=500ms ./internal/api/integration/local/tools
	go test -run '^$$' -bench 'Benchmark(AgentTurn|Replay|CatalogSearch)$$' -benchmem -benchtime=350ms -count=3 ./sdk/agent ./internal/api/domain/chord/delta ./internal/api/domain/catalog
	go test -run '^$$' -bench 'Benchmark(StreamSnapshots|SessionHistory)$$' -benchmem -count=3 -benchtime=400ms ./internal/api/integration/external/llm ./internal/api/repository/session
	go test -run '^$$' -bench '^BenchmarkModelScope$$' -benchmem -count=5 -benchtime=500ms ./internal/api/env
	go test -timeout 240s -run '^$$' -bench '^BenchmarkTerminalStream$$' -benchmem -count=5 -benchtime=500ms ./internal/api/transport/tui
	go test -run '^$$' -bench '^BenchmarkSelection$$' -benchmem -count=5 ./internal/api/repository/session
	go test -run '^$$' -bench '^BenchmarkSessionList$$' -benchmem -count=5 -benchtime=500ms ./internal/api/repository/session

lint:
	go vet ./...
	golangci-lint run ./...
