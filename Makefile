.PHONY: proto build test vet up down certs tidy

GOPATH_BIN := $(shell go env GOPATH)/bin

proto:
	cd proto && $(GOPATH_BIN)/buf generate

tidy:
	go mod tidy

build:
	go build ./...

vet:
	go vet ./...

test:
	go test ./...

test-integration:
	go test -tags=integration ./...

up:
	docker compose -f deployments/docker-compose.yml up --build -d

down:
	docker compose -f deployments/docker-compose.yml down

certs:
	@mkdir -p deployments/certs
	openssl req -x509 -newkey rsa:4096 -keyout deployments/certs/server.key -out deployments/certs/server.crt -days 365 -nodes -subj "/CN=filevault.local"
