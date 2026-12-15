.PHONY: build test demo bench
build:
	mkdir -p bin
	go build -o bin/gateway ./cmd/gateway
	go build -o bin/lab ./cmd/lab

test:
	go test -race ./...

demo: build
	@python3 demo/run.py demo

bench: build
	@python3 demo/run.py bench
