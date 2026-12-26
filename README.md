<p align="center"><img src="docs/img/crew-kopf.png" alt="Crew – for Path of Exile 2" width="720"></p>

<p align="center"><b>English</b> · <a href="README.de.md">Deutsch</a></p>

<!-- The download links and the line under them name the version (search for it on this page): change all of them at every release. -->
<h2 align="center">
  <a href="https://github.com/nixny/poe-crew/releases/download/v2.0.0-test.6/poecrew-app-windows-amd64.exe">⬇ Download for Windows</a>
  &nbsp;·&nbsp;
  <a href="https://github.com/nixny/poe-crew/releases/download/v2.0.0-test.6/poecrew-app-mac.dmg">⬇ Download for Mac</a>
</h2>
<p align="center">Version 2.0.0-test.6 · <a href="docs/en/install.md">Help with installing</a> · <a href="https://github.com/nixny/poe-crew/releases">All files and older versions</a></p>

# Crew – for Path of Exile 2

A companion for friends who play Path of Exile 2 together: when one of you dies, levels up, finishes an act or a map,
everybody sees a card in an overlay over the game and hears it. A dashboard keeps the numbers: campaign, endgame,
curiosities, crowns, titles.

**Unofficial fan project, not affiliated with or endorsed by Grinding Gear Games.** Licence: AGPL-3.0, see
[`LICENSE`](LICENSE). The app speaks English and German.

<p align="center"><a href="https://youtu.be/ClTa8K4Riq4"><img src="docs/img/crew-trailer.jpg" alt="Watch the trailer on YouTube" width="640"></a></p>
<p align="center"><a href="https://youtu.be/ClTa8K4Riq4">Watch the trailer on YouTube</a></p>

## Download

Click the file for your computer, it downloads right away. All files of every version are on the
**[Releases](https://github.com/nixny/poe-crew/releases)** page.

| For | Download | Help |
|---|---|---|
| **Windows 10 / 11** | [`poecrew-app-windows-amd64.exe`](https://github.com/nixny/poe-crew/releases/download/v2.0.0-test.6/poecrew-app-windows-amd64.exe) | [Install on Windows](docs/en/install.md#windows) |
| **macOS 13 or later**, Apple chip (M1 or newer) | [`poecrew-app-mac.dmg`](https://github.com/nixny/poe-crew/releases/download/v2.0.0-test.6/poecrew-app-mac.dmg) | [Install on a Mac](docs/en/install.md#mac) |
| **A crew server of your own** (Linux, Raspberry Pi, NAS) | one command, see below | [Server guides](docs/en/README.md) |

Most crews need **only the app**. A server is an option, not a requirement.

### Windows in five steps

1. Download `poecrew-app-windows-amd64.exe` with the link at the top of this page and put it into a folder where it can stay, for
   example `C:\Games\Crew`. Do not leave it in "Downloads".
2. Double-click it. If Windows says "Windows protected your PC", choose **More info**, then **Run anyway**. The app is
   not signed with a paid certificate, so this message can appear once.
3. An assistant leads through the rest: language, how you play (a crew, a server, alone), your characters, a test of
   the overlay.
4. Set Path of Exile 2 to **Windowed Fullscreen**, otherwise the overlay cannot lie over the game.
5. Play. The app sits in the notification area and rests while the game is not running.

Keys in the game: `Shift+F8` overlay off and on, `Shift+F9` sound off and on, `Shift+F10` menu (volume, size, corner,
open the dashboard). All three can be changed in the app.

Something does not work? The [install guide](docs/en/install.md) has the common questions: game log not found, no
sound, no overlay, the firewall question.

### Mac

Download `poecrew-app-mac.dmg`, open it and drag **Crew** onto "Applications". If the app is started from somewhere
else, its overview offers "Move now". The first start needs one extra
step because the app is not notarised by Apple: [Install on a Mac](docs/en/install.md#mac).

### A crew server of your own

Only if your crew wants one. On Debian, Ubuntu or Raspberry Pi OS:

```sh
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash -s -- --version v2.0.0-test.4
```

While there are only test versions the command names the version; the newest one is on the
[Releases](https://github.com/nixny/poe-crew/releases) page. The server joins a private Tailscale network for your crew and has no public address. Which way fits (a rented
server, a device at home, a NAS with Docker) and what comes before and after: [`docs/en`](docs/en/README.md),
[`docs/de`](docs/de/README.md).

### Updates

The app updates itself. It installs an update only after checking its signature, and goes back to the version before
if the new one does not start.

## What it does

- **Overlay**: cards for deaths, death streaks, level-ups, acts, maps without a death, best times, titles. With the
  app's own sounds, or with the sounds, songs and animated pictures your crew adds itself. The app ships none of those.
- **Dashboard**: campaign and endgame per player (times, deaths, maps per hour, the log of map runs), what happened on
  the side, crowns for the best of each kind, over a hundred titles to collect, a profile per player.
- **For streams**: a read-only OBS page and a viewer link.
- **German and English**, further languages by adding a language file.

## Three ways to play

| Way | What you need |
|---|---|
| **A crew without a server** | Only the app. The apps keep a copy of the crew each and sync directly. One player creates the crew and hands out an invitation code. The connection runs through a private Tailscale network built into the app (one free Tailscale account, the creator's), or as a slower stopgap through a webhook in a Discord channel. |
| **A crew server of your own** | One of you runs a small server (a rented one, a Raspberry Pi, a NAS). Guides: [`docs/en`](docs/en/README.md), [`docs/de`](docs/de/README.md). |
| **Alone** | Only the app. It runs a private server on your own computer. |

## How it gets its data

Crew reads the game's own log file (`Client.txt`) and nothing else. It does not read the game's memory, does not
change the game and sends nothing to anyone but your crew. While the game is not running the app is at rest: no
connection, no overlay window.

## Who made it, and how much work it was

Crew is a project by nixny: the ideas, structure and planning, UX design, testing, the decisions, and the idea and
direction of the trailer. Claude, the AI by Anthropic, wrote the code. Nothing about that is a secret, so here are the
numbers; the app shows them as well when you click its logo.

<p align="center"><img src="docs/img/crew-zahlen.png" alt="Crew in numbers, as of December 24, 2026: about 68 hours of work on 13 days, about 265 new wishes, 470 decisions and 520 corrections, 1,501 prompts with 30,524 words, 200 pictures. Hours, wishes, decisions and corrections are estimates." width="760"></p>

## Questions, problems, security

- Help with installing: [`docs/en/install.md`](docs/en/install.md), [`docs/de/installieren.md`](docs/de/installieren.md).
- Something does not work: the app has "Report a bug"; or open an issue here.
- Talk to the developer: Discord server [nixnyApps](https://discord.gg/PHszYkgMQy).
- A security problem: see [`SECURITY.md`](SECURITY.md).
- Fonts, icons and libraries: see [`CREDITS.md`](CREDITS.md).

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
- Updates: a release is signed with minisign; the app checks every 6 hours while it is awake, verifies the download in
  the background, installs at the next start and rolls back after two failed starts.

## Run locally

```sh
POECREW_DEV_LOGIN=1 POECREW_DATA=/tmp/poecrew-data go run ./cmd/poecrew-server
# open http://127.0.0.1:8090 and use "Test login"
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
