#!/usr/bin/env bash
# Downloads a pinned kindling-cli release and verifies its checksum.
#
# kindling-cli turns a finished EPUB into AZW3. It is optional: the Makefile
# exposes it as its own target, never as part of deps, and exports KINDLING_BIN
# only when the binary is already installed.
set -euo pipefail

dir="${KINDLING_DIR:-$PWD/.kindling}"
version="${KINDLING_VERSION:-0.46.4}"
target="$dir/kindling-$version/kindling-cli"

if [ -f "$target" ]; then
	echo "kindling: already installed in $dir"
	exit 0
fi

if [ "$version" != 0.46.4 ]; then
	echo "kindling: no pinned checksum for version $version" >&2
	exit 1
fi

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "$os" in
darwin) os=mac ;;
linux) os=linux ;;
*)
	echo "kindling: unsupported OS: $os (Kindle output is optional)" >&2
	exit 1
	;;
esac

url="https://github.com/open-greek/kindling/releases/download/v$version"

# Linux arm64 has no prebuilt release asset; build the pinned crate instead,
# into a private root so the user's ~/.cargo/bin is untouched.
if [ "$os" = linux ]; then
	case "$arch" in
	x86_64 | amd64)
		asset=kindling-cli-linux
		sum=3970ad32a5b2291d021d8130a8b6c097ae6eba202533f878fd00c00d7203a77e
		;;
	arm64 | aarch64)
		if ! command -v cargo >/dev/null 2>&1; then
			echo "kindling: no prebuilt binary for Linux arm64 and cargo was not found." >&2
			echo "kindling: Kindle output is optional; install kindling-cli or set KINDLING_BIN to enable it." >&2
			exit 1
		fi
		echo "kindling: no prebuilt binary for Linux arm64; building kindling-mobi $version with cargo"
		created_dir=0
		[ -d "$dir" ] || { mkdir -p "$dir"; created_dir=1; }
		tmp_root="$(mktemp -d "$dir/.cargo.XXXXXX")"
		cleanup() {
			rm -rf "$tmp_root"
			if [ "$created_dir" = 1 ]; then
				rmdir "$dir" 2>/dev/null || true
			fi
		}
		trap cleanup EXIT
		cargo install kindling-mobi --version "$version" --locked --root "$tmp_root"
		mkdir -p "$(dirname "$target")"
		cp "$tmp_root/bin/kindling-cli" "$target"
		chmod +x "$target"
		echo "kindling: installed $version in $dir"
		exit 0
		;;
	*)
		echo "kindling: unsupported architecture: $arch" >&2
		exit 1
		;;
	esac
else
	case "$arch" in
	arm64 | aarch64)
		asset=kindling-cli-mac-apple-silicon
		sum=9ec4278dc5be39e4b2df267df943c34005f39d21c7283ff5377a31c1e87e423b
		;;
	x86_64 | amd64)
		asset=kindling-cli-mac-intel
		sum=dd4cadf24dbed4f541d124513583f72191d844e2e972638327bee980abb5cafd
		;;
	*)
		echo "kindling: unsupported architecture: $arch" >&2
		exit 1
		;;
	esac
fi

if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$1" | awk '{print $1}'; }
elif command -v shasum >/dev/null 2>&1; then
	sha256() { shasum -a 256 "$1" | awk '{print $1}'; }
else
	echo "kindling: neither sha256sum nor shasum was found" >&2
	exit 1
fi

created_dir=0
[ -d "$dir" ] || { mkdir -p "$dir"; created_dir=1; }
tmp="$(mktemp "$dir/.kindling-cli.XXXXXX")"
cleanup() {
	rm -f "$tmp"
	if [ "$created_dir" = 1 ]; then
		rmdir "$dir" 2>/dev/null || true
	fi
}
trap cleanup EXIT

echo "kindling: downloading $url/$asset"
curl -fsSL -o "$tmp" "$url/$asset"

actual="$(sha256 "$tmp")"
if [ "$actual" != "$sum" ]; then
	echo "kindling: checksum mismatch for $asset" >&2
	echo "kindling: expected $sum" >&2
	echo "kindling: got      $actual" >&2
	echo "kindling: the download was removed" >&2
	exit 1
fi

mkdir -p "$(dirname "$target")"
install -m 0755 "$tmp" "$target"
rm -f "$tmp"

echo "kindling: installed $version in $dir"
