#!/bin/sh
# Runs an isolated Hop development instance beside an installed release copy.
# Uses config.Development ports (17892/19092/17855), helper.Absent (never
# touches the privileged TUN helper), separate window state, and a disabled
# login item.
#
# usage:
#   scripts/run-dev.sh [--build] [--clone-data] [--fresh]
#   scripts/run-dev.sh --clean
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

die() {
	echo "run-dev: $*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
usage:
  scripts/run-dev.sh [--build] [--clone-data] [--fresh]
  scripts/run-dev.sh --clean

options:
  --build       Build a standalone app under build/dev and run it in the foreground
                with HOP_INSTANCE=dev. Without --build, runs `go tool mygo dev`.
  --clone-data  Copy subscriptions, rules, bypass/fake-ip lists, traffic history,
                geodata, and a sanitized settings.json (systemProxy, tun, and
                globalShortcuts forced false; mixed-port and secrets excluded) from
                the release data dir into the target dev data dir.
  --fresh       Run against a temporary 0700 directory via HOP_APP_DIR and delete it
                when the dev instance exits.
  --clean       Remove the development data dir and exit.
  -h, --help    Show this help message.
EOF
}

do_build=0
do_clone=0
do_fresh=0
do_clean=0

while [ "$#" -gt 0 ]; do
	case "$1" in
	--build) do_build=1 ;;
	--clone-data) do_clone=1 ;;
	--fresh) do_fresh=1 ;;
	--clean) do_clean=1 ;;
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

case "$(uname -s)" in
Darwin) os="darwin" ;;
Linux) os="linux" ;;
*) die "this script supports macOS and Linux" ;;
esac

if [ "$os" = "darwin" ]; then
	release_dir="$HOME/Library/Application Support/hop"
	default_dev_dir="$HOME/Library/Application Support/hop-dev"
else
	config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
	release_dir="$config_home/hop"
	default_dev_dir="$config_home/hop-dev"
fi

if [ "$do_clean" -eq 1 ]; then
	if [ "$do_build" -eq 1 ] || [ "$do_clone" -eq 1 ] || [ "$do_fresh" -eq 1 ]; then
		die "--clean cannot be combined with other flags"
	fi
	dev_dir="$default_dev_dir"
	if [ -d "$dev_dir" ]; then
		rm -rf "$dev_dir"
		echo "Removed $dev_dir"
	else
		echo "Nothing to remove ($dev_dir does not exist)"
	fi
	exit 0
fi

case "$(uname -m)" in
arm64 | aarch64) arch="arm64" ;;
x86_64) arch="amd64" ;;
*) die "unsupported architecture: $(uname -m)" ;;
esac

icon_backup=""
fresh_dir=""

restore_icon() {
	if [ -n "$icon_backup" ] && [ -f "$icon_backup" ]; then
		cp "$icon_backup" "$root/resources/icon.png"
		rm -f "$icon_backup"
		icon_backup=""
	fi
}

cleanup() {
	restore_icon
	if [ -n "$fresh_dir" ] && [ -d "$fresh_dir" ]; then
		rm -rf "$fresh_dir"
		fresh_dir=""
	fi
}
trap cleanup EXIT INT TERM

canon_dir() {
	(
		target="$1"
		if [ -d "$target" ]; then
			cd "$target" && pwd -P
		else
			parent=$(dirname "$target")
			base=$(basename "$target")
			if [ -d "$parent" ]; then
				printf '%s/%s\n' "$(cd "$parent" && pwd -P)" "$base"
			else
				printf '%s\n' "$target"
			fi
		fi
	)
}

if [ "$do_fresh" -eq 1 ]; then
	fresh_dir=$(umask 077 && mktemp -d "${TMPDIR:-/tmp}/hop-dev.XXXXXX")
	target_dir="$fresh_dir"
	export HOP_APP_DIR="$target_dir"
