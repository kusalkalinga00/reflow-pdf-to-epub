.PHONY: all build test vet fmt fmt-check tidy check run clean deps docker kindling site

BIN := reflow
PKG := github.com/kusalkalinga00/reflow-pdf-to-epub

# PDFium is discovered through pkg-config; scripts/pdfium.sh installs it into
# $(PDFIUM_DIR) and writes the .pc file that points at it.
PDFIUM_DIR ?= $(CURDIR)/.pdfium
PDFIUM_PC := $(PDFIUM_DIR)/lib/pkgconfig/pdfium.pc
export PKG_CONFIG_PATH := $(PDFIUM_PC:/pdfium.pc=)

# The pinned PDFium exports its experimental API, and go-pdfium only binds it
# under this tag: font names, character origins and advances, and object
# matrices are what tell code from prose and an upright image from a flipped
# one. Without the tag Reflow still builds and falls back to ink geometry.
export GOFLAGS := -tags=pdfium_experimental

EPUBCHECK_DIR ?= $(CURDIR)/.epubcheck
EPUBCHECK_VERSION ?= 5.4.0
EPUBCHECK_JAR := $(EPUBCHECK_DIR)/epubcheck-$(EPUBCHECK_VERSION)/epubcheck.jar
export EPUBCHECK_JAR

# kindling-cli turns a finished EPUB into AZW3. It is optional, so build and
# test work without it; export its path only when it is already installed so
# the tests that need it run, and never override a caller's choice.
KINDLING_DIR ?= $(CURDIR)/.kindling
KINDLING_VERSION ?= 0.46.4
KINDLING_CLI := $(KINDLING_DIR)/kindling-$(KINDLING_VERSION)/kindling-cli
ifneq ($(wildcard $(KINDLING_CLI)),)
KINDLING_BIN ?= $(KINDLING_CLI)
export KINDLING_BIN
endif

all: check build

## deps: download the pinned PDFium SDK if it is not already present
deps: $(PDFIUM_PC) $(EPUBCHECK_JAR)

$(PDFIUM_PC):
	PDFIUM_DIR=$(PDFIUM_DIR) ./scripts/pdfium.sh

$(EPUBCHECK_JAR):
	EPUBCHECK_DIR=$(EPUBCHECK_DIR) EPUBCHECK_VERSION=$(EPUBCHECK_VERSION) ./scripts/epubcheck.sh

## kindling: install the pinned kindling-cli into .kindling/ for AZW3 output
kindling:
	KINDLING_DIR=$(KINDLING_DIR) KINDLING_VERSION=$(KINDLING_VERSION) ./scripts/kindling.sh

## site: build the static browser converter into dist/site
site: deps
	./scripts/site.sh

## build: compile the CLI into bin/
build: deps
	go build -trimpath -ldflags "-X $(PKG)/internal/version.Version=$(shell git describe --tags --always --dirty 2>/dev/null || echo dev)" -o bin/$(BIN) ./cmd/reflow

# The image tag. git describe gives v0.2.0-3-gabc1234 style names, which are
# valid tags but noisy; a release build passes VERSION explicitly.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
IMAGE ?= reflow

## docker: build the container image for this machine's platform
docker:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) -t $(IMAGE):latest .

## up: build and start the web app on http://localhost:8080
up:
	docker compose up -d --build

## down: stop the web app
down:
	docker compose down

## docker-run: run the built image in the foreground, loopback only
docker-run:
	docker run --rm -p 127.0.0.1:8080:8080 $(IMAGE):latest

## test: run the suite with the race detector
test: deps
	go test -race -count=1 ./...

## vet: run go vet
vet: deps
	go vet ./...

## fmt: rewrite files with gofmt
fmt:
	@find . -type d \( -name .git -o -name .browser -o -name dist \) -prune -o -type f -name '*.go' -print | xargs gofmt -w

## fmt-check: fail if any file needs formatting
fmt-check:
	@out="$$(find . -type d \( -name .git -o -name .browser -o -name dist \) -prune -o -type f -name '*.go' -print | xargs gofmt -l)"; \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

## tidy: verify go.mod and go.sum need no changes
tidy: deps
	go mod tidy -diff

## check: everything CI runs
check: deps fmt-check tidy vet test

## run: run the CLI from source (make run -- serve, make run -- convert book.pdf)
#
# Words after `run` are goals to make, not arguments, so they are filtered
# out of the target and handed to the CLI; the catch-all below stops make
# from failing on them.
RUN_ARGS ?= $(filter-out $@,$(MAKECMDGOALS))

run: deps
	go run ./cmd/reflow $(RUN_ARGS) $(ARGS)

# Unknown goals are CLI arguments to `run`, not typos worth failing on.
%:
	@:

## clean: remove build output, keeping the PDFium download
clean:
	rm -rf bin dist

## clean-all: remove build output and downloaded SDKs
clean-all: clean
	rm -rf $(PDFIUM_DIR) $(EPUBCHECK_DIR) $(KINDLING_DIR)
