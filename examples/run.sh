#!/bin/sh
# Run orch with the demo config and demo tasks in this folder. Usage: examples/run.sh [orch args]
here=$(cd "$(dirname "$0")" && pwd)
cd "$here/.." || exit 1
go build -o orch ./cmd/orch || exit 1
export XDG_CONFIG_HOME="$here/config" XDG_DATA_HOME="$here/data"
exec ./orch "$@"
