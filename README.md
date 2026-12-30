<p align="center"><img src="docs/img/crew-kopf.png" alt="Crew – for Path of Exile 2" width="720"></p>

<p align="center"><b>English</b> · <a href="README.de.md">Deutsch</a></p>

<p align="center"><b>Overlay and dashboard for friends who play Path of Exile 2 together.</b></p>

<!-- The two download links and the line under them name the version (search for it on this page): change all of them at every release. -->
<p align="center">
  <a href="https://github.com/nixny/poe-crew/releases/download/v2.1.0/poecrew-app-windows-amd64.exe"><img src="docs/img/dl-windows.png" alt="Download for Windows 10 and 11" width="350"></a>
  <a href="https://github.com/nixny/poe-crew/releases/download/v2.1.0/poecrew-app-mac.dmg"><img src="docs/img/dl-mac.png" alt="Download for Mac: macOS 13 or later, Apple chip" width="350"></a>
</p>
<p align="center">Version 2.1.0 · <a href="#install">How to install it</a> · <a href="https://github.com/nixny/poe-crew/releases">All files and older versions</a></p>

<p align="center"><a href="https://youtu.be/ClTa8K4Riq4"><img src="docs/img/crew-trailer.jpg" alt="Watch the trailer on YouTube" width="640"></a></p>

When one of you dies, levels up, finishes an act or a map, everybody sees a card over the game and hears it. A dashboard
keeps the numbers: campaign, endgame, curiosities, crowns, titles. The app speaks English and German.

**Unofficial fan project, not affiliated with or endorsed by Grinding Gear Games.**

## Install

Each of you installs only the app. You do not need a server.

### Windows

