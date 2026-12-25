#!/usr/bin/env bash
# Crew – encrypted daily backup of the server's data folder with restic.
#
# Works for both installation types:
#   systemd install: data in /var/lib/poecrew (default)
#   Docker:          POECREW_DATA=$(docker volume inspect -f '{{.Mountpoint}}' <folder>_poecrew-data)
#                    (<folder> = the folder with the compose file; "docker volume ls" shows the exact name)
#
# Settings come from /etc/poecrew/backup.env (root only, 0600):
#   RESTIC_REPOSITORY=sftp:u123456@u123456.your-storagebox.de:poecrew   (e.g. a Hetzner Storage Box)
#   RESTIC_PASSWORD_FILE=/etc/poecrew/restic-password                  (keep a copy OFF the server!)
#   POECREW_DATA=/var/lib/poecrew                                      (optional)
#
# Retention matches the privacy policy: 7 daily + 4 weekly snapshots, so deleted data is gone after about 30 days.
#
# First time:   backup.sh init
# Daily:        backup.sh            (run by poecrew-backup.timer)
# Check:        backup.sh check
# Restore:      backup.sh restore <target-folder>     (latest snapshot; stop the server before copying it back)
set -euo pipefail

ENVFILE=/etc/poecrew/backup.env
[ -f "$ENVFILE" ] && . "$ENVFILE"
DATA="${POECREW_DATA:-/var/lib/poecrew}"
export RESTIC_REPOSITORY RESTIC_PASSWORD_FILE
: "${RESTIC_REPOSITORY:?set RESTIC_REPOSITORY in $ENVFILE}"
: "${RESTIC_PASSWORD_FILE:?set RESTIC_PASSWORD_FILE in $ENVFILE}"
command -v restic >/dev/null || { echo "restic is not installed (apt-get install restic)" >&2; exit 1; }

case "${1:-backup}" in
init)
	restic init
	;;
backup)
	[ -d "$DATA" ] || { echo "data folder not found: $DATA" >&2; exit 1; }
	# The server writes its state file atomically (temp file + rename), so copying while it runs is consistent.
	# Leftover temp files are skipped.
	restic backup --quiet --tag poecrew --exclude '*.tmp' "$DATA"
	restic forget --quiet --tag poecrew --keep-daily 7 --keep-weekly 4 --prune
	echo "backup ok: $(date -Is)"
	;;
check)
	restic snapshots --tag poecrew
	restic check --read-data-subset=5%
	;;
restore)
	target="${2:?usage: backup.sh restore <target-folder>}"
	restic restore latest --tag poecrew --target "$target"
	echo "restored into $target – stop the server, copy it into $DATA, fix ownership, start the server"
	;;
*)
	echo "usage: backup.sh [init|backup|check|restore <folder>]" >&2; exit 2
	;;
esac
