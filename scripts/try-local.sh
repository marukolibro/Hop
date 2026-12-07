#!/bin/sh
# Safely tests a locally built Hop.app as the real release instance (for
# verifying system proxy, TUN, and privileged helper behavior), then lets you
# restore data from backup and relaunches /Applications/Hop.app.
#
# usage:
#   scripts/try-local.sh [--no-build]
#   scripts/try-local.sh --restore <backup.tar.gz>
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

bundle_id="io.github.marukolibro.hop"
installed_app="/Applications/Hop.app"
release_dir="$HOME/Library/Application Support/hop"
backup_dir="$HOME/Library/Application Support/hop-backups"

die() {
	echo "try-local: $*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
usage:
  scripts/try-local.sh [--no-build]
  scripts/try-local.sh --restore <backup.tar.gz>

options:
  --no-build             Skip rebuilding build/darwin-<arch>/Hop.app and launch the
                         existing bundle.
  --restore <archive>    Gracefully quit Hop, restore ~/Library/Application Support/hop
                         from a backup archive created by this script, and relaunch
                         /Applications/Hop.app.
  -h, --help             Show this help message.
EOF
}

no_build=0
restore_archive=""

while [ "$#" -gt 0 ]; do
	case "$1" in
	--no-build) no_build=1 ;;
	--restore)
		shift
		[ "$#" -gt 0 ] || die "--restore requires a backup archive path"
		restore_archive="$1"
		;;
	-h|--help)
		usage
		exit 0
		;;
	*)
		usage >&2
		die "unknown option: $1"
		;;
	esac
	shift
done

[ "$(uname -s)" = "Darwin" ] || die "this script supports macOS only"

case "$(uname -m)" in
arm64) arch="arm64" ;;
x86_64) arch="amd64" ;;
*) die "unsupported macOS architecture: $(uname -m)" ;;
esac

icon_backup=""
staging_dir=""
backup_file=""
in_session=0

restore_icon() {
	if [ -n "$icon_backup" ] && [ -f "$icon_backup" ]; then
		cp "$icon_backup" "$root/resources/icon.png"
		rm -f "$icon_backup"
		icon_backup=""
	fi
}

cleanup() {
	restore_icon
	if [ -n "$staging_dir" ] && [ -d "$staging_dir" ]; then
		rm -rf "$staging_dir"
		staging_dir=""
	fi
	if [ "$in_session" -eq 1 ] && [ -n "$backup_file" ]; then
		in_session=0
		echo "" >&2
		echo "Interrupted while waiting. Backup kept at: $backup_file" >&2
		echo "After quitting the test build, restore if needed with:" >&2
		echo "  scripts/try-local.sh --restore \"$backup_file\"" >&2
	fi
}
trap cleanup EXIT INT TERM

app_is_running() {
	state=$(osascript -e "application id \"$bundle_id\" is running" 2>/dev/null || echo "false")
	[ "$state" = "true" ]
}

# Ask Hop to quit gracefully so OnQuit clears the system proxy, stops the helper
# core, and flushes traffic history. Never kill by process name or port.
quit_running_hop() {
	if ! app_is_running; then
		return 0
	fi
	echo "Asking running Hop to quit gracefully..."
	osascript -e "tell application id \"$bundle_id\" to quit" >/dev/null 2>&1 || true
	waited=0
	while [ "$waited" -lt 15 ]; do
		if ! app_is_running; then
			return 0
		fi
		sleep 1
		waited=$((waited + 1))
	done
	die "Hop is still running after 15s; quit it from the menu bar and retry"
}

