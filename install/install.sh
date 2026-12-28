#!/usr/bin/env bash
# Crew server – one-command installer for Debian, Ubuntu and Raspberry Pi OS.
#
#   curl -fsSL https://raw.githubusercontent.com/nixny/poe-crew/main/install/install.sh | sudo bash
#
# Default: the server joins your crew's private Tailscale network (built into the server, nothing else to install)
# and has NO public address at all. The installer asks for a Tailscale auth key (see the guide "Tailscale").
# Your players paste the access code the server writes into their app; they need no Tailscale account.
#
# Options:
#   --funnel                    instead: a public address https://poecrew.<your-tailnet>.ts.net (Tailscale Funnel),
#                               for crews that want to open the dashboard in any browser (phone, OBS)
#   --domain crew.example.org   instead: your own domain with Caddy (server needs ports 80/443 open, DNS pointing at it)
#   --local                     no outside access at all (testing, LAN only): http://127.0.0.1:8090
#   --port 8091                 local port of the server (default 8090; kept on updates)
#   --binary <file>             install this server program instead of downloading the latest release
#   --version vX.Y.Z            download this release instead of the latest
#   --uninstall [--purge-data]  remove everything again (data is kept unless --purge-data)
#
# What it touches (and nothing else): user "poecrew", /opt/poecrew, /etc/poecrew, /var/lib/poecrew,
# the systemd service "poecrew", and – with --funnel or --domain – Tailscale or Caddy.
# Run it again to update; settings and data are kept.
set -euo pipefail

REPO="nixny/poe-crew"
# Public key of the release signature (minisign, see .github/SIGNING.md). Downloads are refused while empty.
MINISIGN_PUBKEY="RWQjKHAvr82tAIi35WSEMjfhGeRIy1Z2buRYZr94MFOBZdCODalXp25J"
LISTEN="127.0.0.1:8090"; PORT=""
TS_HOST="poecrew"

MODE="tailnet"; DOMAIN=""; BINARY=""; VERSION=""; UNINSTALL=0; PURGE=0
die() { printf '\n\033[1;31mERROR:\033[0m %s\n' "$*" >&2; exit 1; }
say() { printf '\033[1;36m==>\033[0m %s\n' "$*"; }

while [ $# -gt 0 ]; do
	case "$1" in
	--funnel) MODE="funnel"; shift ;;
	--domain) MODE="domain"; DOMAIN="${2:-}"; shift 2 ;;
	--local) MODE="local"; shift ;;
	--port) PORT="${2:-}"; shift 2 ;;
	--binary) BINARY="${2:-}"; shift 2 ;;
	--version) VERSION="${2:-}"; shift 2 ;;
	--uninstall) UNINSTALL=1; shift ;;
	--purge-data) PURGE=1; shift ;;
	-h|--help) sed -n '2,23p' "$0" 2>/dev/null || true; exit 0 ;;
	*) die "unknown option: $1" ;;
	esac
done

[ "$(id -u)" = 0 ] || die "please run with sudo"
command -v systemctl >/dev/null || die "this system has no systemd; use the Docker setup instead (see docs)"

# ================================================================ uninstall
if [ "$UNINSTALL" = 1 ]; then
	say "removing the Crew service"
	systemctl disable --now poecrew 2>/dev/null || true
	rm -f /etc/systemd/system/poecrew.service; systemctl daemon-reload
	if [ -f /etc/poecrew/mode ] && [ "$(cat /etc/poecrew/mode)" = funnel ] && command -v tailscale >/dev/null; then
		say "switching off Tailscale Funnel for Crew (Tailscale itself stays installed; 'tailscale logout' to sign out)"
		tailscale funnel --https=443 off 2>/dev/null || tailscale serve reset 2>/dev/null || true
	fi
	if [ -f /etc/caddy/poecrew.Caddyfile ]; then
		rm -f /etc/caddy/poecrew.Caddyfile
		sed -i '\#^import /etc/caddy/poecrew.Caddyfile$#d' /etc/caddy/Caddyfile 2>/dev/null || true
		systemctl reload caddy 2>/dev/null || true
	fi
	if [ -d /var/lib/poecrew/tailnet ]; then
		say "also remove the device \"poecrew-server\" in the Tailscale admin console (Machines)"
	fi
	rm -rf /opt/poecrew /etc/poecrew
	if [ "$PURGE" = 1 ]; then rm -rf /var/lib/poecrew; userdel poecrew 2>/dev/null || true; say "data deleted"
	else say "your data is still in /var/lib/poecrew (delete with --uninstall --purge-data)"; fi
	say "done"; exit 0
