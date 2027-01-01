.PHONY: build run test test-short docker-build prod-up prod-down

build:
	go build -o bin/web ./cmd/web

run:
	go run ./cmd/web

test:
	go test ./...

test-short:
	go test -short ./...

docker-build:
	docker build -t showyourwork:latest .

prod-up:
	docker compose -f compose.yaml -f compose.prod.yaml up -d --build

prod-down:
	docker compose -f compose.yaml -f compose.prod.yaml down
