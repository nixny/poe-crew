# Server zu Hause: Raspberry Pi, alter PC oder NAS

Das Gerät muss laufen, wenn ihr spielt, am besten immer. Deine Internetadresse bleibt verborgen,
und am Router musst du nichts einstellen. Der Zugang läuft über dein privates Tailscale-Netz.
Vorher erledigt: [Tailscale einrichten](tailscale.md). Halte den Schlüssel (`tskey-auth-…`) bereit.

## Raspberry Pi oder alter PC (mit Skript)

### Raspberry Pi vorbereiten

Geeignet sind ein Raspberry Pi 4 oder 5 und eine gute microSD-Karte oder SSD.

1. Auf dem PC den **Raspberry Pi Imager** installieren (raspberrypi.com/software).
2. Gerät wählen, Betriebssystem: **Raspberry Pi OS Lite (64-bit)**, Ziel: die SD-Karte.
3. Bei „Einstellungen bearbeiten“ Folgendes eintragen und dann schreiben:
   - Benutzername und Passwort
   - WLAN (oder später ein Netzwerkkabel)
   - unter „Dienste“: **SSH aktivieren**
4. Karte in den Pi, einschalten, zwei Minuten warten.

### Alter PC vorbereiten

1. **Ubuntu Server 24.04** oder **Debian 12** installieren, jeweils 64 Bit.
2. Bei der Installation „OpenSSH Server“ ankreuzen.
3. Im BIOS „nach Stromausfall einschalten“ aktivieren, wenn es das gibt.

### Anmelden und installieren

Vom PC aus in PowerShell (Windows) bzw. Terminal (macOS) anmelden. Statt `pi` deinen Benutzernamen nehmen,
statt `raspberrypi.local` den Gerätenamen oder die IP-Adresse aus deinem Router:

```
ssh pi@raspberrypi.local
```

Dann diesen einen Befehl:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

- Das Skript fragt nach deinem **Tailscale-Schlüssel**: einfügen (bleibt unsichtbar) und Enter.
- Am Ende steht, wie du den **Zugangscode** für die Apps anzeigst, und die **Discord-Rücksprungadresse**.

Weiter mit [Discord-App anlegen](discord-app.md). Den Zugangscode zeigst du so an und schickst ihn deinen
Mitspielern privat:

```
sudo cat /var/lib/poecrew/app-access.txt
```

> **Läuft auf dem Gerät schon Tailscale?** Das stört nicht. Crew bringt sein eigenes Tailscale mit und ändert
> am vorhandenen nichts.

Wer statt des privaten Netzes eine öffentliche Adresse will (Beitritt ohne Zugangscode, Zuschauer-Links auch
auf Geräten ohne Crew-App): Installation mit `--funnel`,
siehe [Hetzner → Andere Varianten](hetzner.md#andere-varianten).

## NAS mit Docker

Das geht auf Synology (Container Manager), Unraid, QNAP und jedem Rechner mit Docker Compose.

1. [Tailscale einrichten](tailscale.md) und den Schlüssel kopieren.
2. Auf dem NAS einen Ordner `poecrew` anlegen. Aus dem Projekt (github.com/nixny/poe-crew, Ordner `docker`)
   hineinkopieren:
   - `compose.tailnet.yaml`
   - `.env.tailnet.example`, umbenannt in `.env`
3. `.env` öffnen und die Discord-Werte eintragen, siehe [Discord-App](discord-app.md).
4. Einen Unterordner `secrets` anlegen. Darin zwei Dateien mit je einer Zeile:
   - `tailnet_key` mit dem Tailscale-Schlüssel
   - `discord_secret` mit dem Discord-Client-Secret

   Auf der Kommandozeile danach: `chmod 700 secrets && chmod 644 secrets/*`. Der Server im Container muss die Dateien
   lesen können, der Ordner selbst bleibt privat.
5. Starten:
   - **Synology:** Container Manager → Projekt → Erstellen → Ordner wählen, als Datei `compose.tailnet.yaml` angeben.
   - **Sonst:** im Ordner `docker compose -f compose.tailnet.yaml up -d` ausführen.
6. Zugangscode für die Apps holen und deinen Mitspielern privat schicken. Danach die Kopie löschen:

   ```
   docker compose -f compose.tailnet.yaml cp poecrew:/data/app-access.txt ./app-access.txt
   ```

Öffentliche Adresse statt privatem Netz: `compose.funnel.yaml` mit `serve.json` und `.env.funnel.example`.
Die Schritte stehen oben in der Datei.

## Und Windows als Server?

Geht über Docker Desktop mit derselben `compose.tailnet.yaml`, oder indem du die Crew-App mit `--server` startest
(dieselben `POECREW_…`-Einstellungen als Umgebungsvariablen). Wir empfehlen es aber nicht:
Der PC muss dauernd laufen, und Windows-Updates starten ihn neu.
