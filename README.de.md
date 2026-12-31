<p align="center"><img src="docs/img/crew-kopf.png" alt="Crew – für Path of Exile 2" width="720"></p>

<p align="center"><a href="README.md">English</a> · <b>Deutsch</b></p>

<p align="center"><b>Overlay und Dashboard für Freunde, die zusammen Path of Exile 2 spielen.</b></p>

<!-- Die zwei Download-Links und die Zeile darunter nennen die Version (auf dieser Seite danach suchen): bei jeder Veröffentlichung alle ändern. -->
<p align="center">
  <a href="https://github.com/nixny/poe-crew/releases/download/v2.1.1/poecrew-app-windows-amd64.exe"><img src="docs/img/dl-windows.de.png" alt="Download für Windows 10 und 11" width="350"></a>
  <a href="https://github.com/nixny/poe-crew/releases/download/v2.1.1/poecrew-app-mac.dmg"><img src="docs/img/dl-mac.de.png" alt="Download für Mac: ab macOS 13, Apple-Chip" width="350"></a>
</p>
<p align="center">Version 2.1.1 · <a href="#installieren">So installierst du Crew</a> · <a href="https://github.com/nixny/poe-crew/releases">Alle Dateien und ältere Versionen</a></p>

<p align="center"><a href="https://youtu.be/ClTa8K4Riq4"><img src="docs/img/crew-trailer.jpg" alt="Trailer auf YouTube ansehen" width="640"></a></p>

Stirbt einer von euch, steigt auf, schafft einen Akt oder eine Map, sehen es alle als Karte über dem Spiel und hören
es. Ein Dashboard hält die Zahlen fest: Kampagne, Endgame, Kurioses, Kronen, Titel. Die App gibt es auf Deutsch und
Englisch.

**Inoffizielles Fanprojekt, nicht mit Grinding Gear Games verbunden und nicht von ihnen unterstützt.**

## Installieren

Jeder von euch installiert nur die App. Einen Server braucht ihr nicht.

### Windows

