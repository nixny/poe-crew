# Security

Crew runs on your own computer and, if you use one, on a crew server you or a friend operates. If you find a way to
read or change another player's data, to run code on someone's computer, or to get around a crew's invitation, please
tell us before you tell the world.

## How to report

- Preferred: GitHub's private report, on this repository under **Security → Report a vulnerability**.
- Or write to the developer on the project's Discord: https://discord.gg/PHszYkgMQy (ask for a private channel first,
  do not post details in a public one).

Please include the version (shown in the app's side bar and in the dashboard's footer), your system, what you did and
what happened. A short description is enough to start; we ask if we need more.

## What to expect

This is a hobby project of one developer. Reports are read, usually within a few days, and answered. A confirmed
problem is fixed in the next release; the release notes name it once a fix is out, and the reporter if they want to be
named.

## Supported versions

Only the newest release gets fixes. The app updates itself and checks every update's signature before installing it.

## Out of scope

- Somebody who already has the invitation code of a crew is a member of that crew: what members can see and do is by
  design. A creator can remove a member and renew the code. (A member who can block the crew for the others, or change
  what another player's app signed, is a problem we want to hear about.)
- The operator of a crew server can read what that server stores. Run your own server if you do not trust one.
- Problems that need access to the player's own computer account.

## Keep to yourself

Never post an invitation code, an access code, a Tailscale key, a Discord webhook address or the app's settings file
anywhere public. If an invitation code got out, renew the invitation in the app: the old codes stop counting at once.
Keys and webhooks can be deleted at Tailscale and Discord.

---

**Auf Deutsch:** Eine Lücke gefunden? Bitte kein öffentliches Issue, sondern vertraulich auf GitHub unter *Security →
Report a vulnerability* oder an den Entwickler auf Discord. Einladungscode, Zugangscode, Tailscale-Schlüssel,
Discord-Webhook und die Einstellungsdatei der App gehören nie an einen öffentlichen Ort. Ist ein Einladungscode
herausgekommen, erneuere die Einladung in der App: Die alten Codes gelten dann sofort nicht mehr.
