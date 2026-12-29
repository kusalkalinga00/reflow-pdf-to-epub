#!/usr/bin/env bash
# Builds the static browser site into dist/site.
#
# The whole conversion pipeline is compiled for GOOS=js GOARCH=wasm. PDFium
# comes from the pinned go-pdfium module's bundled pdfium.wasm, driven through
# the small host bridge in browser/site/pdfhost.js. The go-pdfium module is
# copied out of the read-only module cache into .browser/ and patched there so
# the main go.mod never carries a replace directive.
set -euo pipefail

cd "$(dirname "$0")/.."
root="$PWD"

pdfium_dir="${PDFIUM_DIR:-$root/.pdfium}"
go_pdfium_version="v1.21.4"
wasm_limit=$((25 * 1024 * 1024))

if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$1" | awk '{print $1}'; }
elif command -v shasum >/dev/null 2>&1; then
	sha256() { shasum -a 256 "$1" | awk '{print $1}'; }
else
	echo "site: neither sha256sum nor shasum was found" >&2
	exit 1
fi

hash12() {
	sha256 "$1" | cut -c1-12 | tr '[:upper:]' '[:lower:]'
}

missing() {
	echo "site: missing $1 ($2)" >&2
	exit 1
}

require_file() {
	[ -f "$1" ] || missing "$1" "$2"
}

# Rewrite a module's plain name in the built engine copy; the source keeps the
# plain names. Each replacement must land exactly once or publishing is wrong.
rewrite_module_file() {
	name="$1"
	target="$2"
	file=dist/site/engine.js
	from="\"$name.wasm\""
	to="\"$target\""
	count="$(grep -oF "$from" "$file" | wc -l | tr -d ' ')" || true
	if [ "$count" -ne 1 ]; then
		echo "site: expected $from exactly once in $file, found $count" >&2
		exit 1
	fi
	sed "s/\"$name\.wasm\"/\"$target\"/" "$file" >"$file.tmp"
	mv "$file.tmp" "$file"
	after="$(grep -oF "$to" "$file" | wc -l | tr -d ' ')" || true
	if [ "$after" -ne 1 ] || grep -qF "$from" "$file"; then
		echo "site: failed to rewrite $from to $to exactly once in $file" >&2
		exit 1
	fi
}

# Check every input before deleting or rewriting anything, so a broken
# checkout fails with the missing path instead of a partial site.
for f in internal/web/static/index.html internal/web/static/app.css internal/web/static/app.js; do
	require_file "$f" "page asset"
done
require_file browser/site/engine.js "page engine"
require_file browser/site/_headers "static host headers"
require_file browser/site/worker.js "web worker"
require_file browser/site/pdfhost.js "PDFium host bridge"
require_file browser/pdfium/webassembly.go.txt "patched go-pdfium webassembly.go"
require_file browser/pdfium/js.go.txt "patched go-pdfium js runtime"
require_file browser/main.go "Go wasm entry point"
require_file go.mod "Go module file"
require_file go.sum "Go module checksums"
require_file LICENSE "licence"
require_file NOTICE "notice"
require_file THIRD_PARTY.md "third-party notices"

goroot="$(go env GOROOT)"
wasm_exec="$goroot/lib/wasm/wasm_exec.js"
require_file "$wasm_exec" "Go wasm runtime support"
go_license="$goroot/LICENSE"
require_file "$go_license" "Go licence"

pdfium_license_dir="$pdfium_dir/licenses"
[ -d "$pdfium_license_dir" ] || missing "$pdfium_license_dir" "PDFium licence files (run make deps)"
require_file "$pdfium_dir/LICENSE" "PDFium SDK licence (run make deps)"

module_version="$(go list -m -f '{{.Version}}' github.com/klippa-app/go-pdfium)"
if [ "$module_version" != "$go_pdfium_version" ]; then
	echo "site: go-pdfium is $module_version, but the browser patch is for $go_pdfium_version" >&2
	exit 1
fi
# A clean checkout may have no module cache entry yet; make sure the pinned
# module is present before reading its directory and its bundled pdfium.wasm.
go mod download github.com/klippa-app/go-pdfium
module_dir="$(go list -m -f '{{.Dir}}' github.com/klippa-app/go-pdfium)"
[ -n "$module_dir" ] && [ -d "$module_dir" ] || missing "$module_dir" "go-pdfium module cache directory"
require_file "$module_dir/LICENSE" "go-pdfium licence"
require_file "$module_dir/internal/pdfium_wasm/pdfium.wasm" "PDFium WebAssembly module"

# An interrupted earlier run may have left read-only directories and files
# copied from the module cache in .browser; make them writable before deleting.
if [ -e .browser ]; then
	chmod -R u+w .browser 2>/dev/null || true
fi
if [ -e dist/site ]; then
	chmod -R u+w dist/site 2>/dev/null || true
fi
rm -rf .browser dist/site
mkdir -p .browser dist/site/licenses

