# Run your own Crew server (Crew – for Path of Exile 2)

> **You only want to play along?** Then you need nothing but the app: [Install Crew](install.md). A crew works without a
> server, too.

Crew needs a small server that your crew's apps connect to. You run it yourself.
One person per crew is enough, everyone else only installs the app.

**You don't need a domain, you don't touch your router, and you don't set up HTTPS.** The server goes into a
**private Tailscale network just for your crew** and has no public address. Only you need a free Tailscale account.
Your crewmates paste an access code into the app, nothing more.

## Which way fits you?

| You have … | Way | Cost | Guide |
|---|---|---|---|
| nothing suitable at home, want it easy | rented server at Hetzner | from about €4–5 a month | [Hetzner](hetzner.md) |
| a Raspberry Pi (4 or 5) or an old PC that can stay on | device at home, with the script | power | [At home](home.md) |
| a NAS with Docker (Synology, Unraid, QNAP …) | device at home, with Docker | power | [At home](home.md#nas-with-docker) |

First, for everyone: [Set up Tailscale](tailscale.md) (account, rules, key).
Then, for everyone: [Create the Discord app](discord-app.md) so your crew can log in with Discord.

**Dashboard in a browser or on your phone?** The dashboard always opens from the Crew app on the PC, in every variant.
Only the app talks to the server. You need the **Funnel** variant (public address, see
[Hetzner](hetzner.md#other-variants)) only if your crewmates should join without an access code, or if viewer links
should work on other devices. OBS on the same PC as the app works in every variant.

Read once: [Your duties as operator](duties.md) · [Privacy policy](privacy.md) · [Running it: updates, backup, removal](operation.md)

## What the server needs

- 64-bit Linux (Debian, Ubuntu or Raspberry Pi OS) or Docker
- about 100 MB of memory and up to 500 MB of disk for one crew
- it has to run while you play. Ideally it runs all the time.

## Help

If something doesn't work, check [Running it → Problems](operation.md#problems) first. Questions for the developer: Discord server [nixnyApps](https://discord.gg/PHszYkgMQy).
Ask questions on GitHub under "Issues" (github.com/nixny/poe-crew).

*Crew is a fan project for Path of Exile 2. Not official, not affiliated with Grinding Gear Games.*
