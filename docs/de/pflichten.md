# Pflichten als Betreiber

*Das ist keine Rechtsberatung, nur eine Orientierung für Deutschland. In anderen Ländern gelten andere Regeln.
Wenn du unsicher bist, frag jemanden, der sich auskennt.*

## Wenn du nur für deine Freunde hostest

Das ist der Normalfall bei Crew. Deine Crew ist privat:
- Nur wer den Einladungscode von dir bekommt, kommt hinein.
- Es gibt keine öffentlichen Seiten. Im privaten Tailscale-Netz (Standard) hat der Server nicht einmal eine öffentliche Adresse.
- Es kostet nichts.

- **Impressum:** In der Regel nicht nötig. Die Impressumspflicht gilt für geschäftsmäßige Angebote,
  nicht für etwas, das du privat für deinen Freundeskreis betreibst.
- **Datenschutz (DSGVO):** Für rein private Zwecke gibt es eine Ausnahme. Ob eine Freundesgruppe darunter fällt,
  ist nicht ganz eindeutig. Mach es deshalb einfach ordentlich:
  - **Sag deiner Crew, was gespeichert wird.** Das sind Discord-ID, Name und Bild, Charaktere und Spielereignisse
    (Level, Tode, Gebiete). Alles Weitere steht in der [Datenschutzerklärung](datenschutz.md), derselbe Text
    ist in der App. Problemmeldungen speichert dein Server nicht: Die App schickt sie direkt an den
    Entwickler der App, das siehst du nicht und musst dich nicht darum kümmern.
  - **Lösch auf Wunsch.** Jeder kann im Profil „Konto endgültig löschen“ wählen. Das löscht sofort.
  - **Halte den Server aktuell** (Updates, siehe [Betrieb](betrieb.md)).
  - **Gib Zugangsdaten nicht weiter:** Discord-Secret, Tailscale-Schlüssel, SSH-Schlüssel, Sicherungen.
    Den Zugangscode für die Apps bekommt nur deine Crew, und zwar privat.
- **Dienste, die du nutzt:** Hetzner (Server), Tailscale (Zugang) und Discord (Anmeldung) verarbeiten technisch bedingt Daten.
  Bei Hetzner kannst du im Konto einen Vertrag zur Auftragsverarbeitung abschließen. Das schadet nicht.
  Profilbilder von Mitspielern ohne eigenes Bild lädt die App direkt bei Discord, und Discord sieht dabei die IP-Adresse
  dessen, der sie anschaut.
  Der Trailer im Dashboard kommt von YouTube. Erst wer ihn abspielt, lädt ihn dort und zeigt YouTube seine IP-Adresse.
- **Eigene Töne und Bilder:** Lade nur hoch, was du verwenden darfst, z. B. selbst gemacht oder frei lizenziert.
  Für Inhalte auf deinem Server bist du verantwortlich. Streamst du mit dem Overlay, hören und sehen Fremde sie auch:
  Bekannte Songs und Filmszenen brauchen dafür die Erlaubnis der Rechteinhaber.
- **GIFs von Giphy:** Die Crew merkt sich nur, welches GIF es ist. Die App jedes Mitspielers lädt es direkt bei Giphy,
  sobald es gezeigt wird, und Giphy sieht dabei dessen IP-Adresse. Sag das deiner Crew, bevor du welche hinzufügst.

## Crew ohne Server, die sich über Discord abgleicht

Eine Crew ohne Server kann zusätzlich zu Tailscale, oder als Notlösung ganz ohne, einen Kanal auf deinem
Discord-Server als Treffpunkt nutzen. Dafür legst du in der App einen Webhook dieses Kanals fest.
- **Was dort liegt:** die Daten der Crew (Namen, Charaktere, Spielereignisse, eigene Töne und Bilder), verschlüsselt.
  Discord sieht nur verschlüsselte Dateien. Den Schlüssel enthält der Einladungscode.
- **Wer mitlesen kann:** jeder, der den Einladungscode hat. Gib ihn nur deiner Crew, und zwar privat.
- **Sag es deiner Crew:** Bei diesem Weg liegen ihre Daten verschlüsselt bei Discord, nicht nur auf euren PCs.
- **Nach einem Rauswurf** zieht die Crew von selbst an eine neue Stelle um. Der Entfernte kennt aber die
  Webhook-Adresse noch und könnte dort Nachrichten löschen. Ganz sicher bist du mit einem neuen Webhook.
- **Aufräumen:** Löschst du den Kanal oder den Webhook in Discord, ist dort alles weg.

## Wenn dein Server öffentlich wird

Öffentlich heißt: Fremde können beitreten, du bewirbst den Server, oder du nimmst Geld dafür.
Dann brauchst du in der Regel ein **Impressum** und eine **Datenschutzerklärung**, und für Uploads eine
**Melde- und Löschmöglichkeit**. Crew ist dafür nicht voreingestellt. Hol dir dann Rat.

## Spielregeln von Grinding Gear Games

Crew liest die Log-Datei des Spiels, einen kopierten Gegenstand, wenn du im Spiel einen kopierst oder die Taste dafür drückst, und deine
Build-Dateien. Darüber zeichnet Crew ein Overlay.
Es greift nicht ins Spiel ein und automatisiert nichts.
*Nicht offiziell, nicht mit Grinding Gear Games verbunden.*
