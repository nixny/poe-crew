# Running it: updates, backup, removal, problems

## Updates

**Script installation:** run the same install command again. Settings and data are kept. Before that, the script makes a copy of the crew data (`/var/lib/poecrew/state.json.before-update-…`, the last three are kept). New versions can extend the data in a way an older version no longer reads cleanly. If you want to go back to an older version, take this copy with you (see [Backup](#backup)).

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

**Docker:** Docker makes no copy. Back up first (see [Backup](#backup)), then in the folder run:

```
docker compose -f compose.tailnet.yaml pull && docker compose -f compose.tailnet.yaml up -d
```

With Funnel or your own domain, use your compose file instead of `compose.tailnet.yaml`.

Updates for the operating system itself:
- Ubuntu and Debian install security updates automatically ("unattended-upgrades").
- On a Raspberry Pi, run `sudo apt update && sudo apt full-upgrade` now and then.

## Backup

All data lives in one folder: `/var/lib/poecrew`, or the Docker volume `poecrew-data`.
It includes the server's Tailscale login (subfolder `tailnet`), so treat backups like a password.

**Simple (enough for one crew):** make a copy now and then. On the server:

```
sudo tar czf ~/poecrew-backup-$(date +%F).tar.gz -C /var/lib poecrew
```

Then fetch the file to your PC. Run this command on your PC, not on the server:

```
scp root@SERVER:~/poecrew-backup-*.tar.gz .
```

**Automatic and encrypted:** with `backup/backup.sh` from the project (restic). It backs up daily and encrypted, e.g. to a Hetzner Storage Box. It keeps 7 daily and 4 weekly snapshots, so deleted data is also gone from the backup after about 30 days. Setup on the server:

```
sudo apt-get install restic
sudo install -m 600 /dev/null /etc/poecrew/backup.env
sudo nano /etc/poecrew/backup.env
```

The file needs two lines: where to back up to and where the backup password is, for example:

```
RESTIC_REPOSITORY=sftp:u123456@u123456.your-storagebox.de:poecrew
RESTIC_PASSWORD_FILE=/etc/poecrew/restic-password
```

Put the password itself into `/etc/poecrew/restic-password` (`sudo install -m 600 /dev/null /etc/poecrew/restic-password`, then enter it with `sudo nano`). **Keep a copy of this password outside the server.** Without it the backup can no longer be opened. Then:

```
sudo curl -fsSL -o /opt/poecrew/backup.sh https://raw.githubusercontent.com/nixny/poe-crew/main/backup/backup.sh
sudo chmod 755 /opt/poecrew/backup.sh
sudo /opt/poecrew/backup.sh init
sudo curl -fsSL -o /etc/systemd/system/poecrew-backup.service https://raw.githubusercontent.com/nixny/poe-crew/main/backup/poecrew-backup.service
sudo curl -fsSL -o /etc/systemd/system/poecrew-backup.timer https://raw.githubusercontent.com/nixny/poe-crew/main/backup/poecrew-backup.timer
sudo systemctl daemon-reload && sudo systemctl enable --now poecrew-backup.timer
```

Check: `sudo /opt/poecrew/backup.sh check`. Restore: `sudo /opt/poecrew/backup.sh restore /root/restore`, then stop the server and copy the files back to `/var/lib/poecrew`.

## Removal

**Script installation.** Remove everything, but keep the data:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash -s -- --uninstall
```

To delete the data as well: `--uninstall --purge-data`.

Afterwards, if you want:
- in the Tailscale console, under **Machines**, remove the device `poecrew-server`
  (with Funnel instead: `sudo tailscale logout` on the server)
- delete the server at Hetzner
- delete the Discord application

**Docker:** in the folder, run `docker compose -f compose.tailnet.yaml down`. With `down -v` the data is deleted too.

## Problems

| What happens | What helps |
|---|---|
| The app can't find the server | `sudo systemctl status poecrew` shows whether the server runs. In the Tailscale console under **Machines**, `poecrew-server` must show as connected. Otherwise check the access rules ([Tailscale](tailscale.md)). |
| The installation ends with "download failed", or Docker does not find `latest` | There are only test versions so far. Take the install command from the [start page](../../README.md#a-crew-server-of-your-own): it names the newest one. With Docker, put the line `POECREW_IMAGE=ghcr.io/nixny/poecrew:VERSION` into `.env`. Instead of `VERSION` write the newest one from the [Releases page](https://github.com/nixny/poe-crew/releases), without the "v" in front. |
| The installer ends with "could not join Tailscale" | The key expired, was copied wrongly or was made without `tag:poecrew`. Generate a new key, put it into `/etc/poecrew/tailnet_key`, run the installer again. |
| New crewmates can't get in any more | The Tailscale key expired after 90 days. See [Tailscale → After 90 days](tailscale.md#after-90-days). |
| The address does not load (Funnel) | `tailscale funnel status` shows whether Funnel is on. |
| "Log in with Discord" says *invalid redirect* | The redirect at Discord must be **exactly** right: `http://127.0.0.1:47822/auth/callback` (private network) or `https://<your-address>/auth/callback`. |
| No Discord login at all | Client ID or secret is missing. Then run `sudo systemctl restart poecrew`. |
| What does the server say? | Run `sudo journalctl -u poecrew -n 50`. Docker: `docker compose -f compose.tailnet.yaml logs poecrew` |
| The installer with `--funnel` stops because of Tailscale | The device already uses Tailscale. The message says what to do. |
