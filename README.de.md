<p align="center"><img src="docs/img/crew-kopf.png" alt="Crew – für Path of Exile 2" width="720"></p>

<p align="center"><a href="README.md">English</a> · <b>Deutsch</b></p>

<!-- Die Download-Links und die Zeile darunter nennen die Version (auf dieser Seite danach suchen): bei jeder Veröffentlichung alle ändern. -->
<h2 align="center">
  <a href="https://github.com/nixny/poe-crew/releases/download/v2.0.0-test.6/poecrew-app-windows-amd64.exe">⬇ Download für Windows</a>
  &nbsp;·&nbsp;
  <a href="https://github.com/nixny/poe-crew/releases/download/v2.0.0-test.6/poecrew-app-mac.dmg">⬇ Download für Mac</a>
</h2>
<p align="center">Version 2.0.0-test.6 · <a href="docs/de/installieren.md">Hilfe beim Installieren</a> · <a href="https://github.com/nixny/poe-crew/releases">Alle Dateien und ältere Versionen</a></p>

# Crew – für Path of Exile 2

Ein Begleiter für Freunde, die zusammen Path of Exile 2 spielen: Stirbt einer von euch, steigt auf, schafft einen Akt
oder eine Map, sehen es alle als Karte in einem Overlay über dem Spiel und hören es. Ein Dashboard hält die Zahlen
fest: Kampagne, Endgame, Kurioses, Kronen, Titel.

**Inoffizielles Fanprojekt, nicht mit Grinding Gear Games verbunden und nicht von ihnen unterstützt.** Lizenz:
AGPL-3.0, siehe [`LICENSE`](LICENSE). Die App gibt es auf Deutsch und Englisch.

<p align="center"><a href="https://youtu.be/ClTa8K4Riq4"><img src="docs/img/crew-trailer.jpg" alt="Trailer auf YouTube ansehen" width="640"></a></p>
<p align="center"><a href="https://youtu.be/ClTa8K4Riq4">Trailer auf YouTube ansehen</a></p>

## Herunterladen

