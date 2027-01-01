# Datenschutzerklärung

Welche Daten Crew verarbeitet, wohin sie gehen und wie du sie löschst. Derselbe Text steht in der App.

Stand: 1. Januar 2027

## Kurz gesagt

Crew zeigt keine Werbung und verfolgt dich nicht. Deine Spieldaten liegen auf deinem Computer und bei deiner Crew,
nicht beim Entwickler. Er bekommt nur, was du ihm selbst über „Problem melden“ schickst.

## Anmeldung mit Discord

Discord gibt nur deine Discord-ID, deinen Namen und dein Bild weiter, keine E-Mail-Adresse und kein Passwort. Daran
erkennt dich deine Crew. Den Zugang zu Discord selbst vergisst Crew danach gleich wieder.

## Dein Spiel-Log

Die App liest die Log-Datei des Spiels auf deinem Computer. An deine Crew gehen daraus nur Spielereignisse, zum
Beispiel Level, Tode, Gebiete, Maps, Spielzeit und Abstürze.

Dabei können auch Charakternamen von Mitspielern stehen. Chat wertet die App nicht aus und schickt ihn nicht an die
Crew.

Die Zwischenablage liest die App nur, wenn etwas kopiert wird, während das Spiel vorne ist, wenn du die Taste für den
kopierten Gegenstand oder für die Crafting-Hilfe drückst oder auf „Einfügen“ klickst. Ist es kein Gegenstand, vergisst
sie es sofort. Die Wertkarte beim Kopieren kannst du abschalten. Der Text des Gegenstands bleibt auf deinem Computer.
Liest du für das Crafting deine Ausrüstung ein, merkt sich die App den Text dieser Teile, bis du dort auf „Alle
vergessen“ klickst. Beim Crafting schreibt sie auf, welche Eigenschaften deine Klicks gebracht haben, ohne Namen und ohne
Uhrzeit, damit ihre Schätzung besser wird. Diese Datei, craft-rolls.tsv neben den Einstellungen, bleibt auf deinem
Computer, und du kannst sie löschen. Schaltest du den Status in Discord ein, sehen alle, die dein Discord-Profil sehen können, Klasse,
Level, Gebiet und wie lange du schon spielst, solange das Spiel läuft.

Die App fragt das System, ob einzelne Tasten gedrückt wurden, zum Beispiel Enter, Esc, Strg, Umschalt, die Maustasten
und die Tasten, die du festgelegt hast. Das braucht sie, damit deine Tasten im Spiel wirken und die Wertkarte dem
Spiel seine Tasten rechtzeitig zurückgibt. Was du tippst, liest sie nicht, und die Tastendrücke speichert und
verschickt sie nicht.

Sie merkt auch, wann du Maus, Tastatur oder Controller zuletzt benutzt hast. Deine Crew sieht daraus, ob du gerade
abwesend bist (AFK), wie lange du es warst und womit du spielst.

## Crew mit Server

Auf dem Server deiner Crew liegen Discord-ID, Name, Bild, Sprache, App-Version, Charaktere, Spielereignisse,
Statistiken und hochgeladene Töne, Songs, GIFs und Bilder. Das meiste davon sieht deine Crew, einen Teil auch, wer
einen Stream- oder Zuschauer-Link hat.

Wer den Server betreibt, kommt an alles heran. Deine IP-Adresse sieht der Server beim Verbinden, das Server-Programm
speichert sie nicht. Andere Programme auf dem Server können sie aber festhalten.

## Ohne Server und solo

In einer Crew ohne Server liegen die Daten der Crew auf den Computern aller Mitglieder, die sie untereinander
verschlüsselt austauschen.

Gleicht sich deine Crew über einen Discord-Kanal ab, liegen sie auch dort verschlüsselt; lesen kann sie, wer den
Einladungscode hat. Spielst du solo, bleiben deine Spieldaten auf deinem Computer.

## Problem melden

Eine Meldung ist freiwillig und geht an den Discord-Server des Entwicklers, damit er den Fehler beheben kann. Darin
stehen dein Text, die App-Version, dein System und die Art deiner Crew, aber weder dein Name noch dein Konto.

Das App-Log und das Spiel-Log ohne Chat gehen mit, wenn du die Schalter dafür anlässt. Vorher ersetzt die App auf
deinem Computer die Namen, die sie erkennt, durch Nummern und entfernt Adressen und Schlüssel. Alles erkennt sie
nicht: Schreib bitte nichts Persönliches in deinen Text.

