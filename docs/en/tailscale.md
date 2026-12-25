# Set up Tailscale (once, about 10 minutes)

Your server goes into a **private network just for your crew**. Tailscale, a free service, builds that network.
The server then has **no public address**: nobody on the internet can find it or knock on it.
Your crewmates need no Tailscale account and install nothing extra, because the Crew app has Tailscale built in.

Only you, the operator, create an account once and generate a key.

## 1. Create an account

1. Open **login.tailscale.com** and sign in with Google, Microsoft or GitHub. The free plan is enough.
2. If you already use Tailscale for other things, create **a separate account** for the crew, e.g. with another
   Google account. That keeps your crew apart from your other devices.
3. If Tailscale asks you to add a first device, you can skip that.

## 2. Set the access rules

The rules say: your crew's devices can reach the server and each other, but only on Crew's ports.

1. In the Tailscale console, click **Access controls** at the top.
2. Switch to the **JSON editor** on the right if it is not open yet.
3. Delete the whole content and replace it with this:

```json
{
  "tagOwners": {
    "tag:poecrew": ["autogroup:admin"]
  },
  "acls": [
    { "action": "accept", "src": ["tag:poecrew"], "dst": ["tag:poecrew:80,47821"] }
  ]
}
```

4. Click **Save**.

> Replace the whole content only in an account **just for the crew**. In an account you already use,
> it would delete your existing rules.

## 3. Generate a key

1. Click **Settings** at the top, then **Keys** on the left.
2. Under "Auth keys", click **Generate auth key**.
3. Set it up like this:

| Field | Setting |
|---|---|
| Description | `poecrew` |
| Reusable | **on**: your crewmates' apps join with the same key |
| Expiration | **90 days** (the maximum) |
| Ephemeral | **off** (the app disconnects while nobody plays; Tailscale deletes an ephemeral device then) |
| Tags | **on**, choose `tag:poecrew` |

4. **Generate key** → the key starts with `tskey-auth-`. **Copy it.** It is shown only once.

The key is like a password for your crew's network: never post it publicly, never paste it into a chat with strangers.

> **OAuth client (`tskey-client-…`)?** The app can use one when your crew plays **without a server**.
> For the server you need the auth key from above (`tskey-auth-…`).

## 4. What happens next

- **Installation with the script:** the script asks for the key. Paste it (it stays invisible) and press Enter.
- **Docker:** write the key as the only line into the file `secrets/tailnet_key`.

The server then writes an **access code** for the apps. Give it to your crewmates, for example in a private
Discord message. They paste it into the app and that's it.

## After 90 days

The key expires. **Everything that is already connected keeps working.** Only new crewmates can no longer get in with
the old access code. Then:

1. Generate a new key as in step 3.
2. On the server: `sudo nano /etc/poecrew/tailnet_key` → replace the old key with the new one and save.
   (Docker: replace `secrets/tailnet_key`.)
3. `sudo systemctl restart poecrew` (Docker: `docker compose -f compose.tailnet.yaml up -d`).
4. Give the new access code to **new** crewmates: `sudo cat /var/lib/poecrew/app-access.txt`.
   Anyone already connected doesn't need it. If they paste it anyway, their app simply joins again and an old device
   is left in the Tailscale console, which you can remove under **Machines**.

## If somebody stops playing

Whoever uninstalls the app signs their device out of the crew's network with it; it does not get in any more. In your
Tailscale console it stays under **Machines** as expired until you remove it there. If the computer had no internet while
uninstalling, the device is still signed in: then remove it there as well.

## If the access code gets into the wrong hands

1. In the Tailscale console, under **Settings → Keys**, **revoke** the key.
2. Under **Machines**, remove devices you don't know.
3. Generate and enter a new key as described under "After 90 days".

A stranger still can't simply get into your dashboard: they would also have to log in with Discord and know your
crew's invitation code.
