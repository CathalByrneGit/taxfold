.PHONY: build test lint check clean frontend frontend-deps frontend-test dev dist test-wasm demo-wasm demo demo-e2e site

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

# The browser demo's storage and query code, run as js/wasm under Node. The
# environment is cleared because Go's wasm runner fails on a large one.
WASM_RUN = env -i PATH="$$PATH" HOME="$$HOME" "$$(go env GOROOT)/lib/wasm/go_js_wasm_exec"

test-wasm:
	mkdir -p bin
	GOOS=js GOARCH=wasm go test -c -o bin/store.test.wasm ./internal/store/sqlite
	GOOS=js GOARCH=wasm go test -c -o bin/query.test.wasm ./internal/query
	GOOS=js GOARCH=wasm go test -c -o bin/bridge.test.wasm ./cmd/taxfold-demo
	cd internal/store/sqlite && $(WASM_RUN) $(CURDIR)/bin/store.test.wasm -test.v
	cd internal/query && $(WASM_RUN) $(CURDIR)/bin/query.test.wasm -test.v
	cd cmd/taxfold-demo && $(WASM_RUN) $(CURDIR)/bin/bridge.test.wasm -test.v

# The demo's program and the files its page loads, in frontend/dist-demo.
# wasm_exec.js comes from the installed Go so it matches the compiler.
DEMO_OUT = frontend/dist-demo

demo-wasm:
	mkdir -p $(DEMO_OUT)
	GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o bin/taxfold.wasm ./cmd/taxfold-demo
	gzip -9 -c bin/taxfold.wasm > $(DEMO_OUT)/taxfold.wasm.bin
	install -m 644 "$$(go env GOROOT)/lib/wasm/wasm_exec.js" $(DEMO_OUT)/wasm_exec.js
	cp frontend/demo/memfs.js frontend/demo/worker.js $(DEMO_OUT)/
	cp internal/demo/files/sample-bunq.csv $(DEMO_OUT)/
	@ls -l $(DEMO_OUT)/taxfold.wasm.bin | awk '{printf "compressed program: %.1f MB\n", $$5/1048576}'

# The whole demo in frontend/dist-demo. The app is built first because Vite
# clears its output folder; the program, worker and sample are added after.
demo: frontend-deps
	cd frontend && DEMO_VERSION=$$(git rev-parse --short HEAD 2>/dev/null || date +%s) $(BUN) run build:demo
	$(MAKE) demo-wasm

# The published site in bin/site: the landing page, the licence and notices,
# and the demo under demo/. CI builds it into an empty folder; a local run
# keeps any older hashed files from a previous build, which nothing links to.
site: demo
	mkdir -p bin/site/demo
	cp website/index.html bin/site/index.html
	cp LICENSE bin/site/LICENSE.txt
	cp NOTICE bin/site/NOTICE.txt
	cp -R frontend/dist-demo/. bin/site/demo/

# Browser tests for the demo. They serve it from e2e/.demo-root under
# /taxfold/demo/, the sub-path GitHub Pages uses (a symlink to dist-demo).
demo-e2e: demo
	mkdir -p e2e/.demo-root/taxfold
	ln -sfn $(CURDIR)/frontend/dist-demo e2e/.demo-root/taxfold/demo
	cd e2e && $(BUN) install --frozen-lockfile && $(BUN) run test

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

# Release binaries for every platform in bin/dist, with SHA256SUMS. The
# release workflow runs this on a version tag; VERSION defaults to git describe.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null)
SOURCE_TIME ?= $(shell git log -1 --format=%cI 2>/dev/null)
DISTRIBUTION ?= local-dist
LDFLAGS = -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) \
	-X main.sourceTime=$(SOURCE_TIME) -X main.distribution=$(DISTRIBUTION)
PLATFORMS = linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64

dist: frontend
	rm -rf bin/dist && mkdir -p bin/dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		out=bin/dist/taxfold_$(VERSION)_$${os}_$${arch}$$ext; echo "  $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath \
			-ldflags "$(LDFLAGS)" -o $$out ./cmd/taxfold || exit 1; \
	done
	cd bin/dist && sha256sum taxfold_* > SHA256SUMS

clean:
	rm -rf bin frontend/dist