restore_from_archive() {
	archive="$1"
	[ -f "$archive" ] || die "backup archive not found: $archive"
	tar -tzf "$archive" >/dev/null || die "backup archive is corrupt: $archive"

	quit_running_hop

	staging_dir=$(umask 077 && mktemp -d "${TMPDIR:-/tmp}/hop-restore.XXXXXX")
	(
		umask 077
		tar -xzf "$archive" -C "$staging_dir"
		mkdir -p "$release_dir"
		chmod 0700 "$release_dir"

		# Remove only persisted state items; keep logs/, core/, mihomo/, validate/.
		for entry in \
			subscriptions geodata \
			settings.json custom-rules.json fake-ip-exceptions.json \
			proxy-bypass.json traffic.json traffic.json.corrupt geodata.json \
			mode mixed-port controller-secret lan-credential \
			subscription.url subscription.yaml subscription.meta; do
			rm -rf "$release_dir/$entry"
		done

		# Copy every restored entry (including dotfiles inside subdirs) cleanly.
		for item in "$staging_dir"/* "$staging_dir"/.[!.]* "$staging_dir"/..?*; do
			if [ -e "$item" ]; then
				cp -Rp "$item" "$release_dir/"
			fi
		done
		chmod -R go-rwx "$release_dir"
	)
	rm -rf "$staging_dir"
	staging_dir=""
	echo "Restored $release_dir from $archive"
}

relaunch_installed() {
	if [ -d "$installed_app" ]; then
		echo "Relaunching $installed_app..."
		open -a "$installed_app"
	else
		echo "Note: $installed_app is not installed; skipping relaunch."
	fi
}

if [ -n "$restore_archive" ]; then
	[ "$no_build" -eq 0 ] || die "--restore cannot be combined with --no-build"
	restore_from_archive "$restore_archive"
	relaunch_installed
	exit 0
fi

# Require an installed official release before building over build/darwin-<arch>/Hop.app
# so a user running release Hop from build/ cannot accidentally overwrite their only copy.
if [ ! -d "$installed_app" ]; then
	cat >&2 <<'EOF'
try-local: /Applications/Hop.app does not exist.
Install the official release into /Applications first so you always have a safe copy
to return to (and do not overwrite a running bundle inside build/):

  curl -fsSL https://github.com/marukolibro/Hop/releases/latest/download/install.sh | sh
EOF
	exit 1
fi

local_app="$root/build/darwin-$arch/Hop.app"

if [ "$no_build" -eq 0 ]; then
	# Build before quitting the installed app so network connectivity stays up.
	if [ ! -f "resources/darwin-$arch/bin/mihomo" ]; then
		scripts/fetch-mihomo.sh "darwin-$arch"
	fi
	scripts/build-helper.sh "darwin-$arch"

	icon_backup=$(mktemp "${TMPDIR:-/tmp}/hop-icon.XXXXXX")
	cp resources/icon.png "$icon_backup"
	cp packaging/icon-macos.png resources/icon.png

	go tool mygo build -platform "darwin/$arch" -skip-dmg
	restore_icon
fi

[ -d "$local_app" ] || die "local bundle not found: $local_app"

quit_running_hop

backup_file=""
if [ -d "$release_dir" ]; then
	(
		umask 077
		mkdir -p "$backup_dir"
		chmod 0700 "$backup_dir"
	)
	stamp=$(date '+%Y%m%d-%H%M%S')
	backup_file="$backup_dir/hop-$stamp.tar.gz"
	(
		umask 077
		tar \
			--exclude='./mihomo' \
			--exclude='./validate' \
			--exclude='./core' \
			--exclude='./logs' \
			--exclude='./mihomo.pid' \
			-czf "$backup_file" \
			-C "$release_dir" .
		chmod 0600 "$backup_file"
	)
	echo "Backed up $release_dir to $backup_file"
else
	echo "No existing $release_dir to back up."
fi

echo "Launching local build: $local_app"
echo "Note: if helper.Version changed in this branch, macOS may prompt for admin authorization"
echo "      when enabling TUN, and once again after switching back to $installed_app."
echo "Quit the test build (Cmd-Q or menu bar Quit) when finished."

# Launch cleanly as the release instance and wait until the user quits it.
in_session=1
set +e
env -u HOP_INSTANCE -u HOP_APP_DIR open -W -n "$local_app"
open_status=$?
set -e
in_session=0

if [ "$open_status" -ne 0 ]; then
	echo "Local build exited with status $open_status." >&2
fi

if [ -n "$backup_file" ]; then
	echo "Backup kept at: $backup_file"
	if [ -t 0 ]; then
		printf 'Restore %s from backup before relaunching official Hop? [y/N] ' "$release_dir"
		read -r answer || answer=""
		case "$answer" in
		y|Y|yes|YES)
			restore_from_archive "$backup_file"
			;;
		*)
			echo "Keeping current data. To restore later run:"
			echo "  scripts/try-local.sh --restore \"$backup_file\""
			;;
		esac
	else
		echo "Non-interactive stdin; keeping current data. To restore later run:"
		echo "  scripts/try-local.sh --restore \"$backup_file\""
	fi
fi

relaunch_installed
