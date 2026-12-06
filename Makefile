.PHONY: build run test fmt reset-demo

# Load .env if present (demo defaults are built into the binaries otherwise).
ifneq (,$(wildcard .env))
include .env
export
endif

build:
	go build -o bin/platform ./cmd/platform
	go build -o bin/simulated-client ./cmd/simulated-client

# Start the simulated client and the platform; Ctrl-C stops both.
run: build
	@trap 'kill 0' INT TERM EXIT; \
	./bin/simulated-client & \
	./bin/platform & \
	wait

test:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	go vet ./...
	go test -race ./...

fmt:
	gofmt -w .

# Stop both processes first.
reset-demo:
	rm -f data/platform.db* data/client.db*
	@echo "Demo data removed; the next start re-seeds."