fi

# ================================================================ checks
command -v apt-get >/dev/null || die "this installer supports Debian, Ubuntu and Raspberry Pi OS; use Docker elsewhere"
case "$(uname -m)" in x86_64) ARCH=amd64 ;; aarch64|arm64) ARCH=arm64 ;; *) die "unsupported CPU type: $(uname -m) (64-bit needed)" ;; esac
[ "$MODE" = domain ] && [ -z "$DOMAIN" ] && die "--domain needs a name, e.g. --domain crew.example.org"
command -v curl >/dev/null || { apt-get update -qq; apt-get install -y -qq curl >/dev/null; }

# ================================================================ program
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
if [ -n "$BINARY" ]; then
	[ -f "$BINARY" ] || die "file not found: $BINARY"
	cp "$BINARY" "$TMP/poecrew"
else
	[ -n "$MINISIGN_PUBKEY" ] || die "this installer has no release key yet; use --binary <file>"
	command -v minisign >/dev/null || { apt-get update -qq; apt-get install -y -qq minisign >/dev/null; } ||
		die "this system has no minisign, which checks the download (Ubuntu has it since 24.04, Debian since 12).
Use a newer system, or download the program yourself (https://github.com/$REPO/releases) and name it: --binary <file>"
	if [ -n "$VERSION" ]; then base="https://github.com/$REPO/releases/download/$VERSION"
	else base="https://github.com/$REPO/releases/latest/download"; fi
	say "downloading the server program"
	curl -fsSL -o "$TMP/poecrew" "$base/poecrew-server-linux-$ARCH" || die "download failed: $base
Check the internet connection of this machine, or name a version from https://github.com/$REPO/releases: --version v..."
	curl -fsSL -o "$TMP/poecrew.minisig" "$base/poecrew-server-linux-$ARCH.minisig" || die "signature download failed"
	# The signature also covers a comment that names the version and the file. Whoever steers the download could otherwise
	# hand out an old version, or another file of a release, as this server program.
	signed="$(minisign -VQm "$TMP/poecrew" -x "$TMP/poecrew.minisig" -P "$MINISIGN_PUBKEY")" || die "SIGNATURE CHECK FAILED – nothing was installed"
	SIGNED="${signed#poecrew }"; SIGNED="${SIGNED% *}"
	[ "$signed" = "poecrew $SIGNED poecrew-server-linux-$ARCH" ] || die "the download is another file ($signed) – nothing was installed"
	if [ -n "$VERSION" ]; then
		[ "$SIGNED" = "${VERSION#v}" ] || die "the download is version $SIGNED, not $VERSION – nothing was installed"
	elif [ -x /opt/poecrew/poecrew ]; then
		have="$(/opt/poecrew/poecrew --version 2>/dev/null || true)"
		# "-" as "~": 2.1.0-test.1 comes before 2.1.0
		first="$(printf '%s\n%s\n' "$SIGNED" "$have" | tr - '~' | sort -V | sed -n 1p | tr '~' -)"
		if [ "$SIGNED" != "$have" ] && [ "$first" = "$SIGNED" ]; then
			die "the download ($SIGNED) is older than what is installed ($have) – nothing was changed. To go back on purpose: --version v$SIGNED"
		fi
	fi
fi
chmod 755 "$TMP/poecrew"
NEWVER="$("$TMP/poecrew" --version 2>/dev/null)" || die "the program does not run on this machine"
say "Crew server $NEWVER"

# ================================================================ user, folders, settings
id poecrew >/dev/null 2>&1 || useradd --system --no-create-home --home-dir /var/lib/poecrew --shell /usr/sbin/nologin poecrew
install -d -m 755 /opt/poecrew
install -d -m 750 -o root -g poecrew /etc/poecrew
install -m 755 "$TMP/poecrew" /opt/poecrew/poecrew.new && mv -f /opt/poecrew/poecrew.new /opt/poecrew/poecrew
echo "$MODE" >/etc/poecrew/mode
ENV=/etc/poecrew/poecrew.env
if [ ! -f "$ENV" ]; then
	cat >"$ENV" <<'EOF'
# Crew server settings. After changing something: sudo systemctl restart poecrew
POECREW_LISTEN=127.0.0.1:8090
# Address your players open (set automatically by the installer).
POECREW_PUBLIC_URL=
# Set because a proxy (Tailscale or Caddy) sits in front of the server.
POECREW_TRUSTED_PROXIES=proxy
# Your Discord application: client ID here, client secret in /etc/poecrew/discord_secret (see docs: Discord app).
POECREW_DISCORD_ID=
# Your own Discord ID: you are the operator and the only one who can create a crew.
# Find it after your first login: step "Your crew" -> "You run this server?". Several IDs: comma-separated.
POECREW_OPERATORS=
# Who may create crews: "operators" (default, closed server) or "anyone" (open server, think twice).
# Everyone else joins your crew with its invitation code.
POECREW_CREW_CREATE=operators
# Days without anyone playing before a crew is deleted (0 = never).
POECREW_INACTIVE_DAYS=90
# Most crews this server accepts (for your own crew only, 1 is enough).
POECREW_MAX_CREWS=5000
EOF
	chmod 640 "$ENV"; chown root:poecrew "$ENV"
fi
[ -f /etc/poecrew/discord_secret ] || install -m 600 -o root -g root /dev/null /etc/poecrew/discord_secret
[ -f /etc/poecrew/tailnet_key ] || install -m 600 -o root -g root /dev/null /etc/poecrew/tailnet_key
setenv() { # setenv KEY VALUE – replace one line of the settings file
	if grep -q "^$1=" "$ENV"; then sed -i "s#^$1=.*#$1=$2#" "$ENV"; else echo "$1=$2" >>"$ENV"; fi
}
# Local port: --port wins, otherwise keep what the settings file says (updates).
if [ -n "$PORT" ]; then
	case "$PORT" in ''|*[!0-9]*) die "--port needs a number, e.g. --port 8091" ;; esac
	LISTEN="127.0.0.1:$PORT"
