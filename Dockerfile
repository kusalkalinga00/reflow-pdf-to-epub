# syntax=docker/dockerfile:1

# kindling-cli turns a finished EPUB into AZW3. The pinned crate needs Rust
# 1.88, so it is built here and copied into the runtime stage. Nothing from
# the Reflow source is copied in, so source edits reuse this stage's cache.
FROM rust:1.100-bookworm AS kindling

RUN cargo install kindling-mobi --version 0.46.4 --locked --root /out

# Collect every crate's licence files and index them, because eleven of them
# publish no licence file and their terms are still in force. The index names
# the licence declared in each Cargo.toml and where its source lives.
RUN set -eu; \
	cargo_home="${CARGO_HOME:-/usr/local/cargo}"; \
	mkdir -p /out/licenses; \
	: > /out/CRATES.body; \
	for reg in "$cargo_home"/registry/src/*/; do \
		[ -d "$reg" ] || continue; \
		for crate in "$reg"*/; do \
			[ -f "$crate/Cargo.toml" ] || continue; \
			info=$(awk ' \
				/^\[package\]/ { pkg=1; next } \
				/^\[/ { pkg=0 } \
				pkg && /^name = "/ { s=$0; sub(/^name = "/, "", s); sub(/".*$/, "", s); name=s } \
				pkg && /^version = "/ { s=$0; sub(/^version = "/, "", s); sub(/".*$/, "", s); version=s } \
				pkg && /^license = "/ { s=$0; sub(/^license = "/, "", s); sub(/".*$/, "", s); license=s } \
				END { print name; print version; print license } \
			' "$crate/Cargo.toml"); \
			name=$(printf '%s\n' "$info" | sed -n '1p'); \
			version=$(printf '%s\n' "$info" | sed -n '2p'); \
			license=$(printf '%s\n' "$info" | sed -n '3p'); \
			id="$name-$version"; \
			for f in "$crate"*; do \
				[ -f "$f" ] || continue; \
				lower=$(basename "$f" | tr '[:upper:]' '[:lower:]'); \
				case "$lower" in \
				license*|licence*|copying*|notice*|unlicense*) \
					mkdir -p "/out/licenses/$id"; \
					cp "$f" "/out/licenses/$id/";; \
				esac; \
			done; \
			printf '%s\t%s\thttps://crates.io/crates/%s/%s\n' \
				"$id" "$license" "$name" "$version" >> /out/CRATES.body; \
		done; \
	done; \
	LC_ALL=C sort -o /out/CRATES.body /out/CRATES.body; \
	{ printf 'crate\tlicense\tsource\n'; cat /out/CRATES.body; } > /out/licenses/CRATES.tsv; \
	rm /out/CRATES.body

# Reflow needs CGO (PDFium) and shells out to Tesseract and EPUBCheck, so the
# image is built for its target platform and the runtime carries those tools.
FROM golang:1.27-bookworm AS build

ARG VERSION=dev

RUN apt-get update \
	&& apt-get install -y --no-install-recommends \
		build-essential \
		ca-certificates \
		curl \
		pkg-config \
		unzip \
	&& rm -rf /var/lib/apt/lists/*

WORKDIR /src

# pdfium.sh writes the pkg-config file; the Go binding finds the library
# through it, exactly as the Makefile sets it up for local builds.
ENV PKG_CONFIG_PATH=/src/.pdfium/lib/pkgconfig
# The pinned PDFium exports its experimental API; the tag binds it (see Makefile).
ENV GOFLAGS=-tags=pdfium_experimental

# Both downloads are pinned by the scripts, so the image does not drift.
# EPUBCheck is copied to a stable path here so the runtime stage can take it
# in one layer instead of copying the versioned directory and renaming it.
COPY scripts/pdfium.sh scripts/epubcheck.sh ./scripts/
RUN ./scripts/pdfium.sh \
	&& ./scripts/epubcheck.sh \
	&& mkdir -p /out/epubcheck \
	&& cp -R "$(dirname "$(find .epubcheck -name epubcheck.jar | head -1)")/." /out/epubcheck/

COPY go.mod go.sum ./
RUN go mod download

# Compile the heavy dependencies (the PDFium cgo binding above all) before the
# source is copied, so a source change reuses this layer. The list only warms
# the build cache: a package missing from it is compiled in the real build.
RUN CGO_ENABLED=1 go build -trimpath \
		github.com/klippa-app/go-pdfium/single_threaded \
		github.com/pdfcpu/pdfcpu/pkg/api \
		net/http

COPY . .

RUN CGO_ENABLED=1 go build -trimpath \
		-ldflags "-s -w -X github.com/kusalkalinga00/reflow-pdf-to-epub/internal/version.Version=${VERSION}" \
		-o /out/reflow ./cmd/reflow

FROM debian:bookworm-slim

# Tesseract reads scanned pages; the JRE runs EPUBCheck, which every
# conversion is validated against before it is handed over. Tini is PID 1 so
# killed conversion workers' grandchildren are reaped and SIGTERM reaches
# reflow, which shuts down the worker pool.
RUN apt-get update \
	&& apt-get install -y --no-install-recommends \
		ca-certificates \
		curl \
		default-jre-headless \
		tesseract-ocr \
		tesseract-ocr-eng \
		tini \
	&& rm -rf /var/lib/apt/lists/*

# PDFium is a shared library. /usr/local/lib is on Debian's loader path, so
# ldconfig is enough; the build-time rpath points at a directory that does
# not exist here and is skipped by the loader.
COPY --from=build /src/.pdfium/lib/ /usr/local/lib/
RUN ldconfig

# Keep EPUBCheck's layout: its jar needs the lib/ directory beside it.
COPY --from=build /out/epubcheck /opt/epubcheck

ENV EPUBCHECK_JAR=/opt/epubcheck/epubcheck.jar

COPY --from=build /out/reflow /usr/local/bin/reflow

# kindling-cli runs as a separate process and links none of Reflow's code.
# Its crate index and licence texts come from the build stage; the two
# multi-crate licences are copied too, so the set is complete even if the
# slim base drops /usr/share/common-licenses.
COPY --from=kindling /out/bin/kindling-cli /usr/local/bin/kindling-cli
ENV KINDLING_BIN=/usr/local/bin/kindling-cli
COPY --from=kindling /out/licenses /usr/share/doc/reflow/kindling
COPY --from=kindling /usr/share/common-licenses/Apache-2.0 /usr/share/common-licenses/MPL-2.0 /usr/share/doc/reflow/kindling/

# Apache-2.0 requires the licence and NOTICE to travel with copies of the
# software, and the bundled PDFium builds carry their own licence set.
COPY LICENSE NOTICE THIRD_PARTY.md /usr/share/doc/reflow/
COPY --from=build /src/.pdfium/licenses /usr/share/doc/reflow/pdfium

RUN useradd --system --uid 10001 --home-dir /home/reflow --create-home reflow
USER reflow
WORKDIR /home/reflow

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
	CMD curl -fsS http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["tini", "--", "reflow"]
CMD ["serve", "-addr", "0.0.0.0:8080"]
