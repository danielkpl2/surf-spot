.PHONY: build ui run test test-go test-web fmt reset-demo docker-up docker-down docker-reset kind-up kind-down

# Load .env if present (demo defaults are built into the binaries otherwise).
ifneq (,$(wildcard .env))
include .env
export
endif

build:
	go build -o bin/platform ./cmd/platform
	go build -o bin/simulated-client ./cmd/simulated-client
	go build -o bin/policy-engine ./cmd/policy-engine

# Build the Angular UI into web/dist/browser (embedded by the platform binary).
ui:
	cd web && npm ci --no-audit --no-fund && npm run build
	touch web/dist/browser/.gitkeep

# Build UI and binaries, then start the simulated client and the platform;
# Ctrl-C stops both.
run: ui build
	@trap 'kill 0' INT TERM EXIT; \
	./bin/simulated-client & \
	./bin/platform & \
	wait

test: test-go test-web

test-go:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	go vet ./...
	go test -race ./...

test-web:
	cd web && npm run typecheck && npm test

fmt:
	gofmt -w .

# Stop both processes first.
reset-demo:
	rm -f data/platform.db* data/client.db*
	@echo "Demo data removed; the next start re-seeds."

# Containers (Docker / Colima). Data lives in named volumes.
docker-up:
	docker compose up -d --build
	@echo "Platform http://localhost:8080 · client http://localhost:8081"

docker-down:
	docker compose down

# Remove the containers and their data volumes (re-seeds on next docker-up).
docker-reset:
	docker compose down -v

# Kubernetes on kind (needs Docker/Colima, kind, kubectl). Publishes localhost:8080/8081,
# so stop docker compose first.
KIND_CLUSTER ?= surfspot

kind-up:
	kind get clusters | grep -qx $(KIND_CLUSTER) || kind create cluster --name $(KIND_CLUSTER) --config deploy/kind/cluster.yaml
	docker compose build
	kind load docker-image surfspot-platform:local surfspot-simulated-client:local surfspot-policy-engine:local --name $(KIND_CLUSTER)
	kubectl --context kind-$(KIND_CLUSTER) apply -k deploy/k8s
	kubectl --context kind-$(KIND_CLUSTER) -n surfspot rollout restart deploy/simulated-client deploy/policy-engine deploy/platform
	kubectl --context kind-$(KIND_CLUSTER) -n surfspot rollout status deploy/simulated-client --timeout=120s
	kubectl --context kind-$(KIND_CLUSTER) -n surfspot rollout status deploy/policy-engine --timeout=120s
	kubectl --context kind-$(KIND_CLUSTER) -n surfspot rollout status deploy/platform --timeout=120s
	@echo "Platform http://localhost:8080 · client http://localhost:8081"

kind-down:
	kind delete cluster --name $(KIND_CLUSTER)
