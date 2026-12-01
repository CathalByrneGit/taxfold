.PHONY: build test lint check clean

build:
	CGO_ENABLED=0 go build -o bin/taxfold ./cmd/taxfold

test:
	CGO_ENABLED=0 go test -count=1 ./...

lint:
	go vet ./...
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

check: lint test

clean:
	rm -rf bin
