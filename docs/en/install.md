# Install Crew (Crew – for Path of Exile 2)

Everyone in the crew installs only the app. You do not need a server.

[Windows](#windows) · [Mac](#mac) · [Your own server](#your-own-server) · [Common questions](#common-questions)

## Which file?

All files are on the [**Releases**](https://github.com/nixny/poe-crew/releases) page, the newest version at the top.
Open "Assets" there. You need exactly one file:

| You have … | File |
|---|---|
| Windows 10 or 11 | `poecrew-app-windows-amd64.exe` |
| a Mac with an Apple chip (M1 or newer) | `poecrew-app-mac.dmg` |

The files ending in `.minisig` and `SHA256SUMS` are checksums and signatures. You do not need them to install.
The files with `server` in their name are for a server of your own; `poecrew-app-mac.zip` is what the Mac app fetches
for its updates.

## Windows

### 1. Download

Download `poecrew-app-windows-amd64.exe`. If your browser holds the download back because the file is not downloaded often,
keep it anyway. In Edge: click "…" at the download, then "Keep", then the small arrow next to "Delete" and "Keep anyway"
there. The big blue button deletes the file.

### 2. Start it for the first time

Double-click the file. Crew is not signed with Microsoft yet, so Windows asks the first time:

- **"Windows protected your PC"** (SmartScreen): click "More info", then "Run anyway".
- **Smart App Control blocked the file** (Windows 11 only): there is no button to allow it. If Smart App Control is on,
  Crew does not run on that PC at the moment. Do not switch the protection off just for Crew, it covers your whole PC.

Download Crew only from the Releases page above. If you want to be sure, [check the file](#how-do-i-check-the-download).

Crew installs itself at the first start, only for you and without an administrator. After that you start it in the
**start menu** under "Crew". You can delete the downloaded file.

Did you have version 2.0.0 in a folder of your own? After the update Crew moves by itself. Settings and data stay, "Start
with Windows" too. You can delete the old file. In a crew without a server Windows then
[asks about the firewall](#windows-asks-about-the-firewall) once more; click "Allow".

### 3. The assistant

It starts in English; you can choose another language on the first page. Then it leads you through everything:

1. **Microsoft WebView2:** only if it is missing on your PC, the app offers to install it. The overlay, the sound and the
   dashboard window need it.
2. **How do you play?**
   - *Crew without a server*: recommended for friends
   - *Own server*: one of you runs one and gives you an address or an access code
   - *Solo*: no crew, no internet. Good for trying the app first
3. **Who are you?** For a crew without a server you sign in with Discord.
4. **Your crew:** create one, or join with the invitation code you got.
5. **Your characters:** switch on the ones that are yours. The app counts deaths, levels and maps only for them. If you
   chose "I only watch" before, you need none. If the app finds none, it says why, and you can choose the game log
   yourself.
6. **Your build over the game:** if you have a `.build` file, a ZIP of them or a friend's code, add it here. You can also
   do that later in your profile, at your character. Without a character, or if you only watch,
   this page does not come.
7. **Cards, sound and key:** choose the place for cards and menu, and click "Test" to see and hear them. After that you
   press the keys for menu, sound and overlay once each as a try.
8. **Is this right?** Nothing is set up until you click "Yes, set it up". If you created a crew, you set up the crew
   network after that (see [Tailscale](#do-i-have-to-install-tailscale)).

### 4. In the game

Set Path of Exile 2 to **Windowed Fullscreen** in the graphics options. In real fullscreen no overlay can lie over the
game.

You can close the app's window. The app keeps running in the notification area at the bottom right and waits for the game.

| Key | What it does |
|---|---|
| Shift+F8 | overlay off and on |
| Shift+F9 | sound off and on |
| Shift+F10 | menu: volume, size, corner, dashboard |
| Shift+F6 | overview: gear, skills and passive tree of your build |
| Ctrl+C over an item | copies it (the game does that), and the item card opens in the overlay: its worth, its modifiers and the way on, to crafting or to the trade site |

On the card ↑ ↓ choose Crafting or Trade, Enter opens it, Esc closes the card. These keys belong to it only for a
moment, at most until you click into the game; copying the item again brings them back. Crafting opens the window that
is also in the app under "Tools". With a build it begins with its pieces, otherwise you look for an item. Then you
choose what you want on it, see what that costs and what you need on average, and with "Pin to the overlay" you have
it with you in the game. The card then says what to click next, what a hit looks like, how the odds stand and what is
missing; Enter opens the full plan in the window. Copy the item only when the card says so, mostly not before a hit.
Crew does not see the clicks in between, so it guesses what they cost. Next to it stands how you are doing against the
average: green below it, red above it. It shows that as long as everything is counted: for that, copy the tries
without a hit as well. The card stays until you unpin it (after copying with ↓ and Enter, or in the window) or take
something else in the window; after a restart of Crew, pin it again. For that time, Esc in the game closes the card
first, and copying brings it back. If it should not open when you copy, switch off "Item card when copying" in the app
under "Tools". If you would rather have the card on a key of its own, set one there under "Advanced"; it works only
while the game is in front.

You can set other keys in the app under "Overlay & sounds", those of the tools under "Tools".

### Update

The app looks for new versions itself, downloads them in the background and checks their signature. An update is installed
at the next start of the app, never while you play.

If you want it right away: click "Look for updates" under **Settings**. Once the new version is downloaded, right-click the
Crew icon at the bottom right, choose "Quit Crew" and start the app again.

### Remove

In the app: **Settings → Set up again → Uninstall**. The Windows settings have it too, under **Apps** at "Crew"; the app
then opens and asks you. Either way the app, its settings and all its data on this PC are deleted, and that cannot be
undone. It also signs its device out of the crew's network (Tailscale), which needs the internet. A Tailscale you
installed yourself stays. A rule in the Windows firewall stays, too. It does no harm; only an administrator can delete
it.

Your crew stays for the others. If you created it, hand it over first on the **Crew** page, otherwise nobody can manage it
afterwards.

If the app does not start any more, delete these two folders by hand. You can paste the paths into the address bar of the
Explorer:

- `%LOCALAPPDATA%\Programs\PoE Crew`, which holds the program
- `%APPDATA%\PoE Crew`, which holds settings and data

## Mac

You need macOS 13 or later and a Mac with an Apple chip. There is no download for Macs with an Intel chip.

### 1. Put the app in its place

1. Download `poecrew-app-mac.dmg` and open it with a double-click.
2. In the window that opens, drag **Crew** onto the **Applications** folder next to it.
3. Eject "Crew" in the Finder and delete the downloaded file.

If you have already started Crew from that window or from "Downloads", the app cannot update itself from there. It tells
you so in the overview: **Move now** takes it to "Applications" and starts it again.

### 2. Start it for the first time

Crew is not checked by Apple yet ("notarized"). So macOS blocks the first start, and you allow Crew once by hand:

1. **Try to start it first.** Double-click Crew in the **Applications** folder. macOS says that "Crew" was not opened and
   that Apple could not verify it is free of malware. That only means Apple does not know the app. Click **"Done"**, not
   "Move to Trash". You need this attempt: before it, the button in step 2 does not exist.
2. **Then allow it.** Open **System Settings → Privacy & Security** and scroll all the way down to "Security". It says
   "Crew" was blocked to protect your Mac. Click **"Open Anyway"** next to it. The button stays for about an hour. If it
   is missing, do step 1 again.
3. **Confirm.** macOS asks once more. Click "Open Anyway" or "Open" and enter your login password. Crew starts, from now
   on with a normal double-click.

If macOS already stops the downloaded disk image, allow it in the same way.

The buttons are named a little differently depending on the version of macOS; Apple describes it
[here](https://support.apple.com/en-us/102445).

### 3. The assistant and the game

The assistant is the same as [on Windows](#3-the-assistant), only WebView2 is not needed on a Mac. After that you find Crew
in the **menu bar** at the top: it keeps running there when you close the window, and there you quit it.

| Key | What it does |
|---|---|
| ⌘⌥O | overlay off and on |
| ⌘⌥M | sound off and on |
| ⌘⌥P | menu: volume, size, corner, dashboard |
| ⌃⌥B | overview: gear, skills and passive tree of your build |
| copy an item | the item card opens in the overlay: its worth, its modifiers and the way on, to crafting or to the trade site |

On the card ↑ ↓ choose, Enter opens what is chosen, Esc closes the card.

⌥ is the Option key. Shift+F8, F9 and F10 work as well, as long as you have not chosen keys of your own.

The app finds the game log by itself on a Mac, too. That works most reliably while Path of Exile 2 is running. If you do
not see the overlay in fullscreen, set the game to windowed.

macOS may ask whether Crew may accept incoming connections or find devices on the local network. Allow both if you play
as a crew.

### Update and remove

Updates work as [on Windows](#update), only the Crew icon is in the menu bar at the top.

To remove Crew: **Settings → Set up again → Uninstall**. The app and its data are in the Trash afterwards, small leftovers
it deletes itself. Everything is gone for good only once you empty the Trash.

If the app does not start any more, delete by hand:

- in "Applications": `Crew` and, if it is there, `Crew.app.prev` (the version before the last update)
- the folder `~/Library/Application Support/PoE Crew`, which also holds the app's log (`app.log`)
- in `~/Library` under `Caches`, `HTTPStorages`, `Preferences` and `WebKit` everything that begins with
  `io.github.nixny.poecrew`

## Your own server

You need this only if your crew wants a server that is always on. One person sets it up, everyone else only installs the
app. On a Raspberry Pi, an old PC or a rented server with Debian or Ubuntu it is one line:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

Set up Tailscale before that, and the Discord app after it. Which way fits you and how it goes step by step is in
[Run your own Crew server](README.md).

## Common questions

### The app does not find my game log

Start Path of Exile 2 once and enter an area; after that the app usually finds the log itself. If not: in the app under
**Settings → Game**, click "Choose …" next to "Game log (Client.txt)". The file is called `Client.txt` and is in the
game's `logs` folder, with Steam on Windows for example here:

```
C:\Program Files (x86)\Steam\steamapps\common\Path of Exile 2\logs\Client.txt
```

On a Mac it is this folder with Steam. The Library is hidden in the Finder; in the file window ⌘⇧G takes you there:

```
~/Library/Application Support/Steam/steamapps/common/Path of Exile 2/logs
```

### The overlay does not appear

- Is the game set to **Windowed Fullscreen** (Windows)?
- Is the overlay just hidden? Shift+F8 brings it back, on a Mac ⌘⌥O.
- Is the character in your profile? Only then are there cards for it. When the app finds a new character, it suggests it
  to you. You add it yourself.
- Cards appear for deaths, acts and special moments. Not every level-up has one.
- If WebView2 is missing (Windows), the app says so in the settings.

To test without the game: "Start overlay without the game" on the **Overview**, then show a test card under "Overlay &
sounds", "Try it out".

### I hear nothing

- Shift+F9 switches the sound off and on, on a Mac ⌘⌥M.
- Check the volume under "Overlay & sounds" and play a sound under "Try it out" there.
- Look in the Windows volume mixer whether Crew is muted or uses another device.

### Windows asks about the firewall

Click "Allow". Then your friends' news arrives at once, otherwise up to half a minute later.

If you already refused, the app shows "The others cannot reach you" after a few minutes in the crew. Click "Open
firewall" there, then "Change settings", and tick `poe crew`. In version 2.0.0 the entry is called
`poecrew-app-windows-amd64`. The note goes away as soon as somebody reaches you.

### Do I have to install Tailscale?

No. For a crew without a server the app brings its own. It asks you before switching it on.

- **You join:** you only need the invitation code and Discord.
- **You create the crew:** you need a free Tailscale account. The app leads you through the setup once, which takes about
  three minutes.

### Friends cannot get in with the invitation code

Over Tailscale somebody from the crew has to be reachable at that moment, best the one who made the code. An open app
window is not enough: without the game the app rests and keeps no connection. So they start the game or open the dashboard,
then you try again. Everyone in the crew should also have the same version.

### The overlay is too small or too big

Set the size under "Overlay & sounds". If you changed the display scale of Windows while the app was running, quit the app
and start it again.

### How do I check the download?

Every file is signed with the project's key. With [minisign](https://jedisct1.github.io/minisign/) and the matching
`.minisig` file in the same folder:

```
minisign -Vm poecrew-app-windows-amd64.exe -P RWQjKHAvr82tAIi35WSEMjfhGeRIy1Z2buRYZr94MFOBZdCODalXp25J
```

If it says "Signature and comment signature verified", the file is genuine. The app checks updates itself.

### Something else does not work

Click **Report a bug** in the app. You can send the app's log along with it. On Windows the log is also in `%APPDATA%\PoE Crew`
(`app.log`, for the overlay `window-overlay.log`). The Discord server [nixnyApps](https://discord.gg/PHszYkgMQy) answers
questions, too.

*Crew is a fan project for Path of Exile 2. Not official, not affiliated with Grinding Gear Games.*
