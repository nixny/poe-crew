# Eigenen Crew-Server betreiben (Crew – für Path of Exile 2)

> **Du willst nur mitspielen?** Dann brauchst du nur die App: [Crew installieren](installieren.md). Auch eine Crew kommt
> ohne Server aus.

Crew braucht einen kleinen Server, mit dem sich die Apps deiner Crew verbinden. Den betreibst du selbst.
Eine Person aus der Crew reicht, alle anderen installieren nur die App.

**Du brauchst keine Domain, musst am Router nichts freigeben und kein HTTPS einrichten.** Der Server kommt in ein
**privates Tailscale-Netz nur für deine Crew** und hat keine öffentliche Adresse. Dafür brauchst nur du ein kostenloses
Tailscale-Konto. Deine Mitspieler fügen in der App einen Zugangscode ein, mehr nicht.

## Welcher Weg passt zu dir?

| Du hast … | Weg | Kosten | Anleitung |
|---|---|---|---|
| nichts Passendes zu Hause, willst es einfach | Mietserver bei Hetzner | ab etwa 4–5 € im Monat | [Hetzner](hetzner.md) |
| einen Raspberry Pi (4 oder 5) oder einen alten PC, der durchläuft | Gerät zu Hause mit Skript | Strom | [Zu Hause](zuhause.md) |
| ein NAS mit Docker (Synology, Unraid, QNAP …) | Gerät zu Hause mit Docker | Strom | [Zu Hause](zuhause.md#nas-mit-docker) |

Vorher für alle: [Tailscale einrichten](tailscale.md) (Konto, Regeln, Schlüssel).
Danach für alle: [Discord-App anlegen](discord-app.md), damit sich deine Crew mit Discord anmelden kann.

**Dashboard im Browser oder auf dem Handy?** Das Dashboard öffnet immer die Crew-App auf dem PC, bei jeder Variante.
Nur die App spricht mit dem Server. Die Variante **Funnel** (öffentliche Adresse, siehe
[Hetzner](hetzner.md#andere-varianten)) brauchst du nur, wenn deine Mitspieler ohne Zugangscode beitreten sollen
oder Zuschauer-Links auf anderen Geräten funktionieren sollen. OBS auf demselben PC wie die App geht bei jeder Variante.

Und einmal lesen: [Pflichten als Betreiber](pflichten.md) · [Datenschutzerklärung](datenschutz.md) · [Betrieb: Updates, Sicherung, Entfernen](betrieb.md)

## Was der Server braucht

- Linux mit 64 Bit (Debian, Ubuntu oder Raspberry Pi OS) oder Docker
- etwa 100 MB Arbeitsspeicher und bis zu 500 MB Festplatte für eine Crew
- Er muss laufen, solange ihr spielt. Am besten läuft er immer.

## Hilfe

Wenn etwas nicht klappt, schau zuerst unter [Betrieb → Probleme](betrieb.md#probleme). Fragen an den Entwickler: Discord-Server [nixnyApps](https://discord.gg/PHszYkgMQy).
Fragen stellst du auf GitHub unter „Issues“ (github.com/nixny/poe-crew).

*Crew ist ein Fanprojekt für Path of Exile 2. Nicht offiziell, nicht mit Grinding Gear Games verbunden.*