Klick auf die Datei für deinen Computer, sie lädt sofort. Alle Dateien jeder Version liegen auf der Seite
**[Releases](https://github.com/nixny/poe-crew/releases)**.

| Für | Download | Hilfe |
|---|---|---|
| **Windows 10 / 11** | [`poecrew-app-windows-amd64.exe`](https://github.com/nixny/poe-crew/releases/download/v2.0.0-test.6/poecrew-app-windows-amd64.exe) | [Unter Windows installieren](docs/de/installieren.md#windows) |
| **macOS 13 oder neuer**, Apple-Chip (M1 oder neuer) | [`poecrew-app-mac.dmg`](https://github.com/nixny/poe-crew/releases/download/v2.0.0-test.6/poecrew-app-mac.dmg) | [Auf dem Mac installieren](docs/de/installieren.md#mac) |
| **Eigener Crew-Server** (Linux, Raspberry Pi, NAS) | ein Befehl, siehe unten | [Server-Anleitungen](docs/de/README.md) |

Die meisten Crews brauchen **nur die App**. Ein Server ist möglich, aber nicht nötig.

### Windows in fünf Schritten

1. Lade `poecrew-app-windows-amd64.exe` über den Link oben auf dieser Seite und leg die Datei in einen Ordner, in dem sie bleiben
   kann, zum Beispiel `C:\Spiele\Crew`. Lass sie nicht in „Downloads“.
2. Doppelklick. Meldet Windows „Der Computer wurde durch Windows geschützt“, wähl **Weitere Informationen** und dann
   **Trotzdem ausführen**. Die App ist nicht mit einem gekauften Zertifikat signiert, deshalb kann die Meldung einmal
   kommen.
3. Ein Assistent führt durch den Rest: Sprache, wie ihr spielt (Crew, Server, allein), deine Charaktere, ein Test des
   Overlays. Er beginnt auf Englisch, auf der ersten Seite wählst du „Deutsch“.
4. Stell Path of Exile 2 auf **Fenster-Vollbild**, sonst kann das Overlay nicht über dem Spiel liegen.
5. Spielen. Die App sitzt unten rechts im Infobereich und ruht, solange das Spiel nicht läuft.

Tasten im Spiel: `Shift+F8` Overlay aus und an, `Shift+F9` Ton aus und an, `Shift+F10` Menü (Lautstärke, Größe, Ecke,
Dashboard öffnen). Alle drei lassen sich in der App ändern.

Etwas klappt nicht? Die [Installationshilfe](docs/de/installieren.md) beantwortet die häufigen Fragen: Spiel-Log nicht
gefunden, kein Ton, kein Overlay, die Frage der Firewall.

### Mac

Lade `poecrew-app-mac.dmg`, öffne die Datei und zieh **Crew** auf „Programme“. Startest du die App von woanders,
bietet ihre Übersicht „Jetzt verschieben“ an. Der erste Start braucht einen
Schritt mehr, weil die App nicht von Apple beglaubigt ist: [Auf dem Mac installieren](docs/de/installieren.md#mac).

### Eigener Crew-Server

Nur, wenn eure Crew einen will. Unter Debian, Ubuntu oder Raspberry Pi OS:

```sh
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash -s -- --version v2.0.0-test.4
```

Solange es nur Testversionen gibt, nennt der Befehl die Version; die neueste steht auf der Seite
[Releases](https://github.com/nixny/poe-crew/releases). Der Server kommt in ein privates Tailscale-Netz nur für eure Crew und hat keine öffentliche Adresse. Welcher Weg passt
(Mietserver, Gerät zu Hause, NAS mit Docker) und was davor und danach kommt: [`docs/de`](docs/de/README.md).

### Updates

Die App aktualisiert sich selbst. Sie installiert ein Update erst, nachdem sie seine Signatur geprüft hat, und geht
zur Version davor zurück, wenn die neue nicht startet.

## Was die App kann

- **Overlay**: Karten für Tode, Todesserien, Level-ups, Akte, Maps ohne Tod, Bestzeiten und Titel. Mit den eigenen
  Tönen der App oder mit Sounds, Songs und GIFs, die eure Crew selbst hinzufügt. Die App bringt davon nichts mit.
- **Dashboard**: Kampagne und Endgame je Spieler (Zeiten, Tode, Maps pro Stunde, der Verlauf der Maps), was nebenbei
  passiert ist, Kronen für die Besten, über hundert Titel zum Sammeln, ein Profil je Spieler.
- **Für Streams**: eine OBS-Seite nur zum Ansehen und ein Zuschauer-Link.
- **Deutsch und Englisch**, weitere Sprachen durch eine weitere Sprachdatei.

## Drei Wege zu spielen

| Weg | Was ihr braucht |
|---|---|
| **Crew ohne Server** | Nur die App. Jede App hält eine Kopie der Crew, die Apps gleichen sich direkt ab. Einer erstellt die Crew und gibt einen Einladungscode weiter. Die Verbindung läuft über ein privates Tailscale-Netz, das in der App eingebaut ist (ein kostenloses Tailscale-Konto, das des Erstellers), oder als langsamere Notlösung über einen Webhook in einem Discord-Kanal. |
| **Eigener Crew-Server** | Einer von euch betreibt einen kleinen Server (gemietet, Raspberry Pi, NAS). Anleitungen: [`docs/de`](docs/de/README.md). |
| **Allein** | Nur die App. Sie betreibt einen privaten Server auf deinem eigenen Computer. |

## Woher die Daten kommen

Crew liest die Log-Datei des Spiels (`Client.txt`) und sonst nichts. Die App liest nicht den Speicher des Spiels,
verändert das Spiel nicht und schickt nichts an jemand anderen als deine Crew. Solange das Spiel nicht läuft, ruht
die App: keine Verbindung, kein Overlay-Fenster.

## Wer dahintersteht und wie viel Arbeit es war

Crew ist ein Projekt von nixny: Ideen, Struktur und Planung, UX-Design, Tests, die Entscheidungen sowie Idee und Regie
des Trailers. Den Code hat Claude geschrieben, die KI von Anthropic. Daraus machen wir kein Geheimnis, deshalb stehen
die Zahlen hier; in der App siehst du sie mit einem Klick auf das Logo.

<p align="center"><img src="docs/img/crew-zahlen.de.png" alt="Crew in Zahlen, Stand 24. Dezember 2026: ca. 68 Stunden Arbeit an 13 Tagen, ca. 265 neue Wünsche, ca. 470 Entscheidungen und ca. 520 Korrekturen, 1.501 Prompts mit 30.524 Wörtern, 200 Bilder. Stunden, Wünsche, Entscheidungen und Korrekturen sind geschätzt." width="760"></p>

## Fragen, Probleme, Sicherheit

- Hilfe beim Installieren: [`docs/de/installieren.md`](docs/de/installieren.md).
- Etwas klappt nicht: In der App gibt es „Bug melden“; oder eröffne hier ein Issue.
- Mit dem Entwickler reden: Discord-Server [nixnyApps](https://discord.gg/PHszYkgMQy).
- Ein Sicherheitsproblem: siehe [`SECURITY.md`](SECURITY.md).
- Schriften, Zeichen und Bibliotheken: siehe [`CREDITS.md`](CREDITS.md).

Wie die App gebaut ist und wie man mitentwickelt, steht auf der [englischen Seite](README.md#how-it-is-built).
