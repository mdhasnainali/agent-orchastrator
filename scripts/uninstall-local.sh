#!/bin/sh
# Remove orch: stop and remove the scheduler service, then delete the binary.
# Usage: scripts/uninstall-local.sh           keeps your tasks and settings
#        scripts/uninstall-local.sh --purge   also deletes the config and data folders (asks first)
# Goal folders, repos and Claude chats are never touched.
set -eu
bin_dir=${ORCH_INSTALL_DIR:-$HOME/.local/bin}
config_dir=${XDG_CONFIG_HOME:-$HOME/.config}/orch
data_dir=${XDG_DATA_HOME:-$HOME/.local/share}/orch
purge=no
case ${1:-} in
--purge) purge=yes ;;
"") ;;
*) echo "usage: $0 [--purge]" >&2 && exit 2 ;;
esac

case $(uname -s) in
Linux)
	service=$HOME/.config/systemd/user/orch.service
	if [ -f "$service" ]; then
		systemctl --user disable --now orch 2>/dev/null || true
		rm -f "$service"
		systemctl --user daemon-reload 2>/dev/null || true
		echo "Removed the scheduler service."
	fi
	;;
Darwin)
	service=$HOME/Library/LaunchAgents/dev.orch.daemon.plist
	if [ -f "$service" ]; then
		launchctl bootout "gui/$(id -u)" "$service" 2>/dev/null || true
		rm -f "$service"
		echo "Removed the scheduler service."
	fi
	;;
esac

if [ -f "$bin_dir/orch" ]; then
	rm -f "$bin_dir/orch"
	echo "Removed $bin_dir/orch"
fi

if [ "$purge" = yes ]; then
	echo "This deletes your tasks, runs, templates, settings and Discord token:"
	echo "  $config_dir"
	echo "  $data_dir"
	printf 'Type yes to delete them: '
	read -r answer
	if [ "$answer" = yes ]; then
		rm -rf "$config_dir" "$data_dir"
		echo "Deleted."
	else
		echo "Kept them."
	fi
else
	echo "Kept your tasks and settings in $config_dir and $data_dir. Use --purge to delete them."
fi
echo "A scheduler you started by hand (orch daemon) keeps running until you stop it with ctrl+c."
