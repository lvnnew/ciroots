VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w \
	-X github.com/lvnnew/ciroots/internal/version.Version=$(VERSION) \
	-X github.com/lvnnew/ciroots/internal/version.Commit=$(COMMIT) \
	-X github.com/lvnnew/ciroots/internal/version.Date=$(DATE)

.PHONY: build test vet fmt demo report gen-demo clean

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/ciroots ./cmd/ciroots

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w $$(go list -f '{{.Dir}}' ./...)

gen-demo:
	go run ./scripts/gen-demo
	cp internal/snapshot/embed/demo.json examples/demo.json

demo: build
	./bin/ciroots demo

report: build
	./bin/ciroots report --snapshot examples/demo.json -o report.html

clean:
	rm -rf bin/ dist/
	rm -f report.html snapshot.json
