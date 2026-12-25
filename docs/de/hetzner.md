# Server bei Hetzner mieten und einrichten

Dauer: etwa 20 Minuten. Du brauchst einen Computer mit Windows, macOS oder Linux.
Vorher erledigt: [Tailscale einrichten](tailscale.md). Halte den Schlüssel (`tskey-auth-…`) bereit.

## 1. Hetzner-Konto anlegen

1. Auf **hetzner.com/cloud** ein Konto anlegen. Hetzner prüft neue Konten, das kann kurz dauern.
2. In der **Cloud Console** auf **„Neues Projekt“** klicken, Name z. B. `poe-crew`.

## 2. SSH-Schlüssel erzeugen (einmalig)

Mit dem Schlüssel meldest du dich später sicher am Server an, ohne Passwort.

- **Windows:** Startmenü → „PowerShell“ öffnen.
- **macOS:** Programme → Dienstprogramme → „Terminal“.

Dann eingeben und alle Fragen mit Enter bestätigen:

```
ssh-keygen -t ed25519
```

Den öffentlichen Teil anzeigen und kopieren:

```
type $env:USERPROFILE\.ssh\id_ed25519.pub      # Windows
cat ~/.ssh/id_ed25519.pub                      # macOS / Linux
```

## 3. Server erstellen

Im Projekt auf **„Server hinzufügen“**:

| Feld | Auswahl |
|---|---|
| Standort | Nürnberg oder Falkenstein (Deutschland) |
| Image | **Ubuntu 24.04** |
| Typ | der kleinste: „Shared vCPU“, z. B. **CAX11** (Arm) oder **CX22** (x86). Beides reicht für eine Crew. |
| Netzwerk | IPv4 und IPv6 an lassen |
| SSH-Keys | **„SSH-Key hinzufügen“** → den kopierten Text einfügen |
| Firewalls | „Firewall erstellen“ → nur **eingehend SSH (Port 22)** erlauben. Mehr braucht es nicht, Tailscale kommt ohne offene Ports aus. |
| Backups | optional (kostet 20 % extra). Unsere eigene Sicherung steht unter [Betrieb](betrieb.md#sicherung). |
| Name | `poecrew` |

**„Kostenpflichtig erstellen“**. Nach einer Minute siehst du die **IPv4-Adresse** des Servers, z. B. `203.0.113.10`.

## 4. Am Server anmelden

In PowerShell bzw. Terminal (Adresse ersetzen):

```
ssh root@203.0.113.10
```

Die Frage „Are you sure you want to continue connecting?“ mit `yes` beantworten.

## 5. Crew installieren

Diesen einen Befehl einfügen:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

Das Skript fragt nach deinem **Tailscale-Schlüssel**. Einfügen (Rechtsklick bzw. Strg+Umschalt+V) und Enter drücken.
Der Schlüssel bleibt beim Einfügen unsichtbar, das ist richtig so.

Am Ende zeigt das Skript:
- wie du den **Zugangscode** für die Apps anzeigst,
- die **Discord-Rücksprungadresse** `http://127.0.0.1:47822/auth/callback`.

## 6. Discord-App verbinden

Weiter mit [Discord-App anlegen](discord-app.md). Danach ist dein Server fertig.

## 7. Deiner Crew Bescheid geben

Den Zugangscode anzeigen:

```
sudo cat /var/lib/poecrew/app-access.txt
```

Ihn kopieren und deinen Mitspielern **privat** schicken, z. B. per Discord-Direktnachricht. Er enthält deinen
Tailscale-Schlüssel. Deine Mitspieler installieren die Crew-App und fügen beim ersten Start den Zugangscode ein.

---

## Andere Varianten

**Öffentliche Adresse über Tailscale Funnel.** Der Server bekommt die Adresse `https://poecrew.<dein-tailnet>.ts.net`.
Deine Mitspieler verbinden ihre App damit ohne Zugangscode. Zuschauer-Links funktionieren auch auf Geräten
ohne Crew-App. OBS auf demselben PC wie die App braucht das nicht. Das Dashboard öffnet weiterhin die App. Dafür ist der Server aus dem Internet erreichbar.
Installieren mit:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash -s -- --funnel
```

Dabei erscheint ein Tailscale-Link zum Anmelden und beim ersten Mal ein Link „Funnel aktivieren“. Beide öffnen und
bestätigen. Am Ende zeigt das Skript deine Adresse. Deine Mitspieler tragen in der App die Adresse statt eines
Zugangscodes ein.

**Mit eigener Domain** (für Fortgeschrittene): Die Domain per DNS auf die Server-Adresse zeigen lassen,
in der Hetzner-Firewall Port 80 und 443 öffnen und dann so installieren:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash -s -- --domain crew.example.org
```
