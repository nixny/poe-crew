# Server at home: Raspberry Pi, old PC or NAS

The device has to run while you play, ideally all the time. Your home internet address stays hidden and you
don't change anything on your router: access goes through your private Tailscale network.
Done before: [Set up Tailscale](tailscale.md). Have the key (`tskey-auth-…`) ready.

## Raspberry Pi or old PC (with the script)

### Prepare a Raspberry Pi

You need a Raspberry Pi 4 or 5 and a good microSD card or SSD.

1. On your PC install the **Raspberry Pi Imager** (raspberrypi.com/software).
2. Choose your device, operating system **Raspberry Pi OS Lite (64-bit)**, and the SD card as target.
3. Under "Edit settings" set the following, then write the card:
   - user name and password
   - Wi-Fi (or use a network cable later)
   - under "Services": **enable SSH**
4. Put the card into the Pi, power it on, wait two minutes.

### Prepare an old PC

1. Install **Ubuntu Server 24.04** or **Debian 12**, both 64-bit.
2. During setup tick "OpenSSH server".
3. In the BIOS enable "power on after power loss" if it exists.

### Log in and install

From your PC, in PowerShell (Windows) or Terminal (macOS). Use your user name instead of `pi`, and the device name or
the IP address from your router instead of `raspberrypi.local`:

```
ssh pi@raspberrypi.local
```

Then this one command:

```
curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
```

- The script asks for your **Tailscale key**: paste it (it stays invisible) and press Enter.
- At the end it tells you how to show the **access code** for the apps, and the **Discord redirect URL**.

Continue with [Create the Discord app](discord-app.md). Show the access code like this and send it to your
crewmates privately:

```
sudo cat /var/lib/poecrew/app-access.txt
```

> **Does the device already run Tailscale?** That's fine. Crew brings its own Tailscale and changes nothing
> about the existing one.

If you want a public address instead of the private network (joining without an access code, viewer links
also on devices without the Crew app): install with `--funnel`,
see [Hetzner → Other variants](hetzner.md#other-variants).

## NAS with Docker

Works on Synology (Container Manager), Unraid, QNAP and any machine with Docker Compose.

1. [Set up Tailscale](tailscale.md) and copy the key.
2. On the NAS create a folder `poecrew`. Copy these files from the project (github.com/nixny/poe-crew, folder `docker`) into it:
   - `compose.tailnet.yaml`
   - `.env.tailnet.example`, renamed to `.env`
3. Open `.env` and enter the Discord values, see [Discord app](discord-app.md).
4. Create a subfolder `secrets` with two files of one line each:
   - `tailnet_key` with the Tailscale key
   - `discord_secret` with the Discord client secret

   Then, on the command line: `chmod 700 secrets && chmod 644 secrets/*`. The server in the container must be able
   to read the files; the folder itself stays private.
5. Start it:
   - **Synology:** Container Manager → Project → Create → choose the folder, file `compose.tailnet.yaml`.
   - **Otherwise:** run `docker compose -f compose.tailnet.yaml up -d` in the folder.
6. Fetch the access code for the apps and send it to your crewmates privately. Delete the copy afterwards:

   ```
   docker compose -f compose.tailnet.yaml cp poecrew:/data/app-access.txt ./app-access.txt
   ```

Public address instead of the private network: `compose.funnel.yaml` with `serve.json` and `.env.funnel.example`.
The steps are at the top of that file.

## What about Windows as the server?

It works with Docker Desktop and the same `compose.tailnet.yaml`, or by starting the Crew app with `--server`
(the same `POECREW_…` settings as environment variables), but we don't recommend it:
the PC has to stay on all the time, and Windows updates restart it.
