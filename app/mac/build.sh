#!/usr/bin/env bash
# Builds the Crew app for the Mac (Apple silicon) as an app bundle, ad-hoc signed:
#   app/mac/build.sh <version> <out-dir>  →  <out-dir>/Crew.app and, both holding it (the names .github/workflows/release.yml expects),
#     <out-dir>/poecrew-app-mac.zip   what the app updates itself from
#     <out-dir>/poecrew-app-mac.dmg   to download: a window with the app and "Applications" to drag it to
# Runs on a Mac with Go and the Xcode command line tools (the windows use Cocoa and WebKit through cgo).
# GOARCH=amd64 builds for Intel Macs instead.
set -euo pipefail
version="${1:?version}"
out="${2:?out-dir}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
arch="${GOARCH:-arm64}"
# These go into the linker's options, where a space would start another one.
case "$version" in *[!A-Za-z0-9.-]*) echo "refused: the version holds characters that do not belong in one" >&2; exit 1 ;; esac
mkdir -p "$out"
out="$(cd "$out" && pwd)"
app="$out/Crew.app" # the visible name is "Crew"; the settings stay in "PoE Crew" (core.SettingsPath)
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cd "$root"
# "Report a problem" reaches the developer's Discord, as in app/windows/build.sh. On a Mac the two values can also
# come from the login keychain, so test builds send real reports without the secret in any file or command line:
#   security add-generic-password -a "$USER" -s poecrew-report-webhook -w      (asks for the value)
#   security add-generic-password -a "$USER" -s poecrew-support-url -w
if [ -z "${POECREW_REPORT_WEBHOOK:-}" ]; then
  POECREW_REPORT_WEBHOOK="$(security find-generic-password -s poecrew-report-webhook -w 2>/dev/null || true)"
fi
if [ -z "${POECREW_SUPPORT_URL:-}" ]; then
  POECREW_SUPPORT_URL="$(security find-generic-password -s poecrew-support-url -w 2>/dev/null || true)"
fi
for v in "${POECREW_REPORT_WEBHOOK:-}" "${POECREW_SUPPORT_URL:-}"; do
  case "$v" in *[!A-Za-z0-9:/._?=\&%~-]*) echo "refused: a build value holds characters that do not belong in an address" >&2; exit 1 ;; esac
done
extra=""
if [ -n "${POECREW_REPORT_WEBHOOK:-}" ]; then extra="$extra -X main.reportWebhook=${POECREW_REPORT_WEBHOOK}"; fi
if [ -n "${POECREW_SUPPORT_URL:-}" ]; then extra="$extra -X main.supportURL=${POECREW_SUPPORT_URL}"; fi
export MACOSX_DEPLOYMENT_TARGET=13.0
# The server inside the app (solo, and the dashboard on this Mac) carries the app's version, as in app/windows/build.sh.
CGO_ENABLED=1 GOOS=darwin GOARCH="$arch" go build -tags ts_omit_webclient -trimpath -ldflags "-s -w -X main.version=${version} -X poecrew/server.serverVersion=${version}${extra}" \
  -o "$app/Contents/MacOS/poecrew" ./app/desktop

# The app icon from the design's logo (app/mac/appicon-512.png, rights held by nixny, see CREDITS.md).
set_dir="$out/AppIcon.iconset"
rm -rf "$set_dir"
mkdir -p "$set_dir"
src="$root/app/mac/appicon-512.png"
for s in 16 32 128 256 512; do
  sips -z "$s" "$s" "$src" --out "$set_dir/icon_${s}x${s}.png" >/dev/null
  d=$((s * 2))
  if [ "$d" -le 512 ]; then sips -z "$d" "$d" "$src" --out "$set_dir/icon_${s}x${s}@2x.png" >/dev/null; fi
done
iconutil -c icns "$set_dir" -o "$app/Contents/Resources/AppIcon.icns"
rm -rf "$set_dir"

# LSUIElement: the app itself lives in the menu bar; its windows show a Dock icon while they are open.
# NSAllowsLocalNetworking: the windows show the app's own pages on 127.0.0.1 (plain http).
# NSDownloadsFolderUsageDescription: macOS asks before an app touches "Downloads" and shows this sentence with it. The app
# does so only for itself while it lies there: it moves to "Applications", updates, or is removed. The sentence has to fit
# all three, there is only one. macOS takes it in its own language from the .lproj folders, else the one in Info.plist.
downloads_en='Crew is still in your Downloads folder and needs access to move, update or remove itself.'
downloads_de='Crew liegt noch im Ordner „Downloads“ und braucht Zugriff, um sich zu verschieben, zu aktualisieren oder zu entfernen.'
for l in en de; do
  mkdir "$app/Contents/Resources/$l.lproj"
  v="downloads_$l"
  printf '"NSDownloadsFolderUsageDescription" = "%s";\n' "${!v}" > "$app/Contents/Resources/$l.lproj/InfoPlist.strings"
  plutil -lint -s "$app/Contents/Resources/$l.lproj/InfoPlist.strings"
done
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
	<key>CFBundleDevelopmentRegion</key><string>en</string>
	<key>CFBundleIdentifier</key><string>io.github.nixny.poecrew</string>
	<key>CFBundleName</key><string>Crew</string>
	<key>CFBundleDisplayName</key><string>Crew</string>
	<key>CFBundleExecutable</key><string>poecrew</string>
	<key>CFBundleIconFile</key><string>AppIcon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>${version}</string>
	<key>CFBundleVersion</key><string>${version}</string>
	<key>LSMinimumSystemVersion</key><string>13.0</string>
	<key>LSUIElement</key><true/>
	<key>NSHighResolutionCapable</key><true/>
	<key>NSDownloadsFolderUsageDescription</key><string>${downloads_en}</string>
	<key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
</dict></plist>
PLIST

# Ad-hoc signature: Apple silicon runs only signed code. Not notarized: the first start of a downloaded copy needs
# System Settings → Privacy & Security → "Open Anyway" (right-click → Open no longer does it since macOS 15).
codesign --force --deep --sign - "$app"
rm -f "$out/poecrew-app-mac.zip"
ditto -c -k --keepParent "$app" "$out/poecrew-app-mac.zip"

# The disk image. The window's look comes from app/mac/dsstore.py.
img="$out/dmg"
rm -rf "$img" "$out/poecrew-app-mac.dmg"
mkdir "$img"
ditto "$app" "$img/Crew.app"
ln -s /Applications "$img/Applications"
python3 -I "$root/app/mac/dsstore.py" "$img/.DS_Store"
for try in 1 2 3 4 5; do # now and then the system still holds the image it is filling ("Resource busy")
  if hdiutil create -quiet -ov -volname Crew -srcfolder "$img" -fs HFS+ -format UDZO -imagekey zlib-level=9 "$out/poecrew-app-mac.dmg"; then break; fi
  [ "$try" -lt 5 ] || { echo "the disk image could not be made" >&2; exit 1; }
  sleep $((try * 2))
done
rm -rf "$img"
hdiutil verify -quiet "$out/poecrew-app-mac.dmg"
echo "built $app, $out/poecrew-app-mac.zip and $out/poecrew-app-mac.dmg"
if [ -n "${POECREW_REPORT_WEBHOOK:-}" ]; then echo "  bug reports: to Discord"; else echo "  bug reports: GitHub only (no webhook)"; fi
