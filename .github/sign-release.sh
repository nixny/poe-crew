#!/usr/bin/env bash
# Signs the files of a release (job "publish" in workflows/release.yml).
#
#   sign-release.sh <version> <built> <dist> [windows] [mac]      the secret key comes in $MINISIGN_SECRET_KEY
#
# <built> holds one folder per build job. Exactly the files listed here must be in it: a signature makes every app and
# every server install what it covers, so nothing else gets one.
set -euo pipefail
version="$1" built="$2" dist="$3"; shift 3
stop() { echo "ERROR: $*" >&2; exit 1; }

files="dist-server-amd64/poecrew-server-linux-amd64
dist-server-arm64/poecrew-server-linux-arm64"
for app in "$@"; do
	case "$app" in
	windows) files="$files
dist-app-windows/poecrew-app-windows-amd64.exe" ;;
	mac) files="$files
dist-app-mac/poecrew-app-mac.zip
dist-app-mac/poecrew-app-mac.dmg" ;;
	*) stop "unknown app: $app" ;;
	esac
done
found="$(cd "$built" && find . ! -type d | sed 's#^\./##' | LC_ALL=C sort)"
[ "$found" = "$(printf '%s\n' "$files" | LC_ALL=C sort)" ] || stop "these files are not the expected ones:
$found"

# The key the apps and the installer have built in. A signature by another one would be a release nobody can install.
public="$(sed -n 's/^var ProjectPublicKey = "\(RW[^"]*\)"$/\1/p' app/core/update.go)"
[ -n "$public" ] || stop "no public key in app/core/update.go"
grep -qxF "MINISIGN_PUBKEY=\"$public\"" install/install.sh || stop "install/install.sh has another public key than the apps"

[ -n "${MINISIGN_SECRET_KEY:-}" ] || stop "MINISIGN_SECRET_KEY is not set – refusing to publish unsigned files"
umask 077
key="$(mktemp)"; trap 'rm -f "$key"' EXIT
printf '%s\n' "$MINISIGN_SECRET_KEY" >"$key"; unset MINISIGN_SECRET_KEY

mkdir "$dist"
printf '%s\n' "$files" | while read -r f; do
	[ -f "$built/$f" ] && [ ! -L "$built/$f" ] && [ -s "$built/$f" ] || stop "$f is empty or no file"
	cp "$built/$f" "$dist/"
done
cp install/install.sh "$dist/poecrew-server-install.sh" # the installer of this very version, to download like the rest
cd "$dist"
sha256sum * >SHA256SUMS
for f in *; do
	comment="poecrew $version $f"
	# -l: classic Ed25519 over the file itself ("Ed"), not pre-hashed with BLAKE2b ("ED"), so the apps can verify with
	# Go's standard library alone.
	minisign -S -l -s "$key" -m "$f" -t "$comment" >/dev/null
	[ "$(sed -n 2p "$f.minisig" | base64 -d | head -c 2)" = Ed ] || stop "unexpected signature type for $f"
	[ "$(minisign -VQm "$f" -x "$f.minisig" -P "$public")" = "$comment" ] || stop "$f: the signature is not by the key the apps know"
done
ls -l
