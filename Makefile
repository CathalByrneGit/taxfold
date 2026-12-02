.PHONY: build test lint check clean frontend frontend-deps frontend-test dev

BUN ?= bun

# The Go build embeds frontend/dist (the Svelte app), so build it first.
# Building needs Bun (https://bun.sh); the CLI and MCP server need nothing else.
build: frontend
	CGO_ENABLED=0 go build -o bin/taxfold ./cmd/taxfold

test: frontend
	CGO_ENABLED=0 go test -count=1 ./...

lint: frontend
	go vet ./...
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

check: lint test frontend-test

frontend-deps:
	git submodule update --init frontend/vendor/kit-ui
	cd frontend && $(BUN) install --frozen-lockfile

frontend: frontend-deps
	cd frontend && $(BUN) run build

frontend-test: frontend-deps
	cd frontend && $(BUN) run check && $(BUN) test src && $(BUN) run kit-ui-check

# The Vite dev server (hot reload) in front of `taxfold serve`; open the
# token link `serve` prints once, then use http://127.0.0.1:5173.
dev: frontend
	go run ./cmd/taxfold serve & (cd frontend && $(BUN) run dev); kill %1

clean:
	rm -rf bin frontend/dist
