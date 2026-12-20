#!/bin/sh
# Build orch from this folder, test it, install it, and restart the scheduler service if it runs.
# Run it again after every change. Usage: scripts/install-local.sh   (ORCH_INSTALL_DIR changes the folder)
set -eu
cd "$(dirname "$0")/.."
bin_dir=${ORCH_INSTALL_DIR:-$HOME/.local/bin}
# Like v0.1.0-3-g7222400-dirty: orch update treats it as v0.1.0, so it does not replace this build until a newer release exists.
version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)

go vet ./...
go test ./...
mkdir -p "$bin_dir"
go build -trimpath -ldflags "-X main.version=$version" -o "$bin_dir/.orch.new" ./cmd/orch
mv "$bin_dir/.orch.new" "$bin_dir/orch" # a rename, so a running orch keeps its old file
echo "Installed orch $version to $bin_dir/orch"
"$bin_dir/orch" config init

restarted=no
# KillMode=process (Linux) and launchd's own restart stop only the scheduler, never your Claude sessions.
case $(uname -s) in
Linux)
	if systemctl --user is-active --quiet orch 2>/dev/null; then
		systemctl --user restart orch
		restarted=yes
		echo "Restarted the scheduler service."
	fi
	;;
Darwin)
	if launchctl print "gui/$(id -u)/dev.orch.daemon" >/dev/null 2>&1; then
		launchctl kickstart -k "gui/$(id -u)/dev.orch.daemon"
		restarted=yes
		echo "Restarted the scheduler service."
	fi
	;;
esac
if [ "$restarted" = no ] && "$bin_dir/orch" daemon status | grep -q "daemon: running"; then
	echo "A scheduler you started by hand still runs the old version. Stop it (ctrl+c) and run orch daemon again."
fi