else
	cur="$(sed -n 's/^POECREW_LISTEN=//p' "$ENV")"; [ -n "$cur" ] && LISTEN="$cur"
fi
setenv POECREW_LISTEN "$LISTEN"
# Never start next to another program on the same port (on a shared machine something may already use it).
if ! systemctl is-active -q poecrew && command -v ss >/dev/null && [ -n "$(ss -Hltn "sport = :${LISTEN##*:}" 2>/dev/null)" ]; then
	die "port ${LISTEN##*:} is already used by another program on this machine. Run the installer again with --port <another number>, e.g. --port 8091"
fi

# ================================================================ service
cat >/etc/systemd/system/poecrew.service <<'EOF'
[Unit]
Description=Crew server
Documentation=https://github.com/nixny/poe-crew
After=network-online.target
Wants=network-online.target

[Service]
User=poecrew
Group=poecrew
EnvironmentFile=/etc/poecrew/poecrew.env
# The server finds both by itself in $CREDENTIALS_DIRECTORY (older systemd, as in Ubuntu 22.04, does not know %d).
LoadCredential=discord_secret:/etc/poecrew/discord_secret
LoadCredential=tailnet_key:/etc/poecrew/tailnet_key
Environment=POECREW_DATA=/var/lib/poecrew
ExecStart=/opt/poecrew/poecrew
Restart=on-failure
RestartSec=3
TimeoutStopSec=20
StateDirectory=poecrew
StateDirectoryMode=0750
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictSUIDSGID=yes
RestrictNamespaces=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
SystemCallArchitectures=native
CapabilityBoundingSet=
UMask=0027

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable poecrew >/dev/null 2>&1

# ================================================================ outside access
case "$MODE" in
tailnet)
	# The key is only needed until the server has joined; after that <data>/tailnet keeps the device.
	if [ ! -s /etc/poecrew/tailnet_key ] && [ ! -d /var/lib/poecrew/tailnet ]; then
		( : </dev/tty ) 2>/dev/null || die "no Tailscale key yet: put it into /etc/poecrew/tailnet_key and run the installer again"
		say "paste your Tailscale auth key (tskey-auth-..., tag:poecrew, see the guide \"Tailscale\"); it stays hidden"
		read -rs KEY </dev/tty; echo
		case "$KEY" in
		tskey-auth-*) ;;
		tskey-client-*) die "that is an OAuth client secret: it belongs into the app (crew without a server). The server needs an auth key (tskey-auth-...)" ;;
		*) die "that is not a Tailscale auth key (it starts with tskey-auth-)" ;;
		esac
		printf '%s\n' "$KEY" >/etc/poecrew/tailnet_key; unset KEY
	fi
	# The apps show the dashboard locally on this fixed port and pass it on through Tailscale.
	setenv POECREW_PUBLIC_URL "http://127.0.0.1:47822"
	setenv POECREW_TRUSTED_PROXIES ""
	;;