elif [ -n "${HOP_APP_DIR:-}" ]; then
	case "$HOP_APP_DIR" in
	/*) ;;
	*) die "HOP_APP_DIR must be an absolute path (got $HOP_APP_DIR)" ;;
	esac
	target_dir="$HOP_APP_DIR"
else
	target_dir="$default_dev_dir"
fi

if [ "$(canon_dir "$target_dir")" = "$(canon_dir "$release_dir")" ]; then
	die "refusing to point the dev instance at the release data dir ($release_dir)"
fi

clone_release_data() {
	command -v jq >/dev/null 2>&1 || die "jq is required for --clone-data"
	[ -d "$release_dir" ] || die "release data dir does not exist: $release_dir"

	(
		umask 077
		mkdir -p "$target_dir"
		chmod 0700 "$target_dir"

		# Copy saved subscriptions without touching or printing their contents.
		if [ -d "$release_dir/subscriptions" ]; then
			rm -rf "$target_dir/subscriptions"
			cp -R "$release_dir/subscriptions" "$target_dir/subscriptions"
			chmod -R go-rwx "$target_dir/subscriptions"
		fi

		for file in custom-rules.json fake-ip-exceptions.json proxy-bypass.json traffic.json geodata.json mode; do
			if [ -f "$release_dir/$file" ]; then
				cp "$release_dir/$file" "$target_dir/$file"
				chmod 0600 "$target_dir/$file"
			fi
		done

		# Copy cached geodata databases without the release helper sync stamp.
		if [ -d "$release_dir/geodata" ]; then
			rm -rf "$target_dir/geodata"
			cp -R "$release_dir/geodata" "$target_dir/geodata"
			rm -f "$target_dir/geodata/.helper-synced"
			chmod -R go-rwx "$target_dir/geodata"
		fi

		# Sanitize settings.json so dev never auto-enables system proxy, TUN,
		# LAN sharing, or global shortcuts colliding with the release app.
		if [ -f "$release_dir/settings.json" ]; then
			tmp_settings=$(mktemp "$target_dir/settings.json.XXXXXX")
			jq '.systemProxy = false | .tun = false | .globalShortcuts = false | if has("allowLAN") then .allowLAN = false else . end' \
				"$release_dir/settings.json" >"$tmp_settings"
			chmod 0600 "$tmp_settings"
			mv "$tmp_settings" "$target_dir/settings.json"
		fi

		# Keep dev on its own mixed port (17892), secret, and credentials.
		rm -f "$target_dir/mixed-port" "$target_dir/lan-credential"
	)
	echo "Cloned sanitized data into $target_dir"
}

if [ "$do_clone" -eq 1 ]; then
	clone_release_data
fi

if [ ! -f "resources/$os-$arch/bin/mihomo" ]; then
	scripts/fetch-mihomo.sh "$os-$arch"
fi

export HOP_INSTANCE="dev"
echo "Starting Hop (Dev): appDir=$target_dir ports=17892/19092/17855 helper=disabled"

if [ "$do_build" -eq 1 ]; then
	if [ "$os" = "darwin" ]; then
		if [ ! -f "resources/darwin-$arch/bin/hop-helper" ]; then
			scripts/build-helper.sh "darwin-$arch"
		fi
		icon_backup=$(mktemp "${TMPDIR:-/tmp}/hop-icon.XXXXXX")
		cp resources/icon.png "$icon_backup"
		cp packaging/icon-macos.png resources/icon.png

		go tool mygo build -platform "darwin/$arch" -o build/dev -skip-dmg
		# Restore master icon immediately so the working tree stays clean while running.
		restore_icon

		app="$root/build/dev/darwin-$arch/Hop.app"
		bin="$app/Contents/MacOS/Hop"
		[ -x "$bin" ] || die "built executable not found: $bin"
		"$bin"
	else
		go tool mygo build -platform "linux/$arch" -o build/dev
		bin="$root/build/dev/linux-$arch/hop"
		[ -x "$bin" ] || die "built executable not found: $bin"
		"$bin"
	fi
else
	go tool mygo dev
fi
