# Beacon's hook adapter, built from agent-beacon/cli/beacon-hooks with `go build`.
HOOKS ?= beacon-hooks

.PHONY: build test eval replay gif

build:
	go build -o bin/claim-check ./cmd/claim-check

test:
	go vet ./... && go test ./...

eval:
	go run ./tools/eval eval/scenarios/dev.json eval/scenarios/holdout.json eval/scenarios/holdout2.json \
		eval/scenarios/real.json eval/scenarios/real2.json eval/scenarios/real3.json eval/scenarios/real4.json

replay:
	go run ./tools/replay --skip-existing --hooks $(HOOKS) --out testdata/sessions eval/scenarios/*.json

gif: build
	python3 docs/make_gif.py
