# Discord-App anlegen

Deine Crew meldet sich mit Discord an. Dafür braucht dein Server eine eigene, kostenlose „Discord-Anwendung“.
Sie liest nur die Discord-ID, den Namen und das Profilbild, keine E-Mail-Adresse und keine Nachrichten.

## 1. Anwendung erstellen

1. **discord.com/developers/applications** öffnen und mit deinem Discord-Konto anmelden.
2. **„New Application“** → Name `Crew` (oder der Name deiner Crew) → Bedingungen bestätigen → **Create**.
3. Links auf **OAuth2**.
4. **Client ID** kopieren und kurz aufheben.
5. Bei **Client Secret** auf **„Reset Secret“** → kopieren. Das Secret wird nur einmal angezeigt.
   Es ist wie ein Passwort: nie weitergeben, nie in einen Chat.
6. Unter **Redirects** → **„Add Redirect“** → die **Discord-Rücksprungadresse** vom Installationsskript eintragen
   → **Save Changes**. Sie lautet:
   - im privaten Tailscale-Netz (Standard): `http://127.0.0.1:47822/auth/callback`
   - mit Funnel oder eigener Domain: `https://<deine-adresse>/auth/callback`

## 2. In den Server eintragen

**Skript-Installation** (Hetzner, Pi, PC). Am Server angemeldet, zuerst die Einstellungen öffnen:

```
sudo nano /etc/poecrew/poecrew.env
```

Bei `POECREW_DISCORD_ID=` deine Client ID eintragen, dann mit Strg+O, Enter und Strg+X speichern.

Danach das Secret ablegen. Nur das Secret einfügen, dann speichern wie oben:

```
sudo nano /etc/poecrew/discord_secret
```

Zum Schluss den Server neu starten:

```
sudo systemctl restart poecrew
```

**Docker:**
- Die Client ID kommt in die `.env`.
- Das Secret kommt in `secrets/discord_secret`.
- Danach im Ordner `docker compose -f compose.tailnet.yaml up -d` ausführen (bzw. deine Compose-Datei).

## 3. Dich zum Betreiber machen

Dein Server ist geschlossen: Nur Betreiber können eine Crew erstellen, alle anderen treten mit dem Einladungscode
deiner Crew bei. Damit du Betreiber wirst:

1. Die Crew-App öffnen und den Zugangscode einfügen (mit Funnel oder Domain: in der App deine Adresse eintragen)
   → **„Mit Discord anmelden“** → bestätigen.
2. Im nächsten Schritt **„Deine Crew“** unten auf **„Du betreibst diesen Server?“** klicken. Dort steht **„Deine
   Discord-ID“**. Die Zahl kopieren. Nur du siehst sie.
3. In `/etc/poecrew/poecrew.env` (Docker: in der `.env`) bei `POECREW_OPERATORS=` einfügen und speichern.
4. Server neu starten: `sudo systemctl restart poecrew` (Docker: `docker compose -f compose.tailnet.yaml up -d`).

Mehrere Betreiber trennst du mit Komma. Solange `POECREW_OPERATORS` leer ist, kann niemand eine Crew erstellen.

## 4. Crew erstellen

Seite neu laden → **Crew erstellen**. Deine Freunde bekommen von dir den **Zugangscode** für die App und den
**Einladungscode** der Crew, beides nur privat, zum Beispiel per Discord-Direktnachricht.

Soll auf deinem Server jeder eine eigene Crew erstellen dürfen, setzt du `POECREW_CREW_CREATE=anyone`.
Das ist ein offener Server: Überleg dir das gut und lies vorher [Pflichten als Betreiber](pflichten.md).
