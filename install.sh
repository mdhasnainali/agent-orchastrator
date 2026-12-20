#!/bin/sh
# Install orch on Linux or macOS:
#   curl -fsSL https://raw.githubusercontent.com/mdhasnainali/agent-orchastrator/main/install.sh | sh
# Options (environment variables):
#   ORCH_VERSION      a release tag like v1.2.0 (default: the newest release)
#   ORCH_INSTALL_DIR  where to put the binary (default: ~/.local/bin)
set -eu

REPO=mdhasnainali/agent-orchastrator

fail() {
	echo "orch install: $*" >&2
	exit 1
}

detect_target() {
	os=$(uname -s | tr '[:upper:]' '[:lower:]')
	case $os in
	linux | darwin) ;;
	*) fail "$os is not supported. orch runs on Linux and macOS." ;;
	esac
	arch=$(uname -m)
	case $arch in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "the $arch CPU is not supported. orch runs on amd64 and arm64." ;;
	esac
	echo "${os}_${arch}"
}

sha256() {
	if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1
}

main() {
	command -v curl >/dev/null || fail "curl is needed"
	version=${ORCH_VERSION:-latest}
	bin_dir=${ORCH_INSTALL_DIR:-$HOME/.local/bin}
	asset="orch_$(detect_target).tar.gz"
	if [ "$version" = latest ]; then
		url="https://github.com/$REPO/releases/latest/download"
	else
		url="https://github.com/$REPO/releases/download/$version"
	fi

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	echo "Downloading $asset ($version)..."
	curl -fsSL "$url/$asset" -o "$tmp/$asset" || fail "download failed: $url/$asset"
	curl -fsSL "$url/checksums.txt" -o "$tmp/checksums.txt" || fail "download failed: $url/checksums.txt"

	expected=$(awk -v name="$asset" '$2 == name { print $1 }' "$tmp/checksums.txt")
	[ -n "$expected" ] || fail "checksums.txt has no line for $asset"
	[ "$(sha256 "$tmp/$asset")" = "$expected" ] || fail "checksum mismatch: the download is broken or changed"

	tar -xzf "$tmp/$asset" -C "$tmp" orch
	mkdir -p "$bin_dir"
	mv "$tmp/orch" "$bin_dir/orch"
	chmod 755 "$bin_dir/orch"
	echo "Installed $("$bin_dir/orch" --version) to $bin_dir/orch"
	"$bin_dir/orch" config init 2>/dev/null || true # releases before v0.3.0 have no config init
	# A running scheduler service gets the new binary. It stops only its own process, never your Claude sessions.
	if command -v systemctl >/dev/null 2>&1 && systemctl --user is-active --quiet orch 2>/dev/null; then
		systemctl --user restart orch && echo "Restarted the scheduler: it runs the new version now."
	elif command -v launchctl >/dev/null 2>&1 && launchctl print "gui/$(id -u)/dev.orch.daemon" >/dev/null 2>&1; then
		launchctl kickstart -k "gui/$(id -u)/dev.orch.daemon" && echo "Restarted the scheduler: it runs the new version now."
	fi

	case ":$PATH:" in
	*":$bin_dir:"*) ;;
	*) echo "Add $bin_dir to your PATH, for example: echo 'export PATH=\"$bin_dir:\$PATH\"' >> ~/.zshrc" ;;
	esac
	echo "Next: run 'orch doctor' to check your setup."
}

# Everything runs from main, so a half-downloaded script does nothing.
main "$@"
