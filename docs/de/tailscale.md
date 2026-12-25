# Tailscale einrichten (einmalig, etwa 10 Minuten)

Dein Server kommt in ein **privates Netz nur für deine Crew**. Das baut Tailscale auf, ein kostenloser Dienst.
Der Server hat dann **keine öffentliche Adresse**: Niemand im Internet kann ihn finden oder anklopfen.
Deine Mitspieler brauchen kein Tailscale-Konto und müssen nichts installieren. Die Crew-App hat Tailscale schon eingebaut.

Nur du als Betreiber legst einmal ein Konto an und erzeugst einen Schlüssel.

## 1. Konto anlegen

1. **login.tailscale.com** öffnen und mit Google, Microsoft oder GitHub anmelden. Der kostenlose Tarif reicht.
2. Nutzt du Tailscale schon für andere Dinge, leg für die Crew **ein eigenes Konto** an, z. B. mit einem anderen
   Google-Konto. So bleibt deine Crew von deinen anderen Geräten getrennt.
3. Fragt Tailscale nach einem ersten Gerät, kannst du das überspringen.

## 2. Zugriffsregeln festlegen

Die Regeln bestimmen: Geräte deiner Crew erreichen den Server und einander, aber nur auf den Ports von Crew.

1. In der Tailscale-Konsole oben auf **Access controls**.
2. Rechts auf **JSON editor** umschalten, wenn nicht schon offen.
3. Den gesamten Inhalt löschen und durch das hier ersetzen:

```json
{
  "tagOwners": {
    "tag:poecrew": ["autogroup:admin"]
  },
  "acls": [
    { "action": "accept", "src": ["tag:poecrew"], "dst": ["tag:poecrew:80,47821"] }
  ]
}
```

4. **Save** klicken.

> Nur in einem Konto **nur für die Crew** den ganzen Inhalt ersetzen. In einem Konto, das du schon nutzt,
> würdest du damit deine bisherigen Regeln löschen.

## 3. Schlüssel erzeugen

1. Oben auf **Settings**, links auf **Keys**.
2. Bei „Auth keys“ auf **Generate auth key**.
3. So einstellen:

| Feld | Einstellung |
|---|---|
| Description | `poecrew` |
| Reusable | **an**: Mit demselben Schlüssel treten auch die Apps deiner Mitspieler bei |
| Expiration | **90 days** (mehr geht nicht) |
| Ephemeral | **aus** (die App trennt sich, wenn niemand spielt; ein „ephemeral“ Gerät löscht Tailscale dann) |
| Tags | **an**, `tag:poecrew` auswählen |

4. **Generate key** → der Schlüssel beginnt mit `tskey-auth-`. **Kopieren.** Er wird nur einmal angezeigt.

Der Schlüssel ist wie ein Passwort für dein Crew-Netz: nie öffentlich posten, nie in einen Chat mit Fremden.

> **OAuth-Client (`tskey-client-…`)?** Den kann die App nutzen, wenn ihr eine Crew **ohne Server** spielt.
> Für den Server brauchst du den Auth-Key von oben (`tskey-auth-…`).

## 4. Wie es weitergeht

- **Installation mit Skript:** Das Skript fragt nach dem Schlüssel. Einfügen (er bleibt unsichtbar) und Enter.
- **Docker:** Den Schlüssel als einzige Zeile in die Datei `secrets/tailnet_key` schreiben.

Danach schreibt der Server einen **Zugangscode** für die Apps. Den gibst du deinen Mitspielern, zum Beispiel per
privater Discord-Nachricht. Sie fügen ihn in der App ein, fertig.

## Nach 90 Tagen

Der Schlüssel läuft ab. **Alles, was schon verbunden ist, läuft weiter.** Nur neue Mitspieler kommen mit dem alten
Zugangscode nicht mehr hinein. Dann:

1. Wie in Schritt 3 einen neuen Schlüssel erzeugen.
2. Am Server: `sudo nano /etc/poecrew/tailnet_key` → alten Schlüssel durch den neuen ersetzen und speichern.
   (Docker: `secrets/tailnet_key` ersetzen.)
3. `sudo systemctl restart poecrew` (Docker: `docker compose -f compose.tailnet.yaml up -d`).
4. Den neuen Zugangscode an **neue** Mitspieler geben: `sudo cat /var/lib/poecrew/app-access.txt`.
   Wer schon verbunden ist, braucht ihn nicht. Fügt er ihn trotzdem ein, meldet sich seine App einfach neu an,
   und in der Tailscale-Konsole bleibt ein altes Gerät übrig, das du unter **Machines** entfernen kannst.

## Wenn jemand aufhört

Wer die App deinstalliert, meldet sein Gerät damit im Crew-Netz ab, es kommt nicht mehr hinein. In deiner Tailscale-Konsole
bleibt es unter **Machines** als abgelaufen stehen, bis du es dort entfernst. War der Computer beim Deinstallieren ohne
Internet, ist das Gerät noch angemeldet: Dann entfernst du es ebenfalls dort.

## Wenn der Zugangscode in falsche Hände gerät

1. In der Tailscale-Konsole unter **Settings → Keys** den Schlüssel **widerrufen** (Revoke).
2. Unter **Machines** fremde Geräte entfernen.
3. Neuen Schlüssel erzeugen und eintragen wie oben unter „Nach 90 Tagen“.

Ins Dashboard kommt ein Fremder trotzdem nicht so leicht: Er müsste sich zusätzlich mit Discord anmelden und den
Einladungscode deiner Crew kennen.
