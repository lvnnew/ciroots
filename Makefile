# Match goreleaser: semver without a leading "v" (git describe often yields v0.1.0-N-g…).
# Prefer version tags; fall back to always-describe then 0.1.0-dev.
VERSION_RAW ?= $(shell git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null || git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
VERSION ?= $(shell printf '%s' '$(VERSION_RAW)' | sed 's/^v//')
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w \
	-X github.com/lvnnew/ciroots/internal/version.Version=$(VERSION) \
	-X github.com/lvnnew/ciroots/internal/version.Commit=$(COMMIT) \
	-X github.com/lvnnew/ciroots/internal/version.Date=$(DATE)

.PHONY: build test vet fmt demo report gen-demo site clean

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

# Refresh site/report, site/docs, and site/media for local preview (Pages workflow does the same).
site: build
	mkdir -p site/report site/media site/docs
	./bin/ciroots report --snapshot examples/demo.json -o site/report/index.html --no-color
	python3 scripts/site-docs.py
	cp -f assets/demo.gif site/media/
	@echo "preview: python3 -m http.server 8765 --directory site"

clean:
	rm -rf bin/ dist/
	rm -f report.html snapshot.json