1. **Laden:** Klick oben auf „Download für Windows“. Hält der Browser den Download an, weil die Datei selten geladen
   wird, behalte sie trotzdem ([Schritt für Schritt](docs/de/installieren.md#windows)).
2. **Starten:** Doppelklick. Meldet Windows „Der Computer wurde durch Windows geschützt“, wähl **Weitere Informationen**
   und dann **Trotzdem ausführen** (auf Englisch **More info** und **Run anyway**). Die App ist nicht mit einem gekauften
   Zertifikat signiert, deshalb kann die Meldung einmal kommen. Crew installiert sich dabei selbst und steht danach im
   Startmenü. Die geladene Datei kannst du löschen.
3. **Einrichten:** Ein Assistent führt durch den Rest. Er beginnt auf Englisch, auf der ersten Seite wählst du „Deutsch“.
4. **Spielen:** Stell Path of Exile 2 auf **Fenster-Vollbild**, sonst kann das Overlay nicht über dem Spiel liegen. Die
   App sitzt unten rechts im Infobereich und ruht, solange das Spiel nicht läuft.

Tasten im Spiel: `Shift+F8` Overlay, `Shift+F9` Ton, `Shift+F10` Menü, `Shift+F6` dein Build.
Kopierst du einen Gegenstand mit `Strg+C`, geht im Overlay die Wertkarte auf: Wert, Eigenschaften und der Weg weiter, zum Crafting oder zur Handelsseite. Crafting lässt sich ins Overlay anpinnen. Alle Tasten lassen sich in der App ändern.

### Mac

1. **Laden:** Klick oben auf „Download für Mac“, öffne die Datei und zieh **Crew** auf „Programme“.
2. **Starten:** Doppelklick auf Crew in „Programme“. Beim ersten Mal blockiert macOS die App, weil Apple sie nicht
   geprüft hat. Klick auf **Fertig**, nicht auf „In den Papierkorb legen“. Erst danach gibt es unter
   **Systemeinstellungen → Datenschutz & Sicherheit** ganz unten den Knopf **Dennoch öffnen**. Klick darauf, bei der
   Nachfrage noch einmal auf **Dennoch öffnen** (je nach Version **Öffnen**), und gib dein Passwort ein
   ([Schritt für Schritt](docs/de/installieren.md#mac)). Auf einem englischen Mac heißt das **Done**,
   **System Settings → Privacy & Security** und **Open Anyway**.
3. **Einrichten und spielen:** Ein Assistent führt durch den Rest. Danach findest du Crew oben in der Menüleiste.

### Es klappt etwas nicht?

Die [Installationshilfe](docs/de/installieren.md) beantwortet die häufigen Fragen: Spiel-Log nicht gefunden, kein Ton,
kein Overlay, die Frage der Firewall.

Updates holt sich die App selbst. Sie installiert ein Update erst, nachdem sie seine Signatur geprüft hat, und geht zur
Version davor zurück, wenn die neue nicht startet.

## Was die App kann

- **Overlay**: Karten für Tode, Todesserien, Level-ups, Akte, Maps ohne Tod, Bestzeiten und Titel. Die App bringt
  ein Starterpaket mit freien Tönen, Songs und GIFs mit; eure Crew nimmt daraus, was sie will, und fügt Eigenes hinzu.
- **Dashboard**: Kampagne und Endgame je Spieler (Zeiten, Tode, Maps pro Stunde, der Verlauf der Maps), was nebenbei
  passiert ist, Kronen für die Besten, über hundert Titel zum Sammeln, ein Profil je Spieler.
- **Werkzeuge**: dein Build über dem Spiel (Ausrüstung, Fertigkeiten, Passivbaum), Preise der
  Währungsbörse, was ein kopierter Gegenstand wert ist, und auf Wunsch dein Status in Discord.
- **Was vor der App war**: Sie liest den Log des Spiels ab dem Tag der Einrichtung mit und einmal von vorn für die
  Tode und Level eurer Charaktere („Log neu einlesen“ in den Einstellungen). Der Log kennt nur, was noch in der Datei
  steht: Nach einer Neuinstallation, an einem anderen PC oder wenn die Datei gelöscht wurde, fehlt der Rest. Dann
  liefert `/deaths` im Chat des Spiels die sichere Zahl, und die Spielzeit kommt immer nur über `/played`.
- **Für Streams**: eine OBS-Seite nur zum Ansehen und ein Zuschauer-Link.
- **Deutsch und Englisch**, weitere Sprachen durch eine weitere Sprachdatei.

## Drei Wege zu spielen

- **Crew ohne Server**, der einfachste Weg: Einer erstellt die Crew und gibt einen Einladungscode weiter. Die Apps
  gleichen sich direkt ab, jede hält eine Kopie. Die Verbindung läuft über ein privates Tailscale-Netz, das in der App
  eingebaut ist (ein kostenloses Tailscale-Konto, das des Erstellers), oder als langsamere Notlösung über einen Webhook
  in einem Discord-Kanal.
- **Eigener Crew-Server:** Einer von euch betreibt einen kleinen Server, siehe [unten](#eigener-crew-server).
- **Allein:** Die App betreibt einen privaten Server auf deinem eigenen Computer.

## Eigener Crew-Server

Nur, wenn eure Crew einen will. Unter Debian, Ubuntu oder Raspberry Pi OS:

```sh
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

Der Server kommt in ein privates Tailscale-Netz nur für eure
Crew und hat keine öffentliche Adresse. Welcher Weg passt (Mietserver, Gerät zu Hause, NAS mit Docker) und was davor und
danach kommt: [`docs/de`](docs/de/README.md).

## Woher die Daten kommen

Crew liest die Log-Datei des Spiels (`Client.txt`). Die App liest nicht den Speicher des Spiels, verändert das Spiel
nicht und schickt deine Spieldaten nur an deine Crew.

Die Werkzeuge tun etwas mehr, und nur, wenn du sie benutzt: Sie lesen einen Gegenstand aus der Zwischenablage,
wenn du im Spiel einen kopierst (abschaltbar) oder die Taste drückst, und deine Build-Dateien. Preise kommen von
Grinding Gear Games und poe2scout.com, Bilder von GitHub. Der Discord-Status ist aus, bis du ihn einschaltest; dann zeigt er Klasse, Level,
Gebiet und Spielzeit.

Liegen in den Pools deiner Crew GIFs von Giphy, lädt jede App diese Bilder direkt dort. Giphy sieht dabei, wie jede
Webseite, die IP-Adresse. Solange das Spiel nicht läuft, ruht die App: keine Verbindung, kein Overlay-Fenster.

## Wer dahintersteht und wie viel Arbeit es war

Crew ist ein Projekt von nixny: Ideen, Struktur und Planung, UX-Design, Tests, die Entscheidungen sowie Idee und Regie
des Trailers. Dahinter stehen eine Ausbildung in IT, noch vor der KI-Zeit, und eine in Design. Den Code hat Claude
geschrieben, die KI von Anthropic: Neben dem Hauptberuf wäre so ein Projekt sonst zeitlich nicht machbar. Daraus machen
wir kein Geheimnis, deshalb stehen die Zahlen hier; in der App siehst du sie mit einem Klick auf das Logo.

<p align="center"><img src="docs/img/crew-zahlen.de.png" alt="Crew in Zahlen, Stand 29. Dezember 2026: ca. 87 Stunden Arbeit an 18 Tagen, ca. 335 neue Wünsche, ca. 630 Entscheidungen und ca. 625 Korrekturen, 1.889 Prompts mit 36.559 Wörtern, 258 Bilder. Stunden, Wünsche, Entscheidungen und Korrekturen sind geschätzt." width="760"></p>

## Fragen, Probleme, Sicherheit

- Hilfe beim Installieren: [`docs/de/installieren.md`](docs/de/installieren.md).
- Etwas klappt nicht: In der App gibt es „Bug melden“; oder eröffne hier ein Issue.
- Mit dem Entwickler reden: Discord-Server [nixnyApps](https://discord.gg/PHszYkgMQy).
- Ein Sicherheitsproblem: siehe [`SECURITY.md`](SECURITY.md).
- Lizenz: AGPL-3.0, siehe [`LICENSE`](LICENSE). Schriften, Zeichen und Bibliotheken: siehe [`CREDITS.md`](CREDITS.md).

Wie die App gebaut ist und wie man mitentwickelt, steht auf der [englischen Seite](README.md#how-it-is-built).
