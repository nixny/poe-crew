# Crew installieren (Crew – für Path of Exile 2)

Jeder aus der Crew installiert nur die App. Einen Server brauchst du nicht.

[Windows](#windows) · [Mac](#mac) · [Eigener Server](#eigener-server) · [Häufige Fragen](#häufige-fragen)

## Welche Datei?

Alle Dateien liegen auf der Seite [**Releases**](https://github.com/nixny/poe-crew/releases), die neueste Version oben.
Klapp dort „Assets“ auf. Du brauchst genau eine Datei:

| Du hast … | Datei |
|---|---|
| Windows 10 oder 11 | `poecrew-app-windows-amd64.exe` |
| einen Mac mit Apple-Chip (M1 oder neuer) | `poecrew-app-mac.dmg` |

Die Dateien mit `.minisig` und `SHA256SUMS` sind Prüfsummen und Signaturen. Zum Installieren brauchst du sie nicht.
Die Dateien mit `server` sind für einen eigenen Server, `poecrew-app-mac.zip` holt sich die Mac-App für ihre Updates.

## Windows

### 1. Herunterladen

Lade `poecrew-app-windows-amd64.exe` herunter. Hält der Browser den Download an, weil die Datei selten geladen wird, behalte
sie trotzdem. In Edge geht das so: beim Download auf „…“ klicken, dann auf „Beibehalten“, dann auf den kleinen Pfeil neben
„Löschen“ und dort auf „Trotzdem beibehalten“. Der große blaue Knopf löscht die Datei.

### 2. Zum ersten Mal starten

Doppelklick auf die Datei. Crew ist noch nicht bei Microsoft signiert, deshalb fragt Windows beim ersten Mal nach:

- **„Der Computer wurde durch Windows geschützt“** (SmartScreen): auf „Weitere Informationen“ klicken, dann auf
  „Trotzdem ausführen“. Auf einem englischen Windows heißt das „More info“ und „Run anyway“.
- **Smart App Control hat die Datei blockiert** (nur Windows 11): Hier gibt es keinen Knopf zum Erlauben. Ist Smart App
  Control bei dir eingeschaltet, läuft Crew dort im Moment nicht. Schalt den Schutz nicht nur für Crew ab, er gilt für
  deinen ganzen PC.

Lade Crew nur von der Releases-Seite oben. Wer sichergehen will, kann die [Datei prüfen](#wie-prüfe-ich-den-download).

Crew installiert sich beim ersten Start selbst, nur für dich und ohne Administrator. Danach startest du es im **Startmenü**
unter „Crew“. Die heruntergeladene Datei kannst du löschen.

Hattest du Version 2.0.0 in einem eigenen Ordner? Nach dem Update zieht Crew von allein um. Einstellungen und Daten bleiben,
auch „Mit Windows starten“. Die alte Datei kannst du löschen. In einer Crew ohne Server fragt Windows danach noch einmal
[nach der Firewall](#windows-fragt-nach-der-firewall), klick auf „Zulassen“.

### 3. Der Assistent

Er beginnt auf Englisch. Auf der ersten Seite kannst du **Deutsch** wählen. Danach führt er dich durch alles:

1. **Microsoft WebView2:** Nur wenn es auf deinem PC fehlt, bietet die App an, es zu installieren. Overlay, Ton und
   Dashboard-Fenster brauchen es.
2. **Wie spielt ihr?**
   - *Crew ohne Server*: empfohlen für Freunde
   - *Eigener Server*: Jemand von euch betreibt einen, du bekommst von ihm eine Adresse oder einen Zugangscode
   - *Allein*: ohne Crew und ohne Internet. Gut, um die App erst einmal auszuprobieren
3. **Wer bist du?** Für eine Crew ohne Server meldest du dich mit Discord an.
4. **Deine Crew:** Erstell eine, oder tritt mit dem Einladungscode bei, den du bekommen hast.
5. **Deine Charaktere:** Schalte die an, die dir gehören. Nur für sie zählt die App Tode, Level und Maps. Wer vorher „Ich
   schaue nur zu“ gewählt hat, braucht keine. Findet die App keinen, sagt sie dort, warum, und du kannst das Spiel-Log
   selbst auswählen.
6. **Dein Build über dem Spiel:** Hast du eine `.build`-Datei, ein ZIP davon oder den Code eines Freundes, füg das hier
   hinzu. Das geht auch später im Profil bei deinem Charakter. Ohne Charakter
   und beim reinen Zuschauen kommt diese Seite nicht.
7. **Karten, Ton und Taste:** Wähl den Platz für Karten und Menü und lass dir beides mit „Testen“ vorführen. Danach
   drückst du die Tasten für Menü, Ton und Overlay je einmal zur Probe.
8. **Passt das so?** Erst mit „Ja, so einrichten“ legt die App alles an. Hast du eine Crew erstellt, richtest du danach das
   Crew-Netz ein (siehe [Tailscale](#muss-ich-tailscale-installieren)).

### 4. Im Spiel

Stell Path of Exile 2 in den Grafik-Optionen auf **Fenster-Vollbild**. Im echten Vollbild kann kein Overlay über dem Spiel
liegen.

Das Fenster der App kannst du schließen. Sie läuft unten rechts im Infobereich weiter und wartet auf das Spiel.

| Taste | Was sie tut |
|---|---|
| Shift+F8 | Overlay aus und an |
| Shift+F9 | Ton aus und an |
| Shift+F10 | Menü: Lautstärke, Größe, Ecke, Dashboard |
| Shift+F6 | Überblick: Ausrüstung, Fertigkeiten und Passivbaum deines Builds |
| Strg+C über einem Gegenstand | kopiert ihn (das macht das Spiel), und im Overlay geht die Wertkarte auf: Wert, Eigenschaften und der Weg weiter, zum Crafting oder zur Handelsseite |

Auf der Wertkarte wählst du mit ↑ ↓ Crafting oder Handel, Enter öffnet es, Esc schließt sie. Diese Tasten gehören nur
kurz ihr, höchstens bis du ins Spiel klickst; kopierst du den Gegenstand noch einmal, sind sie wieder da. Crafting
öffnet das Fenster, das du auch in der App unter „Werkzeuge“ findest. Mit einem Build stehen dort seine Teile, sonst
suchst du dir einen Gegenstand aus. Dann wählst du, was drauf sein soll, siehst, was das kostet und was du im Schnitt
brauchst, und mit „Im Overlay anpinnen“ hast du es im Spiel dabei. Die Karte sagt dir dann, was du als Nächstes
klickst, woran du einen Treffer erkennst, wie die Chancen stehen und was noch fehlt; Enter öffnet den ganzen Plan im
Fenster. Kopieren musst du nur, wenn die Karte es sagt, meist erst bei einem Treffer. Was du dazwischen klickst, sieht
Crew nicht und schätzt darum, was es gekostet hat. Daneben steht, wie du gegen den Schnitt liegst: grün darunter, rot
darüber. Das zeigt sie, solange alles gezählt ist: Dafür kopierst du auch die Versuche ohne Treffer. Die Karte bleibt,
bis du sie löst (nach dem Kopieren mit ↓ und Enter, oder im Fenster) oder im Fenster etwas anderes nimmst; nach einem
Neustart von Crew pinnst du sie neu an. So lange schließt Esc im Spiel zuerst die Karte, und Kopieren holt sie zurück.
Soll sie beim Kopieren nicht aufgehen, schalte in der App unter „Werkzeuge“ „Wertkarte beim Kopieren“ aus. Wer sie
lieber auf einer eigenen Taste hat, legt sie dort unter „Erweitert“ fest; sie wirkt nur, solange das Spiel vorne ist.

Andere Tasten stellst du in der App unter „Overlay & Töne“ ein, die der Werkzeuge unter „Werkzeuge“.

### Update

Die App sucht selbst nach neuen Versionen, lädt sie im Hintergrund und prüft ihre Signatur. Eingespielt wird ein Update
erst beim nächsten Start der App, nie während du spielst.

Willst du es sofort haben: Klick unter **Einstellungen** auf „Nach Updates suchen“. Ist die neue Version geladen, beende
Crew mit einem Rechtsklick auf das Symbol unten rechts („Crew beenden“) und starte es neu.

### Entfernen

In der App: **Einstellungen → Neu einrichten → Deinstallieren**. Es geht auch in den Windows-Einstellungen unter
**Apps** bei „Crew“, dann öffnet sich die App und fragt nach. Beides löscht die App, ihre Einstellungen und alle Daten
auf diesem PC und lässt sich nicht rückgängig machen. Auch ihr Gerät im Crew-Netz (Tailscale) meldet sie ab, dafür
braucht sie Internet. Ein Tailscale, das du selbst installiert hast, bleibt. Eine Freigabe in der Windows-Firewall
bleibt auch stehen. Sie stört nicht, löschen kann sie nur ein Administrator.

Deine Crew bleibt für die anderen bestehen. Hast du sie erstellt, übergib sie vorher auf der Seite **Crew**, sonst kann sie
danach niemand mehr verwalten.

Startet die App nicht mehr, lösch von Hand diese zwei Ordner. Die Pfade kannst du so in die Adresszeile des Explorers
einfügen:

- `%LOCALAPPDATA%\Programs\PoE Crew`, dort liegt das Programm
- `%APPDATA%\PoE Crew`, dort liegen Einstellungen und Daten

## Mac

Du brauchst macOS 13 oder neuer und einen Mac mit Apple-Chip. Für Macs mit Intel-Chip gibt es keinen Download.

### 1. App an ihren Platz legen

1. Lade `poecrew-app-mac.dmg` herunter und öffne sie mit einem Doppelklick.
2. Zieh im Fenster, das aufgeht, **Crew** auf den Ordner daneben. Das ist **Programme**, er kann dort auch „Applications“
   heißen.
3. Wirf „Crew“ im Finder aus und lösch die geladene Datei.

Hast du Crew schon aus dem Fenster oder aus „Downloads“ gestartet, kann sich die App von dort nicht selbst aktualisieren.
Sie sagt es dir in der Übersicht: **Jetzt verschieben** holt sie nach „Programme“ und startet sie neu.

### 2. Zum ersten Mal starten

Crew ist noch nicht von Apple geprüft („notarisiert“). Deshalb blockiert macOS den ersten Start, und du gibst Crew einmal
von Hand frei:

1. **Erst starten.** Doppelklick auf Crew im Ordner **Programme**. macOS meldet, dass „Crew“ nicht geöffnet wurde und
   Apple die App nicht auf Schadsoftware überprüfen konnte. Das heißt nur, dass Apple sie nicht kennt. Klick auf
   **„Fertig“**, nicht auf „In den Papierkorb legen“. Dieser Versuch muss sein: Vorher gibt es den Knopf aus Schritt 2
   nicht.
2. **Dann freigeben.** Öffne **Systemeinstellungen → Datenschutz & Sicherheit** und scroll ganz nach unten zu
   „Sicherheit“. Dort steht, dass „Crew“ blockiert wurde, um deinen Mac zu schützen. Klick daneben auf
   **„Dennoch öffnen“**. Der Knopf bleibt etwa eine Stunde. Fehlt er, mach Schritt 1 noch einmal.
3. **Bestätigen.** macOS fragt noch einmal nach. Klick auf „Dennoch öffnen“ oder „Öffnen“ und gib dein Anmeldepasswort
   ein. Crew startet, ab jetzt mit einem normalen Doppelklick.

So heißt es auf einem englischen Mac:

| Deutsch | Englisch |
|---|---|
| Fertig | Done |
| In den Papierkorb legen | Move to Trash |
| Systemeinstellungen | System Settings |
| Datenschutz & Sicherheit | Privacy & Security |
| Sicherheit | Security |
| Dennoch öffnen | Open Anyway |
| Öffnen | Open |

Hält macOS schon die geladene DMG an, gib sie auf demselben Weg frei.

Je nach Version von macOS heißen die Knöpfe etwas anders, Apple beschreibt es
[hier](https://support.apple.com/de-de/guide/mac-help/mh40617/mac).

### 3. Der Assistent und das Spiel

Der Assistent ist derselbe wie [unter Windows](#3-der-assistent), nur WebView2 braucht der Mac nicht. Danach findest du Crew
oben in der **Menüleiste**: Dort läuft es weiter, wenn du das Fenster schließt, und dort beendest du es.

| Taste | Was sie macht |
|---|---|
| ⌘⌥O | Overlay aus und an |
| ⌘⌥M | Ton aus und an |
| ⌘⌥P | Menü: Lautstärke, Größe, Ecke, Dashboard |
| ⌃⌥B | Überblick: Ausrüstung, Fertigkeiten und Passivbaum deines Builds |
| Gegenstand kopieren | im Overlay geht die Wertkarte auf: Wert, Eigenschaften und der Weg weiter, zum Crafting oder zur Handelsseite |

Auf der Karte wählst du mit ↑ ↓, Enter öffnet das Gewählte, Esc schließt sie.

⌥ ist die Wahltaste (Option). Shift+F8, F9 und F10 gehen auch, solange du keine eigenen Tasten gewählt hast.

Das Spiel-Log findet die App auch am Mac selbst. Am sichersten klappt das, während Path of Exile 2 läuft. Siehst du das
Overlay im Vollbild nicht, stell das Spiel auf Fenster.

macOS kann fragen, ob Crew eingehende Verbindungen annehmen oder Geräte im lokalen Netzwerk finden darf. Beides erlauben,
wenn ihr als Crew spielt.

### Update und Entfernen

Updates laufen wie [unter Windows](#update), das Crew-Symbol ist aber oben in der Menüleiste.

Zum Entfernen: **Einstellungen → Neu einrichten → Deinstallieren**. Die App und ihre Daten liegen danach im Papierkorb,
kleine Reste löscht sie selbst. Endgültig weg ist alles erst, wenn du den Papierkorb leerst.

Startet die App nicht mehr, lösch von Hand:

- in „Programme“: `Crew` und, falls da, `Crew.app.prev` (die Version vor dem letzten Update)
- den Ordner `~/Library/Application Support/PoE Crew`, dort liegt auch das Protokoll (`app.log`)
- in `~/Library` unter `Caches`, `HTTPStorages`, `Preferences` und `WebKit` alles, was mit `io.github.nixny.poecrew` beginnt

## Eigener Server

Den braucht ihr nur, wenn eure Crew einen Server haben soll, der immer läuft. Eine Person richtet ihn ein, alle anderen
installieren nur die App. Auf einem Raspberry Pi, einem alten PC oder einem Mietserver mit Debian oder Ubuntu ist es eine
Zeile:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

Richte vorher Tailscale ein, danach die Discord-App. Welcher Weg zu dir passt und wie es Schritt für Schritt geht, steht
unter [Eigenen Crew-Server betreiben](README.md).

## Häufige Fragen

### Die App findet mein Spiel-Log nicht

Starte Path of Exile 2 einmal und geh in ein Gebiet, danach findet die App das Log meist selbst. Wenn nicht: in der App
unter **Einstellungen → Spiel** bei „Spiel-Log (Client.txt)“ auf „Auswählen …“ klicken. Die Datei heißt `Client.txt` und
liegt im Ordner `logs` des Spiels, bei Steam unter Windows zum Beispiel hier:

```
C:\Program Files (x86)\Steam\steamapps\common\Path of Exile 2\logs\Client.txt
```

Am Mac ist es bei Steam dieser Ordner. Die Library ist im Finder versteckt, im Dateifenster kommst du mit ⌘⇧G hin:

```
~/Library/Application Support/Steam/steamapps/common/Path of Exile 2/logs
```

### Das Overlay erscheint nicht

- Steht das Spiel auf **Fenster-Vollbild** (Windows)?
- Ist das Overlay vielleicht nur ausgeblendet? Shift+F8 holt es zurück, am Mac ⌘⌥O.
- Steht der Charakter in deinem Profil? Nur dann gibt es Karten für ihn. Findet die App einen neuen Charakter, schlägt sie
  ihn dir vor. Eintragen musst du ihn selbst.
- Karten kommen bei Toden, Akten und besonderen Momenten. Nicht jedes Level-up hat eine.
- Fehlt WebView2 (Windows), sagt es dir die App in den Einstellungen.

Zum Testen ohne Spiel: auf der **Übersicht** „Overlay ohne Spiel starten“, dann unter „Overlay & Töne“ bei „Ausprobieren“
eine Testkarte zeigen.

### Ich höre nichts

- Shift+F9 schaltet den Ton aus und an, am Mac ⌘⌥M.
- Unter „Overlay & Töne“ die Lautstärke prüfen und bei „Ausprobieren“ einen Ton abspielen.
- Im Lautstärkemixer von Windows nachsehen, ob Crew stumm ist oder über ein anderes Gerät läuft.

### Windows fragt nach der Firewall

Auf „Zulassen“ klicken. Dann kommen die Meldungen deiner Freunde sofort an, sonst bis zu einer halben Minute später.

Hast du schon abgelehnt, zeigt die App nach ein paar Minuten in der Crew „Die anderen erreichen dich nicht“. Klick dort auf
„Firewall öffnen“, dann auf „Einstellungen ändern“, und setz bei `poe crew` den Haken. In Version 2.0.0 heißt der
Eintrag `poecrew-app-windows-amd64`. Der Hinweis verschwindet, sobald dich jemand erreicht.

### Muss ich Tailscale installieren?

Nein. Für eine Crew ohne Server bringt die App ihr eigenes mit. Die App fragt dich, bevor sie es einschaltet.

- **Du trittst bei:** Du brauchst nur den Einladungscode und Discord.
- **Du erstellst die Crew:** Du brauchst ein kostenloses Tailscale-Konto. Die App führt dich einmal durch die Einrichtung,
  das dauert etwa drei Minuten.

### Freunde kommen mit dem Einladungscode nicht hinein

Über Tailscale muss in dem Moment jemand aus der Crew erreichbar sein, am besten der, der den Code gemacht hat. Ein offenes
App-Fenster reicht dafür nicht: Ohne Spiel ruht die App und hält keine Verbindung. Er startet also das Spiel oder öffnet das
Dashboard, dann versucht ihr es noch einmal. Alle in der Crew sollten außerdem dieselbe Version haben.

### Das Overlay ist zu klein oder zu groß

Die Größe stellst du unter „Overlay & Töne“ ein. Hast du die Anzeigegröße von Windows geändert, während die App lief,
beende sie und starte sie neu.

### Wie prüfe ich den Download?

Jede Datei ist mit dem Schlüssel des Projekts signiert. Mit [minisign](https://jedisct1.github.io/minisign/) und der
passenden `.minisig`-Datei im selben Ordner:

```
minisign -Vm poecrew-app-windows-amd64.exe -P RWQjKHAvr82tAIi35WSEMjfhGeRIy1Z2buRYZr94MFOBZdCODalXp25J
```

Bei „Signature and comment signature verified“ ist die Datei echt. Updates prüft die App selbst.

### Etwas anderes geht nicht

Klick in der App auf **Bug melden**. Das Protokoll der App kannst du dort mitschicken. Unter Windows liegt es sonst in
`%APPDATA%\PoE Crew` (`app.log`, für das Overlay `window-overlay.log`). Fragen beantwortet auch der Discord-Server
[nixnyApps](https://discord.gg/PHszYkgMQy).

*Crew ist ein Fanprojekt für Path of Exile 2. Nicht offiziell, nicht mit Grinding Gear Games verbunden.*
