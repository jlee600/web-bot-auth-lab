.PHONY: build test demo bench quota limiters replay reliability
build:
	mkdir -p bin
	go build -o bin/gateway ./cmd/gateway
	go build -o bin/lab ./cmd/lab

test:
	go test -race ./...

demo: build
	@python3 demo/run.py demo

bench:
	@$(MAKE) --no-print-directory build >&2
	@python3 demo/run.py bench $(BENCH_ARGS)

quota:
	@$(MAKE) --no-print-directory build >&2
	@python3 demo/run.py quota $(QUOTA_ARGS)

limiters:
	@$(MAKE) --no-print-directory build >&2
	@python3 demo/run.py limiters $(LIMITER_ARGS)

replay:
	@$(MAKE) --no-print-directory build >&2
	@python3 demo/run.py replay $(REPLAY_ARGS)

reliability:
	@$(MAKE) --no-print-directory build >&2
	@python3 demo/run.py reliability
