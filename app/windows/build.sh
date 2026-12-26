#!/usr/bin/env bash
# Builds the Crew app for Windows. Used by the release workflow (infra/github/workflows/release.yml):
#   app/windows/build.sh <version> <out-dir>  →  <out-dir>/poecrew-app-windows-amd64.exe
# Runs on any system with Go (cross-compiles); the module root is v2/ (the repo root later).
set -euo pipefail
version="${1:?version}"
out="${2:?out-dir}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
mkdir -p "$out"
cd "$root"
# "Report a problem" reaches the developer's Discord: the release workflow passes the webhook (a secret) and the
# invitation to the developer's Discord server; a build without them offers only the GitHub issue.
# These values end up inside the linker's options: one with a space in it could add options of its own, such as
# another release key (-X poecrew/app/core.ProjectPublicKey=...). Only what belongs in a version or an address passes.
case "$version" in *[!A-Za-z0-9.-]*) echo "refused: the version holds characters that do not belong in one" >&2; exit 1 ;; esac
for v in "${POECREW_REPORT_WEBHOOK:-}" "${POECREW_SUPPORT_URL:-}"; do
  case "$v" in *[!A-Za-z0-9:/._?=\&%~-]*) echo "refused: a build value holds characters that do not belong in an address" >&2; exit 1 ;; esac
done
extra=""
if [ -n "${POECREW_REPORT_WEBHOOK:-}" ]; then extra="$extra -X main.reportWebhook=${POECREW_REPORT_WEBHOOK}"; fi
if [ -n "${POECREW_SUPPORT_URL:-}" ]; then extra="$extra -X main.supportURL=${POECREW_SUPPORT_URL}"; fi
# The program's icon is linked in by itself: app/desktop/rsrc_windows_amd64.syso, made by app/windows/mkicon.go.
# The server inside the app (solo, and the dashboard on this PC) carries the app's version: without it the dashboard's
# footer said "2.0.0-dev" in every release.
# -H windowsgui: no console window. The app writes its log to app.log next to its settings (%APPDATA%\PoE Crew\).
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags ts_omit_webclient -trimpath -ldflags "-s -w -H windowsgui -X main.version=${version} -X poecrew/server.serverVersion=${version}${extra}" \
  -o "$out/poecrew-app-windows-amd64.exe" ./app/desktop
echo "built $out/poecrew-app-windows-amd64.exe"
