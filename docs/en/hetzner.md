# Rent and set up a server at Hetzner

Takes about 20 minutes. You need a computer with Windows, macOS or Linux.
Done before: [Set up Tailscale](tailscale.md). Have the key (`tskey-auth-…`) ready.

## 1. Create a Hetzner account

1. Sign up at **hetzner.com/cloud**. New accounts get checked; that can take a moment.
2. In the **Cloud Console** click **"New project"**, name it e.g. `poe-crew`.

## 2. Create an SSH key (once)

With this key you log in to the server securely, without a password.

- **Windows:** Start menu → open "PowerShell".
- **macOS:** Applications → Utilities → "Terminal".

Type this and press Enter for every question:

```
ssh-keygen -t ed25519
```

Show the public part and copy it:

```
type $env:USERPROFILE\.ssh\id_ed25519.pub      # Windows
cat ~/.ssh/id_ed25519.pub                      # macOS / Linux
```

## 3. Create the server

In the project click **"Add server"**:

| Field | Choice |
|---|---|
| Location | Nuremberg or Falkenstein (Germany), or one close to your crew |
| Image | **Ubuntu 24.04** |
| Type | the smallest "Shared vCPU", e.g. **CAX11** (Arm) or **CX22** (x86). Either is plenty for one crew. |
| Networking | keep IPv4 and IPv6 on |
| SSH keys | **"Add SSH key"** → paste the copied text |
| Firewalls | "Create firewall" → allow only **inbound SSH (port 22)**. Nothing else is needed, because Tailscale needs no open ports. |
| Backups | optional (20 % extra). Our own backup is described in [Running it](operation.md#backup). |
| Name | `poecrew` |

Click **"Create & Buy now"**. After a minute you see the server's **IPv4 address**, e.g. `203.0.113.10`.

## 4. Log in to the server

In PowerShell or Terminal (use your address):

```
ssh root@203.0.113.10
```

Answer "Are you sure you want to continue connecting?" with `yes`.

## 5. Install Crew

Paste this one command:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

The script asks for your **Tailscale key**. Paste it (right-click, or Ctrl+Shift+V) and press Enter.
The key stays invisible while you paste it; that is how it should be.

At the end the script shows:
- how to display the **access code** for the apps,
- the **Discord redirect URL** `http://127.0.0.1:47822/auth/callback`.

## 6. Connect the Discord app

Continue with [Create the Discord app](discord-app.md). After that your server is ready.

## 7. Tell your crew

Show the access code:

```
sudo cat /var/lib/poecrew/app-access.txt
```

Copy it and send it to your crewmates **privately**, e.g. as a Discord direct message. It contains your Tailscale key.
Your crewmates install the Crew app and paste the access code on first start.

---

## Other variants

**Public address through Tailscale Funnel.** The server gets the address `https://poecrew.<your-tailnet>.ts.net`.
Your crewmates connect their app to it without an access code. Viewer links also work on devices without the
Crew app. OBS on the same PC as the app doesn't need this. The dashboard still opens from the app. In return, the server is reachable from the internet. Install with:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash -s -- --funnel
```

A Tailscale link to sign in appears, and the first time a link "enable Funnel". Open both and confirm. At the end
the script shows your address. Your crewmates enter the address in the app instead of an access code.

**Own domain** (advanced): point the domain's DNS at the server's address,
open ports 80 and 443 in the Hetzner firewall, and install like this:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash -s -- --domain crew.example.org
```
