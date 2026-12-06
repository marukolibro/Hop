#!/bin/sh
# Builds and verifies Hop's signed universal macOS release locally without
# uploading. Official multi-platform releases are built and split across the
# public v<version> release and the internal `updates` release by
# .github/workflows/release.yml when a v<version> tag is pushed.
#
# The update private key is required: from MYGO_UPDATER_PRIVATE_KEY, or from
# the path in mygo.json's updates.privateKey. The key never appears in the
# repository or this output.
#
# usage: scripts/release.sh [--dry-run]
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

die() {
	echo "release: $*" >&2
	exit 1
}

if [ "$#" -gt 1 ]; then
	echo "usage: $0 [--dry-run]" >&2
	exit 2
fi
case "${1:---dry-run}" in
--dry-run) ;;
*)
	echo "usage: $0 [--dry-run]" >&2
	exit 2
	;;
esac

command -v jq >/dev/null 2>&1 || die "jq is required"

version=$(jq -r '.version // empty' mygo.json)
[ -n "$version" ] || die "mygo.json has no version"
update_url=$(jq -r '.updates.url // empty' mygo.json)
[ -n "$update_url" ] || die "mygo.json has no updates.url"
tag="v$version"

grep -Fqx "## $version" CHANGELOG.md || die "CHANGELOG.md has no \"## $version\" section"
notes=$(awk -v v="$version" '
	$0 == "## " v { inside = 1; next }
	inside && /^## / { exit }
	inside { print }
' CHANGELOG.md)
[ -n "$(printf '%s' "$notes" | tr -d '[:space:]')" ] || die "the CHANGELOG.md section for $version is empty"

[ -z "$(git status --porcelain)" ] || die "the working tree has changes; commit or stash them first"
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
	die "tag $tag already exists; bump the version or remove the tag"
fi

if [ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
	key=$(jq -r '.updates.privateKey // empty' mygo.json)
	[ -n "$key" ] || die "mygo.json has no updates.privateKey and MYGO_UPDATER_PRIVATE_KEY is not set"
	case "$key" in
	"~/"*) key="$HOME/${key#"~/"}" ;;
	/*) ;;
	*) key="$root/$key" ;;
	esac
	[ -f "$key" ] || die "the update private key is missing (updates.privateKey in mygo.json)"
fi

# Swap in the macOS rounded icon for the build and restore the master icon on exit.
icon_backup=$(mktemp "${TMPDIR:-/tmp}/hop-icon.XXXXXX")
cp resources/icon.png "$icon_backup"
cleanup() {
	cp "$icon_backup" resources/icon.png
	rm -f "$icon_backup"
}
trap cleanup EXIT INT TERM
cp packaging/icon-macos.png resources/icon.png

# Build one universal app: mygo combines the arm64 and amd64 cores and helpers.
scripts/fetch-mihomo.sh darwin-arm64
scripts/fetch-mihomo.sh darwin-amd64
scripts/build-helper.sh darwin-arm64
scripts/build-helper.sh darwin-amd64

go tool mygo build -platform darwin/universal -skip-dmg

out=$(jq -r '.out // "build"' mygo.json)
dir="$root/$out/darwin-universal"
app="$dir/Hop.app"
archive="$dir/hop-$version-darwin-universal.tar.gz"
manifest="$dir/update-darwin-universal.json"
[ -d "$app" ] || die "the build made no Hop.app"
[ -f "$archive" ] || die "the build made no update archive"
[ -f "$manifest" ] || die "the build made no update manifest"
manifest_version=$(jq -r '.version // empty' "$manifest")
[ "$manifest_version" = "$version" ] || die "the update manifest is for $manifest_version, not $version"
[ -n "$(jq -r '.signature // empty' "$manifest")" ] || die "the update archive is not signed; check the update private key"

echo "Built Hop $version (dry run; nothing was uploaded):"
echo "  $app"
echo "  $archive"
echo "  $manifest"
echo "To publish an official macOS + Windows release, tag and push:"
echo "  git tag $tag && git push origin $tag"