cp -R "$module_dir/." .browser/go-pdfium/
chmod -R u+w .browser/go-pdfium
cp browser/pdfium/webassembly.go.txt .browser/go-pdfium/webassembly/webassembly.go
cp browser/pdfium/js.go.txt .browser/go-pdfium/webassembly/js.go
cp go.mod .browser/go.mod
cp go.sum .browser/go.sum
printf '\nreplace github.com/klippa-app/go-pdfium => ./.browser/go-pdfium\n' >>.browser/go.mod

# No git revision goes into the module: it would change the hash in its name,
# and make every visitor download it again, on commits that change no code.
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build \
	-modfile=.browser/go.mod \
	-trimpath \
	-buildvcs=false \
	-ldflags "-s -w" \
	-o dist/site/app.wasm ./browser
app_file="app.$(hash12 dist/site/app.wasm).wasm"
mv dist/site/app.wasm "dist/site/$app_file"

# The browser page compiles pdfium.wasm itself and cannot expose its export
# signatures to the worker, so derive them once from the pinned module at
# build time. The worker imports this ES module and makes no fetch of its own.
CGO_ENABLED=0 go run ./browser/sigs \
	-wasm "$module_dir/internal/pdfium_wasm/pdfium.wasm" \
	-out dist/site/pdfium-signatures.js

cp "$module_dir/internal/pdfium_wasm/pdfium.wasm" dist/site/pdfium.wasm
pdfium_file="pdfium.$(hash12 dist/site/pdfium.wasm).wasm"
mv dist/site/pdfium.wasm "dist/site/$pdfium_file"
cp "$wasm_exec" dist/site/wasm_exec.js
cp internal/web/static/index.html internal/web/static/app.css internal/web/static/app.js dist/site/
cp browser/site/engine.js dist/site/engine.js
rewrite_module_file app "$app_file"
rewrite_module_file pdfium "$pdfium_file"
cp browser/site/_headers dist/site/_headers
if [ -n "$(tail -c 1 dist/site/_headers)" ]; then
	printf '\n' >>dist/site/_headers
fi
for module_file in "$app_file" "$pdfium_file"; do
	printf '/%s\n  Cache-Control: public, max-age=31536000, immutable\n' "$module_file" >>dist/site/_headers
done
cp browser/site/worker.js browser/site/pdfhost.js dist/site/

cp LICENSE NOTICE THIRD_PARTY.md dist/site/licenses/
mkdir -p dist/site/licenses/go-pdfium dist/site/licenses/pdfium dist/site/licenses/go
cp "$module_dir/LICENSE" dist/site/licenses/go-pdfium/LICENSE
cp "$pdfium_dir/LICENSE" dist/site/licenses/pdfium/LICENSE
cp -R "$pdfium_license_dir" dist/site/licenses/pdfium/licenses
cp "$go_license" dist/site/licenses/go/LICENSE

# Every Go module whose packages are linked into app.wasm gets its own licence
# directory, taken from the module directory Go itself resolves for the js
# build. A linked module without a licence file fails the build.
linked_modules="$(GOOS=js GOARCH=wasm CGO_ENABLED=0 go list -modfile=.browser/go.mod -deps \
	-f '{{if .Module}}{{.Module.Path}}|{{.Module.Dir}}{{end}}' ./browser | sort -u)"
[ -n "$linked_modules" ] || missing "go list -deps" "linked Go modules"
while IFS='|' read -r module_path linked_dir; do
	[ -n "$module_path" ] || continue
	[ -d "$linked_dir" ] || missing "$linked_dir" "linked Go module $module_path"
	dest="dist/site/licenses/go-modules/$module_path"
	mkdir -p "$dest"
	license_found=0
	for f in "$linked_dir"/*; do
		[ -f "$f" ] || continue
		base="$(basename "$f")"
		lower="$(printf '%s' "$base" | tr '[:upper:]' '[:lower:]')"
		case "$lower" in
		license* | licence* | copying*)
			cp "$f" "$dest/$base"
			license_found=1
			;;
		notice*)
			cp "$f" "$dest/$base"
			;;
		esac
	done
	if [ "$license_found" -ne 1 ]; then
		echo "site: linked Go module $module_path has no licence file in $linked_dir" >&2
		exit 1
	fi
done <<<"$linked_modules"

require_file dist/site/pdfium-signatures.js "generated PDFium export signatures"
# The static hosts cap any single file at 25 MiB (26,214,400 bytes), so site.sh
# fails when a wasm module reaches that limit. The app module sits just below
# it today; keep this check honest as the pipeline changes.
for wasm in "dist/site/$app_file" "dist/site/$pdfium_file"; do
	[ -f "$wasm" ] || missing "$wasm" "built WebAssembly module"
	size="$(wc -c <"$wasm" | tr -d ' ')"
	if [ "$size" -ge "$wasm_limit" ]; then
		echo "site: $wasm is $size bytes, at or above the 25 MiB host limit ($wasm_limit bytes)" >&2
		exit 1
	fi
	echo "site: $(basename "$wasm") $size bytes"
done
