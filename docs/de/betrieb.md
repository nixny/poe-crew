# Betrieb: Updates, Sicherung, Entfernen, Probleme

## Updates

**Skript-Installation:** denselben Installationsbefehl noch einmal ausführen. Einstellungen und Daten bleiben erhalten. Vorher legt das Skript eine Kopie der Crew-Daten an (`/var/lib/poecrew/state.json.before-update-…`, die letzten drei bleiben). Neue Versionen können die Daten so erweitern, dass eine ältere Version sie nicht mehr sauber liest. Willst du zurück auf eine ältere Version, nimm deshalb diese Kopie mit (siehe [Sicherung](#sicherung)).

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

**Docker:** Docker legt keine Kopie an. Sichere vorher den Ordner (siehe [Sicherung](#sicherung)), dann im Ordner ausführen:

```
docker compose -f compose.tailnet.yaml pull && docker compose -f compose.tailnet.yaml up -d
```

Mit Funnel oder eigener Domain steht statt `compose.tailnet.yaml` deine Compose-Datei.

Updates für das Betriebssystem selbst:
- Ubuntu und Debian spielen Sicherheitsupdates automatisch ein („unattended-upgrades“).
- Beim Raspberry Pi gelegentlich `sudo apt update && sudo apt full-upgrade` ausführen.

## Sicherung

Alle Daten liegen in einem Ordner: `/var/lib/poecrew` bzw. im Docker-Volume `poecrew-data`.
Dazu gehört auch die Tailscale-Anmeldung des Servers (Unterordner `tailnet`). Behandle Sicherungen deshalb wie ein Passwort.

**Einfach (für eine Crew reicht das):** Ab und zu eine Kopie ziehen. Am Server:

```
sudo tar czf ~/poecrew-sicherung-$(date +%F).tar.gz -C /var/lib poecrew
```

Danach die Datei auf deinen PC holen. Den Befehl dafür führst du auf deinem PC aus, nicht am Server:

```
scp root@SERVER:~/poecrew-sicherung-*.tar.gz .
```

**Automatisch und verschlüsselt:** Mit `backup/backup.sh` aus dem Projekt (restic). Es sichert jeden Tag verschlüsselt, z. B. auf eine Hetzner Storage Box. Es bleiben 7 tägliche und 4 wöchentliche Stände, gelöschte Daten sind so nach etwa 30 Tagen auch aus der Sicherung weg. Einrichtung am Server:

```
sudo apt-get install restic
sudo install -m 600 /dev/null /etc/poecrew/backup.env
sudo nano /etc/poecrew/backup.env
```

In die Datei gehören zwei Zeilen: wohin gesichert wird und wo das Passwort der Sicherung liegt, zum Beispiel:

```
RESTIC_REPOSITORY=sftp:u123456@u123456.your-storagebox.de:poecrew
RESTIC_PASSWORD_FILE=/etc/poecrew/restic-password
```

Das Passwort selbst schreibst du in `/etc/poecrew/restic-password` (`sudo install -m 600 /dev/null /etc/poecrew/restic-password`, dann mit `sudo nano` eintragen). **Bewahre eine Kopie dieses Passworts außerhalb des Servers auf.** Ohne es lässt sich die Sicherung nicht mehr öffnen. Dann:

```
sudo curl -fsSL -o /opt/poecrew/backup.sh https://raw.githubusercontent.com/nixny/poe-crew/main/backup/backup.sh
sudo chmod 755 /opt/poecrew/backup.sh
sudo /opt/poecrew/backup.sh init
sudo curl -fsSL -o /etc/systemd/system/poecrew-backup.service https://raw.githubusercontent.com/nixny/poe-crew/main/backup/poecrew-backup.service
sudo curl -fsSL -o /etc/systemd/system/poecrew-backup.timer https://raw.githubusercontent.com/nixny/poe-crew/main/backup/poecrew-backup.timer
sudo systemctl daemon-reload && sudo systemctl enable --now poecrew-backup.timer
```

Prüfen: `sudo /opt/poecrew/backup.sh check`. Zurückholen: `sudo /opt/poecrew/backup.sh restore /root/wiederherstellung`, dann den Server anhalten und die Dateien zurück nach `/var/lib/poecrew` kopieren.

## Entfernen

**Skript-Installation.** Alles entfernen, die Daten bleiben erhalten:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash -s -- --uninstall
```

Auch die Daten löschen: `--uninstall --purge-data`.

Danach bei Bedarf noch:
- in der Tailscale-Konsole unter **Machines** das Gerät `poecrew-server` entfernen
  (mit Funnel stattdessen am Server `sudo tailscale logout`)
- den Server bei Hetzner löschen
- die Discord-Anwendung löschen

**Docker:** Im Ordner `docker compose -f compose.tailnet.yaml down` ausführen. Mit `down -v` werden auch die Daten gelöscht.

## Probleme

| Was passiert | Was hilft |
|---|---|
| App findet den Server nicht | `sudo systemctl status poecrew` zeigt, ob der Server läuft. In der Tailscale-Konsole unter **Machines** muss `poecrew-server` als verbunden erscheinen. Sonst die Zugriffsregeln prüfen ([Tailscale](tailscale.md)). |
| Installation endet mit „download failed“, Docker findet `latest` nicht | Es gibt bisher nur Testversionen. Nimm den Installationsbefehl von der [Startseite](../../README.de.md#eigener-crew-server), er nennt die neueste. Bei Docker kommt in die `.env` die Zeile `POECREW_IMAGE=ghcr.io/nixny/poecrew:VERSION`. Statt `VERSION` steht dort die neueste von der [Releases-Seite](https://github.com/nixny/poe-crew/releases), ohne das „v“ davor. |
| Installation endet mit „could not join Tailscale“ | Schlüssel abgelaufen, falsch kopiert oder ohne `tag:poecrew` erzeugt. Neuen Schlüssel erzeugen, in `/etc/poecrew/tailnet_key` eintragen, Installation noch einmal starten. |
| Neue Mitspieler kommen nicht mehr hinein | Der Tailscale-Schlüssel ist nach 90 Tagen abgelaufen. Siehe [Tailscale → Nach 90 Tagen](tailscale.md#nach-90-tagen). |
| Adresse lädt nicht (Funnel) | `tailscale funnel status` zeigt, ob Funnel an ist. |
| „Mit Discord anmelden“ meldet *invalid redirect* | Die Rücksprungadresse bei Discord muss **genau** stimmen: `http://127.0.0.1:47822/auth/callback` (privates Netz) bzw. `https://<deine-adresse>/auth/callback`. |
| Discord-Anmeldung fehlt ganz | Client ID oder Secret fehlen. Danach `sudo systemctl restart poecrew` ausführen. |
| Was sagt der Server? | `sudo journalctl -u poecrew -n 50` ausführen. Docker: `docker compose -f compose.tailnet.yaml logs poecrew` |
| Installation mit `--funnel` bricht wegen Tailscale ab | Das Gerät nutzt Tailscale schon. Die Meldung erklärt, was zu tun ist. |
