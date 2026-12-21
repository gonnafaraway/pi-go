.PHONY: build test lint fmt bench
build:
	go build -o bin/pi$(if $(filter Windows_NT,$(OS)),.exe) ./cmd/pi

fmt:
	golangci-lint fmt ./...

test:
	go test ./...

bench:
	go test -run '^$$' -bench '^BenchmarkAvailableModels$$' -count=5 -benchmem -benchtime=400ms ./internal/service/coding
	go test -run '^$$' -bench '^BenchmarkWireStream$$' -count=5 -benchmem -benchtime=400ms ./internal/domain/agent
	go test -run '^$$' -bench '^BenchmarkOpenTree$$' -count=5 -benchmem -benchtime=400ms ./internal/ui/tui
	go test -run '^$$' -bench '^BenchmarkGrepSparse$$' -count=5 -benchmem -benchtime=500ms ./internal/integration/local/tools
	go test -run '^$$' -bench 'Benchmark(AgentTurn|Replay|CatalogSearch)$$' -benchmem -benchtime=350ms -count=3 ./sdk/agent ./internal/domain/chord/delta ./internal/domain/catalog
	go test -run '^$$' -bench 'Benchmark(StreamSnapshots|SessionHistory)$$' -benchmem -count=3 -benchtime=400ms ./internal/integration/external/llm ./internal/repository/session
	go test -run '^$$' -bench '^BenchmarkModelScope$$' -benchmem -count=5 -benchtime=500ms ./internal/config
	go test -timeout 240s -run '^$$' -bench '^BenchmarkTerminalStream$$' -benchmem -count=5 -benchtime=500ms ./internal/ui/tui
	go test -run '^$$' -bench '^BenchmarkSelection$$' -benchmem -count=5 ./internal/repository/session
	go test -run '^$$' -bench '^BenchmarkSessionList$$' -benchmem -count=5 -benchtime=500ms ./internal/repository/session

lint:
	go vet ./...
	golangci-lint run ./...