funnel)
	if ! command -v tailscale >/dev/null; then
		say "installing Tailscale (official installer)"
		curl -fsSL https://tailscale.com/install.sh | sh >/dev/null
	fi
	# Do not take over a Tailscale that this machine already uses for something else.
	if tailscale status >/dev/null 2>&1; then
		me="$(tailscale status --json | sed -n '/"Self"/,/}/p' | grep -m1 '"HostName"' | sed 's/.*"HostName": *"\([^"]*\)".*/\1/')"
		if [ "$me" != "$TS_HOST" ] && [ ! -f /etc/poecrew/tailscale-ok ]; then
			die "Tailscale is already in use on this machine (as \"$me\"). Crew would publish port 443 of it.
If that is fine, run:  sudo touch /etc/poecrew/tailscale-ok  and start the installer again.
Otherwise use a separate machine, or --domain / --local."
		fi
	else
		say "sign in to Tailscale: open the link below in your browser (free account, e.g. with Google or GitHub)"
		tailscale up --hostname="$TS_HOST"
	fi
	DNS="$(tailscale status --json | sed -n '/"Self"/,/}/p' | grep -m1 '"DNSName"' | sed 's/.*"DNSName": *"\([^"]*\)".*/\1/')"
	DNS="${DNS%.}"
	[ -n "$DNS" ] || die "could not read this machine's Tailscale name"
	say "switching on Tailscale Funnel (if asked, open the link once to allow Funnel for your account)"
	tailscale funnel --bg --https=443 "http://$LISTEN"
	setenv POECREW_PUBLIC_URL "https://$DNS"
	setenv POECREW_TRUSTED_PROXIES proxy
	;;
domain)
	if ! command -v caddy >/dev/null; then
		say "installing Caddy (HTTPS) from its official package source"
		apt-get install -y -qq debian-keyring debian-archive-keyring apt-transport-https gnupg >/dev/null
		curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor --yes -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
		curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' >/etc/apt/sources.list.d/caddy-stable.list
		apt-get update -qq && apt-get install -y -qq caddy >/dev/null
	fi
	cat >/etc/caddy/poecrew.Caddyfile <<EOF
$DOMAIN {
	encode zstd gzip
	header {
		Strict-Transport-Security "max-age=31536000"
		X-Content-Type-Options "nosniff"
		Referrer-Policy "strict-origin-when-cross-origin"
		-Server
	}
	reverse_proxy $LISTEN {
		flush_interval -1
	}
	log {
		output discard
	}
}
EOF
	if grep -q "easy way to configure your Caddy web server" /etc/caddy/Caddyfile 2>/dev/null; then
		echo "import /etc/caddy/poecrew.Caddyfile" >/etc/caddy/Caddyfile
	elif ! grep -qx "import /etc/caddy/poecrew.Caddyfile" /etc/caddy/Caddyfile 2>/dev/null; then
		echo "import /etc/caddy/poecrew.Caddyfile" >>/etc/caddy/Caddyfile
	fi
	caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null 2>&1 || die "Caddy configuration invalid"
	systemctl enable caddy >/dev/null 2>&1; systemctl reload caddy 2>/dev/null || systemctl restart caddy
	setenv POECREW_PUBLIC_URL "https://$DOMAIN"
	setenv POECREW_TRUSTED_PROXIES proxy
	;;
local)
	setenv POECREW_PUBLIC_URL "http://$LISTEN"
	setenv POECREW_TRUSTED_PROXIES ""
	;;
esac

# Before a new version touches the data: stopped copy of state.json (newer versions may add
# fields an older one does not know). Keeps the last 3; media are not copied (they do not change form).
systemctl stop poecrew 2>/dev/null || true
if [ -s /var/lib/poecrew/state.json ]; then
	b="/var/lib/poecrew/state.json.before-update-$(date +%Y%m%d-%H%M%S)"
	cp -p /var/lib/poecrew/state.json "$b" && chmod 600 "$b" && say "saved the crew data to $b"
	ls -1t /var/lib/poecrew/state.json.before-update-* 2>/dev/null | tail -n +4 | xargs -r rm -f
fi
systemctl start poecrew
for _ in $(seq 1 20); do
	curl -fsS "http://$LISTEN/healthz" >/dev/null 2>&1 && break
	sleep 1
done
curl -fsS "http://$LISTEN/healthz" >/dev/null 2>&1 || { journalctl -u poecrew -n 30 --no-pager; die "the server did not start"; }

URL="$(sed -n 's/^POECREW_PUBLIC_URL=//p' "$ENV")"
if [ "$MODE" = tailnet ]; then
	CODE=/var/lib/poecrew/app-access.txt
	say "joining your Tailscale network (up to 2 minutes)"
	for _ in $(seq 1 120); do
		[ -s "$CODE" ] && [ "$CODE" -nt /etc/poecrew/mode ] && break
		systemctl is-active -q poecrew || break
		sleep 1
	done
	[ -s "$CODE" ] && [ "$CODE" -nt /etc/poecrew/mode ] || { journalctl -u poecrew -n 30 --no-pager; die "the server could not join Tailscale: check the key and the access rules (guide \"Tailscale\"), then run the installer again"; }
	cat <<EOF

  Crew is running in your private Tailscale network. It has no public address.

  Access code for the apps:  sudo cat $CODE
                             (contains your Tailscale key: give it only to your crew, in a private message)
  Discord redirect URL:      $URL/auth/callback

  Next steps (see the guide "Discord app"):
    1. sudo nano /etc/poecrew/poecrew.env       -> POECREW_DISCORD_ID
    2. sudo nano /etc/poecrew/discord_secret    -> the client secret, one line
    3. sudo systemctl restart poecrew
    4. Paste the access code into your app, log in with Discord, copy your ID in the step "Your crew" -> "You run this server?"
    5. sudo nano /etc/poecrew/poecrew.env       -> POECREW_OPERATORS=<that ID>
    6. sudo systemctl restart poecrew           -> now you can create your crew

  Update later: run the same command again.   Remove: add --uninstall
EOF
	exit 0
fi
cat <<EOF

  Crew is running.

  Address for your crew:   $URL   (crewmates enter it in the Crew app)
  Discord redirect URL:    $URL/auth/callback

  Next steps (see the guide "Discord app"):
    1. sudo nano /etc/poecrew/poecrew.env       -> POECREW_DISCORD_ID
    2. sudo nano /etc/poecrew/discord_secret    -> the client secret, one line
    3. sudo systemctl restart poecrew
    4. Enter the address in your Crew app, log in with Discord, copy your ID in the step "Your crew" -> "You run this server?"
    5. sudo nano /etc/poecrew/poecrew.env       -> POECREW_OPERATORS=<that ID>
    6. sudo systemctl restart poecrew           -> now you can create your crew

  Update later: run the same command again.   Remove: add --uninstall
EOF
