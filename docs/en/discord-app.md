# Create the Discord app

Your crew logs in with Discord. For that your server needs its own free "Discord application".
It only reads the Discord ID, name and avatar. It never reads your email address or your messages.

## 1. Create the application

1. Open **discord.com/developers/applications** and log in with your Discord account.
2. **"New Application"** → name it `Crew` (or your crew's name) → accept the terms → **Create**.
3. On the left, click **OAuth2**.
4. Copy the **Client ID** and keep it for a moment.
5. At **Client Secret** click **"Reset Secret"** → copy it. It is shown only once.
   It works like a password: never share it, never paste it into a chat.
6. Under **Redirects** → **"Add Redirect"** → enter the **Discord redirect URL** the installer showed you
   → **Save Changes**. It is:
   - in the private Tailscale network (default): `http://127.0.0.1:47822/auth/callback`
   - with Funnel or your own domain: `https://<your-address>/auth/callback`

## 2. Put it into the server

**Script installation** (Hetzner, Pi, PC). Logged in to the server, first open the settings:

```
sudo nano /etc/poecrew/poecrew.env
```

Put your client ID after `POECREW_DISCORD_ID=`, then save with Ctrl+O, Enter, Ctrl+X.

Then store the secret. Paste only the secret, then save the same way:

```
sudo nano /etc/poecrew/discord_secret
```

Finally, restart the server:

```
sudo systemctl restart poecrew
```

**Docker:**
- The client ID goes into `.env`.
- The secret goes into `secrets/discord_secret`.
- Then run `docker compose -f compose.tailnet.yaml up -d` in the folder (or your compose file).

## 3. Make yourself the operator

Your server is closed: only operators can create a crew, everyone else joins your crew with its invitation code.
To become the operator:

1. Open the Crew app and paste the access code (with Funnel or a domain: enter your address in the app)
   → **"Log in with Discord"** → approve.
2. The next step, **"Your crew"**, says that only the operator creates crews here. Below that is **"Your Discord ID"**.
   Copy the number. Only you can see it.
3. Paste it after `POECREW_OPERATORS=` in `/etc/poecrew/poecrew.env` (Docker: in `.env`) and save.
4. Restart the server: `sudo systemctl restart poecrew` (Docker: `docker compose -f compose.tailnet.yaml up -d`).

Separate several operators with commas. While `POECREW_OPERATORS` is empty, nobody can create a crew.

## 4. Create your crew

Reload the page → **Create crew**. Your friends get the **access code** for the app and the crew's **invitation code**
from you, both only privately, for example as a Discord direct message.

If everyone on your server should be able to create their own crew, set `POECREW_CREW_CREATE=anyone`.
That makes it an open server: think it over and read [Duties as an operator](duties.md) first.
