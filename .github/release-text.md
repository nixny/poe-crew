## Download

**[Download for Windows 10 / 11](https://github.com/nixny/poe-crew/releases/download/{VERSION}/poecrew-app-windows-amd64.exe)**

**[Download for Mac](https://github.com/nixny/poe-crew/releases/download/{VERSION}/poecrew-app-mac.dmg)** (macOS 13 or later, Apple chip)

You need only one of these two files: [how to install it](https://github.com/nixny/poe-crew/blob/main/docs/en/install.md). The other files are for a crew server of your own, for the app's updates and for checking signatures.

*Deutsch:* Du brauchst nur eine dieser beiden Dateien: [so installierst du Crew](https://github.com/nixny/poe-crew/blob/main/docs/de/installieren.md). Die übrigen sind für einen eigenen Crew-Server, für die Updates der App und zum Prüfen der Signaturen.

## Fixed in 2.1.1

- **Setup**: without a character it no longer asks for a build, and "Next" waits until you have pressed the keys for menu, sound and overlay once each. The menu you open there to try it out closes by itself. The step for your characters always comes before the build and says why if none was found. If the window's page is loaded anew, the setup goes on where it was; "Back" could take you to the second step before.
- **Game log**: it is found also if you only played maps lately. It was reported as missing then, and no characters were found.
- **Media**: the creator of a crew can delete a whole playlist at once and is asked first. The page "Media" is now there only for the creator.
- **Crafting**: if a modifier on your item is fractured, Crew goes on with that item and no longer sends you off to a new, white one; you can still have new ones counted. It now says right away why it would do it like this, for the way and for each step. Without a choice of yours it takes the balanced way. For the click that is next it shows the chance, its share of the cost and what is left after it. If your goals may be a rank or two lower, it shows what that saves: often most of the cost. A modifier that comes from an essence says which one, and if that works on rare items only. The list under "Choose yourself" stays where it is when you click, and four ways no longer lie on top of each other.
- **Trade site**: the search now names the modifiers. From an item it looks for ones like it, from crafting for a finished one with everything you want.
- **Item card**: if you leave the game and come back, the arrow keys work on the pinned card at once, without copying the item again.

*Deutsch:* Die Einrichtung fragt ohne Charakter nicht mehr nach einem Build, und „Weiter“ geht erst, wenn du die Tasten für Menü, Ton und Overlay je einmal gedrückt hast. Der Schritt für deine Charaktere kommt immer vor dem Build, und wird die Seite neu geladen, geht die Einrichtung dort weiter, wo du warst. Das Spiel-Log wird jetzt auch gefunden, wenn du zuletzt nur Maps gespielt hast. Wer die Crew erstellt hat, kann eine ganze Playlist auf einmal löschen. Die Seite „Medien“ sieht nur noch, wer die Crew erstellt hat. Ist beim Crafting eine Eigenschaft fest („brüchig“), macht Crew mit diesem Gegenstand weiter, statt einen neuen, weißen zu empfehlen. Es steht jetzt gleich da, warum Crew es so machen würde, und ohne eigene Wahl nimmt es den ausgewogenen Weg. Beim nächsten Klick stehen Chance, Anteil am Preis und was danach noch kommt groß dabei. Dürfen deine Ziele einen oder zwei Ränge niedriger sein, zeigt es, was du damit sparst. Bei Eigenschaften aus einer Essenz steht, aus welcher. Die Suche auf der Handelsseite enthält jetzt die Eigenschaften: vom Gegenstand aus ähnliche, vom Crafting aus fertige. Die Pfeiltasten der angepinnten Karte gehen nach dem Wechsel zurück ins Spiel sofort wieder. Die Liste unter „Selbst aussuchen“ springt nicht mehr.

## New in 2.1.0

- **Your build over the game** (Shift+F6, on a Mac ⌃⌥B): gear, skills and passive tree. What a level or an act adds is marked in blue. Takes `.build` files, a ZIP of them, or a friend's code from Crew.
- **More than one character**: each can have its own build, and the crew sees who plays which.
- **One card for every item**: copy it in the game with Ctrl+C, and the overlay shows what it is worth, its modifiers with their tiers, and what is still free on it. From there ↑ ↓ and Enter take you to crafting or to the trade site, Esc closes the card. You can switch it off under "Tools".
- **Crafting helper**: it begins with the pieces of your build, shows what each modifier more costs, what you need on average and from which price on you had better buy the item. Pin it, and the overlay shows in the game what to click next and what a hit looks like; mostly you only copy the item when a goal is on it. It also keeps count of the currency you have spent, and if you copy every try, green while you are below the average and red above it. It works without a build as well. All chances are estimates, and Crew says how it gets to them.
- **Exchange prices**, and how they changed.
- **Your status in Discord**, only if you switch it on.
- The overlay's cards show the character's level.
- On Windows a letter or digit alone can be an overlay key, often asked for. It works only in the game, and the game gets it too.
- Your build is in your profile, right at your character. The prices and the status are under "Tools". Crew types nothing into the game.

*Deutsch:* Neu sind die Werkzeuge: dein Build über dem Spiel (Shift+F6, am Mac ⌃⌥B), eine Karte für jeden kopierten Gegenstand, eine Crafting-Hilfe, die Kurse der Währungsbörse und auf Wunsch dein Status in Discord. Kopierst du im Spiel einen Gegenstand mit Strg+C, geht im Overlay die Wertkarte auf: was er wert ist, was drauf ist und was noch frei ist. Mit ↑ ↓ und Enter geht es von dort zum Crafting oder zur Handelsseite, Esc schließt die Karte; unter „Werkzeuge“ kannst du sie abschalten. Die Crafting-Hilfe beginnt mit den Teilen aus deinem Build, zeigt, was jede Eigenschaft mehr kostet, was du im Schnitt brauchst und ab welchem Preis du das Teil besser kaufst. Angepinnt zeigt dir das Overlay im Spiel, was du als Nächstes klickst und woran du einen Treffer erkennst; kopieren musst du meist nur, wenn ein Ziel drauf ist. Dazu zählt sie mit, was du an Währung ausgegeben hast, und wenn du jeden Versuch kopierst, grün unter dem Schnitt und rot darüber. Ohne Build geht es auch. Alle Chancen sind geschätzt. Deinen Build fügst du im Profil direkt bei deinem Charakter hinzu, alles andere steht unter „Werkzeuge“. Jeder Charakter kann einen eigenen Build haben, und die Karten im Overlay zeigen sein Level. Unter Windows geht jetzt auch ein Buchstabe oder eine Zahl allein als Taste fürs Overlay, nur im Spiel. Crew tippt nichts ins Spiel.
