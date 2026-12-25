# Release signing

Every file of a release is signed with one Ed25519 key (minisign). The apps and `install/install.sh` contain
the **public** key and refuse any update or download whose signature does not match. Even a compromised server or
a hijacked download link cannot push foreign programs.

The **secret** key exists in exactly two places:
1. GitHub → repository → Settings → Environments → `release` → secret `MINISIGN_SECRET_KEY` (see "Who can sign")
2. an offline copy with the project owner (password manager or encrypted USB stick)

Never in the repository, never in a chat, never on the server.

## Create the key (once, on your own computer)

```sh
brew install minisign            # macOS; Debian/Ubuntu: apt-get install minisign
cd "$(mktemp -d)"
minisign -G -E -W -p poecrew.pub -s poecrew.key
```

`-E` is required with minisign 2 (Homebrew installs 2.x): without it, minisign 2 creates a post-quantum key
(SLH-DSA, public key starting with `U0w…`) that the apps cannot read. With `-E` it writes the classic Ed25519 key
(public key starting with `RW…`). If an older minisign (apt) rejects `-E`, leave it out: it only
writes the classic format anyway.

`-W` creates the key without a password. GitHub's secret store protects it in CI, and CI cannot type a password.
That makes the offline copy as sensitive as the key itself. Keep it encrypted.

1. Copy the whole content of `poecrew.key` (two lines) into the GitHub secret `MINISIGN_SECRET_KEY` of the environment
   `release`.
2. Store `poecrew.key` in your password manager or on an encrypted stick.
3. Then delete the temporary folder.
4. Put the second line of `poecrew.pub` (the line starting with `RW…`) into:
   - `install/install.sh` → `MINISIGN_PUBKEY="…"`
   - the apps' update check (app/windows, app/mac)
   - `docs/` (so anyone can verify by hand)

## Who can sign

Whoever can start the job `publish` with the secret can give every app an update. So, once the repository is public
(a private one on GitHub's free plan has no protected environments):

1. Settings → Environments → `release` (create it if no release ran yet): *Required reviewers* = the project owner, and
   *Deployment branches and tags* = selected, tag rule `v*`. Every release then waits for a click by the owner.
2. Put `MINISIGN_SECRET_KEY` into this environment and **delete** the repository secret of the same name. A repository
   secret can be read by every workflow that somebody with write access pushes.
3. Settings → Rules → Rulesets: a tag ruleset for `v*` that only the owner may create, change or delete, and a branch
   ruleset for `main` without force pushes.
4. Two-factor login for every account with write access.

Do this before the first release of a new public repository: then the key never lies in a repository secret, and the first
release already waits for the click. `DISCORD_REPORT_WEBHOOK` stays a repository secret, the app jobs need it before
`publish`.

### While the repository is still private

On GitHub's free plan a private repository has neither environment secrets nor rulesets. Until it is public, put
`MINISIGN_SECRET_KEY` into Settings → Secrets and variables → Actions as a repository secret and give nobody else write
access. `publish` then runs without waiting for a click; GitHub makes the environment `release` by itself, without any
rule. Right after making the repository public do steps 1 to 4 above, and only then push the next tag.

`.github/sign-release.sh` signs only the files a release consists of and checks each signature against the key the apps
have built in. The actions in the workflows are fixed to a commit; to update one, look at what changed and
replace the commit and the version behind it.

## Signature format

Releases are signed in minisign's **classic mode** (`minisign -S -l`): Ed25519 directly over the file, algorithm id `Ed`.
The apps verify with Go's standard library (`crypto/ed25519`), which has no BLAKE2b. Pre-hashed signatures (`ED`) would
be rejected. The release workflow checks the type of every signature it writes.

## Verify a download by hand

```sh
minisign -Vm poecrew-server-linux-amd64 -P 'RW…public key…'
```

## If the secret key leaks

1. Create a new key pair as above.
2. Replace the GitHub secret.
3. Ship an app update signed with the **old** key that carries the **new** public key.
4. Delete the old key everywhere.
5. Announce it in the release notes and on Discord.

## The webhook for problem reports

The release puts the secret `DISCORD_REPORT_WEBHOOK` into the apps (`-X main.reportWebhook`), so "Report a problem"
reaches the developer's Discord channel. It is not truly secret: anyone with the app can read it out of the program
and post into the channel without the app; the app's limit (five a day) does not stop that.

- Let the webhook post only into a private channel for reports, where @everyone has no rights.
- If it is misused: delete the webhook in Discord (that stops it at once), make a new one, replace the secret,
  and ship the next release. Until then reports fail and the apps offer the prepared GitHub issue instead.
