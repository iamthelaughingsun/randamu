BINARY := bin/randamu
TEST_DATABASE_URL ?= postgres://randamu:randamu@localhost:5432/randamu?sslmode=disable

.PHONY: build run test test-integration vet fmt db-up db-down docker-up docker-down clean

build:
	go build -trimpath -o $(BINARY) ./cmd/randamu

# Чат и админка в internal/webui/dist.
ui:
	cd web && npm ci && npm ci --prefix dashboard && npm run build

run:
	go run ./cmd/randamu

test:
	go test -race ./...

# Requires `make db-up` first.
test-integration:
	TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -race -count=1 ./internal/e2e/...

vet:
	go vet ./...

fmt:
	gofmt -w .

db-up:
	docker compose up -d postgres

db-down:
	docker compose down

docker-up:
	docker compose up --build -d

docker-down:
	docker compose down

clean:
	rm -rf bin
