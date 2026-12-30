# Your duties as operator

*This is not legal advice, only an orientation, written with Germany/EU in mind. Other countries have other rules.
If you are unsure, ask someone who knows.*

## If you host only for your friends

That is the normal case for Crew. Your crew is private:
- Only people who get the invitation code from you can get in.
- There are no public pages. In the private Tailscale network (default) the server doesn't even have a public address.
- Nobody pays anything.

- **Imprint (legal notice):** Usually not needed in Germany. The obligation applies to business-like services,
  not to something you run privately for your circle of friends.
- **Data protection (GDPR):** There is an exception for purely personal use. Whether a group of friends falls under it
  is not entirely clear, so simply do it properly:
  - **Tell your crew what is stored.** That is the Discord ID, name and avatar, characters and game events
    (levels, deaths, areas). Everything else is in the [privacy policy](privacy.md), the same text is in the app.
    Your server keeps no problem reports: the app sends them straight to the app's
    developer, so you never see them and need not look after them.
  - **Delete on request.** Everyone can choose "Delete account for good" in the profile. It deletes immediately.
  - **Keep the server updated** (see [Running it](operation.md)).
  - **Keep credentials to yourself:** Discord secret, Tailscale key, SSH key, backups.
    Only your crew gets the access code for the apps, and only privately.
- **Services you use:** Hetzner (server), Tailscale (access) and Discord (login) process data for technical reasons.
  At Hetzner you can sign a data processing agreement in your account. It doesn't hurt.
  The app loads the profile pictures of players without a picture of their own straight from Discord, and Discord sees
  the IP address of whoever looks at them.
  The trailer in the dashboard comes from YouTube. Only those who play it load it there and show YouTube their IP address.
- **Your own sounds and pictures:** only upload what you are allowed to use, e.g. made by yourself or freely licensed.
  You are responsible for content on your server. If you stream with the overlay, strangers hear and see it too: well-known
  songs and film scenes need the rights holders' permission for that.
- **GIFs from Giphy:** the crew keeps only which GIF it is. Every player's app loads it straight from Giphy when it is
  shown, and Giphy sees that player's IP address. Tell your crew before you add any.

## A crew without a server that syncs over Discord

A crew without a server can use a channel on your Discord server as a meeting point, in addition to Tailscale or,
as a stopgap, without it. For that you enter a webhook of this channel in the app.
- **What lies there:** the crew's data (names, characters, game events, own sounds and pictures), encrypted.
  Discord sees encrypted files only. The key is part of the invitation code.
- **Who can read along:** everyone who has the invitation code. Give it to your crew only, and privately.
- **Tell your crew:** with this way their data lies encrypted at Discord, not only on your PCs.
- **After removing someone** the crew moves to a new place by itself. But the removed player still knows the
  webhook address and could delete messages there. To be quite sure, use a new webhook.
- **Cleaning up:** if you delete the channel or the webhook in Discord, everything there is gone.

## If your server becomes public

Public means: strangers can join, you advertise the server, or you charge money for it.
Then you usually need an **imprint** and a **privacy policy**, and for uploads a **way to report and remove content**.
Crew is not set up for that by default. Get advice in that case.

## Grinding Gear Games' rules

Crew reads the game's log file, a copied item when you copy one in the game or press the key for it, and your build files. It draws an overlay
on top of the game.
It does not interfere with the game and automates nothing.
*Not official, not affiliated with Grinding Gear Games.*