1. **Download:** Click "Download for Windows" at the top. If your browser holds the download back because the file is
   not downloaded often, keep it anyway ([step by step](docs/en/install.md#windows)).
2. **Start:** Double-click it. If Windows says "Windows protected your PC", choose **More info**, then **Run anyway**.
   The app is not signed with a paid certificate, so this message can appear once. Crew installs itself and is in the
   start menu from then on. You can delete the downloaded file.
3. **Set up:** An assistant leads through the rest.
4. **Play:** Set Path of Exile 2 to **Windowed Fullscreen**, otherwise the overlay cannot lie over the game. The app sits
   in the notification area and rests while the game is not running.

Keys in the game: `Shift+F8` overlay, `Shift+F9` sound, `Shift+F10` menu, `Shift+F6` your build.
Copy an item with `Ctrl+C`, and the item card opens in the overlay: its worth, its modifiers and the way to the trade site. Crafting starts in the app and can be pinned to the overlay. All keys can be changed in the app.

### Mac

1. **Download:** Click "Download for Mac" at the top, open the file and drag **Crew** onto "Applications".
2. **Start:** Double-click Crew in "Applications". The first time macOS blocks the app, because Apple has not checked it.
   Click **Done**, not "Move to Trash". Only then does **System Settings → Privacy & Security** show the button
   **Open Anyway** at the very bottom. Click it, click **Open Anyway** (or **Open**) once more when macOS asks, and enter
   your password ([step by step](docs/en/install.md#mac)).
3. **Set up and play:** An assistant leads through the rest. After that you find Crew in the menu bar.

### Something does not work?

The [install guide](docs/en/install.md) has the common questions: game log not found, no sound, no overlay, the firewall
question.

The app updates itself. It installs an update only after checking its signature, and goes back to the version before if
the new one does not start.

## What it does

- **Overlay**: cards for deaths, death streaks, level-ups, acts, maps without a death, best times, titles. The app
  comes with a starter pack of free sounds, songs and animated pictures; your crew keeps what it likes and adds its own.
- **Dashboard**: campaign and endgame per player (times, deaths, maps per hour, the log of map runs), what happened on
  the side, crowns for the best of each kind, over a hundred titles to collect, a profile per player.
- **Tools**: your build over the game (gear, skills, passive tree), prices of the currency
  exchange, what a copied item is worth, and your status in Discord if you want it.
- **What was before the app**: it reads the game's log along from the day it is set up, and once more from its
  beginning for the deaths and level-ups of your characters ("Read log again" in the settings). The log only knows
  what is still in the file: after a new installation, on another PC or once the file was deleted, the rest is
  missing. Then `/deaths` in the game's chat gives the sure number, and play time only ever comes from `/played`.
- **For streams**: a read-only OBS page and a viewer link.
- **German and English**, further languages by adding a language file.

## Three ways to play

- **A crew without a server**, the simplest way: one player creates the crew and hands out an invitation code. The apps
  sync directly and keep a copy each. The connection runs through a private Tailscale network built into the app (one
  free Tailscale account, the creator's), or as a slower stopgap through a webhook in a Discord channel.
- **A crew server of your own:** one of you runs a small server, see [below](#a-crew-server-of-your-own).
- **Alone:** the app runs a private server on your own computer.

## A crew server of your own

Only if your crew wants one. On Debian, Ubuntu or Raspberry Pi OS:

```sh
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

The server joins a private Tailscale network for your
crew and has no public address. Which way fits (a rented server, a device at home, a NAS with Docker) and what comes
before and after: [`docs/en`](docs/en/README.md).

## How it gets its data

Crew reads the game's own log file (`Client.txt`). It does not read the game's memory, does not change the game and
sends your game data to nobody but your crew.

The tools do a little more, and only when you use them: they read an item from the clipboard when you copy one in
the game (you can switch that off) or press the key, and your build files. Prices come from Grinding Gear Games and
poe2scout.com, pictures from GitHub. The Discord status is off until you switch it on; it then shows class, level, area and playing time.

If your crew's pools hold GIFs from Giphy, every app loads these pictures directly from there. Giphy then sees the IP
address, as any website does. While the game is not running the app is at rest: no connection, no overlay window.

## Who made it, and how much work it was

Crew is a project by nixny: the ideas, structure and planning, UX design, testing, the decisions, and the idea and
direction of the trailer. nixny trained in IT, before the AI era, and in design. Claude, the AI by Anthropic, wrote the
code: alongside a day job, there would be no time for a project like this otherwise. Nothing about that is a secret, so
here are the numbers; the app shows them as well when you click its logo.

<p align="center"><img src="docs/img/crew-zahlen.png" alt="Crew in numbers, as of December 29, 2026: about 87 hours of work on 18 days, about 335 new wishes, 630 decisions and 625 corrections, 1,889 prompts with 36,559 words, 258 pictures. Hours, wishes, decisions and corrections are estimates." width="760"></p>

## Questions, problems, security

- Help with installing: [`docs/en/install.md`](docs/en/install.md), [`docs/de/installieren.md`](docs/de/installieren.md).
- Something does not work: the app has "Report a bug"; or open an issue here.
- Talk to the developer: Discord server [nixnyApps](https://discord.gg/PHszYkgMQy).
- A security problem: see [`SECURITY.md`](SECURITY.md).
- Licence: AGPL-3.0, see [`LICENSE`](LICENSE). Fonts, icons and libraries: see [`CREDITS.md`](CREDITS.md).

---

The rest of this page is for people who want to read or change the code.

## How it is built

Everything is Go and plain JavaScript, no framework and no build step for the pages.

- `server/`, `cmd/poecrew-server`: the crew server. Login with Discord only (OAuth, `identify` scope), crews with
  roles, invitation codes, hand-over and removal, media uploads with type and length checks and quotas, bug reports to
  the operator, a minimum app version. All settings are environment variables (`server/config.go`). By default only
  operators create crews, everyone joins with a code.
- `app/core`, `app/desktop`: the app. Its pages are served on 127.0.0.1 only, protected by a secret made at every
  start and a check of the Host header. On Windows the window and the overlay run in WebView2, each in its own
  process; on macOS in a native web view. It finds the game's log by itself, follows it and numbers what it sends, so
  nothing counts twice.
- `p2p/`: the crew without a server. Every entry is signed by its author (Ed25519) and travels through any member;
  the crew's document is a chain signed by the creator; invitations work while the creator is offline; removals fix
  the last entry kept, so every copy ends up the same. Only members reach `/p2p/v1/…`, with signed requests.
- `tailnet/`: Tailscale built in (tsnet). The app can be its own device in the crew's tailnet, and a server can live
  in a tailnet only, with no public address.
- Meeting point on Discord (`p2p/meet*.go`): a webhook in a channel of the creator's own Discord server. What lies
  there is encrypted with a key from the invitation code; Discord sees ciphertext. The webhook's address is treated
  like a password.
- `gameplay/`, `triggers/`, `crewstate/`, `titles/`: what counts as an act, a map run or a streak, which card, sound
  and line an event gets, and the numbers of the dashboard.
- Updates: a release is signed with minisign; the app checks when it is opened and every 6 hours while it is awake, verifies the download in
  the background, installs at the next start and rolls back after two failed starts.

## Run locally

```sh
POECREW_DATA=/tmp/poecrew-data go run ./tools/testserver
# open http://127.0.0.1:8090: a name on the page is enough
```

All settings are environment variables, listed at the top of `server/config.go`. Nothing is hard-coded, so the same
program runs on the public server, on a crew's own server and on a laptop. Packaging lives in `docker/` and `install/`; the guides for running a server are in `docs/`.

## Tests

```sh
go vet ./... && go test ./...
```

The tests cover crew isolation, every role rule, hand-over, deletion and restore, cleanup, invites, access codes,
uploads with length checks, CSRF protection, the app version check and persistence. `lang_test.go` checks that every
text key, error code and media slot exists in every language with the same placeholders.

## Design rules for contributors

- Code and comments in English. User-facing text only in `lang/*.json`; the server sends error codes, never prose.
- Crew data is only ever reached through the logged-in account's crew. Never trust a crew ID from the client.
- Standard library wherever it does the job. The few external modules are in `go.mod`: Tailscale for the built-in
  network, the WebView2 binding for the window on Windows, and what those need.
- State-changing requests need the `X-PoeCrew: 1` header (CSRF protection); the dashboard's `api()` helper sends it.