Der Entwickler sieht nicht, von wem eine Meldung kommt, und kann dir nicht antworten. Möchtest du eine Antwort oder
soll er eine Meldung löschen, schreib ihm auf Discord, wann du sie geschickt hast und worum es ging. Die Taste „Mit
uns in Verbindung setzen“ öffnet die Einladung.

„Auf GitHub melden“ bereitet stattdessen eine öffentliche Meldung vor, ohne Logs. Abschicken musst du sie dort selbst,
mit deinem GitHub-Konto.

## Wer deine IP-Adresse sieht

Einiges holt deine App direkt aus dem Internet, und der Anbieter sieht dann deine IP-Adresse: Discord (Anmeldung,
Profilbilder, Abgleich, Problem melden), Giphy (GIFs) und GitHub (Updates).

Benutzt du die Werkzeuge, kommen Grinding Gear Games (Börsenpreise) und poe2scout.com (Preise einzigartiger
Gegenstände, Preisverlauf) dazu. Welchen Gegenstand du prüfst, erfahren sie nicht, poe2scout.com nur die Liga und
seine Art, zum Beispiel Rüstung. Wählst du „Angebote ansehen“, „Handelsseite öffnen“, beim Crafting „Fertige suchen“
oder auf der Wertkarte „Handel“, sucht dein Browser auf der Handelsseite von Grinding Gear Games danach, auch nach den
Eigenschaften, die drauf sind oder die du haben willst. Die Bilder in den Werkzeugen und
im Überblick kommen von GitHub, das dabei sieht, welche Bilder geladen werden, also auch das Bild eines Gegenstands,
den du prüfst oder suchst.

YouTube kommt nur dazu, wenn du den Trailer abspielst. Diese Anbieter können Daten auch außerhalb der EU verarbeiten.

## Tailscale

Verbindet sich deine Crew über Tailscale, sieht Tailscale deine IP-Adresse, den Gerätenamen der App mit deinem
Spielernamen und technische Protokolle der Verbindung. Was deine Crew austauscht, kann Tailscale nicht lesen. Auch
Tailscale kann Daten außerhalb der EU verarbeiten.

Deine IP-Adresse können technisch auch die Mitglieder deiner Crew sehen, vor allem, wer das Tailscale-Netz verwaltet.

## Microsoft unter Windows

Unter Windows zeigt die App ihre Fenster mit WebView2 von Microsoft; fehlt es, kannst du es über die App bei Microsoft
laden. WebView2 schickt Diagnosedaten und Absturzberichte an Microsoft. Einen Teil davon stellst du in den
Windows-Einstellungen unter „Diagnose & Feedback“ ab.

WebView2 enthält auch Microsoft Defender SmartScreen. Dieser Schutz prüft, was geladen wird, und schickt dafür Daten
an Microsoft. Was Microsoft damit macht, steht in dessen Datenschutzerklärung:
[privacy.microsoft.com](https://privacy.microsoft.com/de-de/privacystatement).

## Löschen auf einem Crew-Server

Auf einem Crew-Server löscht „Konto endgültig löschen“ in deinem Profil sofort dein Konto, deine Charaktere und deine
Statistiken. Was du für die Crew hochgeladen hast und Zahlen ohne deinen Namen bleiben.

Spielt eine Crew 90 Tage nicht, löscht der Server sie ganz, wenn der Betreiber nichts anderes einstellt. In seinen
Sicherungen können ältere Stände länger liegen.

## Löschen auf deinem Computer

„Deinstallieren“ in der App entfernt alle ihre Daten von deinem Computer, auf dem Mac in den Papierkorb. Builds, die
du hinzugefügt hast, bleiben im Ordner des Spiels oder in dem, den du gewählt hast. Soll auch dein Konto auf einem
Crew-Server weg, lösch es vorher in deinem Profil.

In einer Crew ohne Server behalten die anderen, was sie schon haben, wenn du gehst.

## Deine Rechte und Kontakt

Für einen Crew-Server ist verantwortlich, wer ihn betreibt, für „Problem melden“ und die Download-Seite der
Entwickler. Du kannst Auskunft, Berichtigung und Löschung deiner Daten verlangen und dich bei einer Datenschutzbehörde
beschweren.

Den Entwickler erreichst du auf Discord: [nixnyApps](https://discord.gg/PHszYkgMQy).
