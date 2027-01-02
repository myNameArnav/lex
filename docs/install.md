# Installing Lex

## One-command install

On Debian 13 or compatible 64-bit Linux with systemd, Bash, curl, OpenSSL 3,
tar, gzip, sha256sum and sudo, run the [installer](../install.sh) as a regular user.

```sh
curl -fsSL https://raw.githubusercontent.com/myNameArnav/lex/main/install.sh | bash
```

To inspect the script before running it, download it first.

```sh
curl -fsSL https://raw.githubusercontent.com/myNameArnav/lex/main/install.sh -o install.sh &&
  less install.sh
```

Run `bash install.sh` when ready. If Lex is already installed, the script
stops before downloading a bundle. Run `lex update --check` to check for updates.

The installer detects your CPU or Raspberry Pi model, checks the release's
signature, then runs `sudo ./lex install`. Lex starts on localhost. In a
terminal, the installer also offers to let other devices connect. Continue with [first login](#first-login) and grant the service
account [media access](#install-a-systemd-service).

The installer selects the latest stable release by default. To install a
specific signed release, replace `X.Y.Z` with its version number.

```sh
curl -fsSL https://raw.githubusercontent.com/myNameArnav/lex/main/install.sh | bash -s -- --version X.Y.Z
```

To install without questions, add `--yes`, and `--port PORT` for another port
than 8240. Then continue with [`lex setup`](#set-up-from-the-command-line).

`--version` only changes the Lex release. The install script itself still comes from
`main`. If Lex is already installed, use `sudo lex update` instead.

## Linux downloads

Choose an archive from [GitHub Releases](https://github.com/myNameArnav/lex/releases).
These builds target Debian 13 (Trixie) and compatible glibc systems.

| Machine | Archive |
| --- | --- |
| Intel or AMD 64-bit Linux | `lex-linux-amd64.tar.gz` |
| 64-bit Raspberry Pi OS | `lex-linux-arm64-rpi.tar.gz` |
| Other 64-bit ARM Linux | `lex-linux-arm64.tar.gz` |

Download the archive, `checksums.txt` and `checksums.txt.sig` from the same
release into an empty directory. Copy the [release public key](../cmd/lex/release.pub)
from a trusted checkout into that directory as `release.pub`. On a 64-bit
Raspberry Pi, use the following commands.

```sh
archive=lex-linux-arm64-rpi.tar.gz
openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in checksums.txt -sigfile checksums.txt.sig &&
  sha256sum "$archive" | grep -Fxf - checksums.txt &&
  tar -xzf "$archive"
```

### Install a systemd service

For a fresh install, run these commands from the directory where you unpacked the archive.

```sh
cd lex
sudo ./lex install
```

This copies the bundle to `/opt/lex`, links `/usr/local/bin/lex`, creates a
`lex` service account and starts `lex.service` at boot and immediately.
The service stores its data in `/var/lib/lex`. The account must be able
to open your media folders and read the files in them. For example, if your media group
is named `media`, run `sudo usermod -aG media lex` and restart the service
with `sudo lex restart`. The installer refuses to replace an
unrelated account, service, installation or data directory. It does not
import data from a portable run.

### Set up from the command line

`lex setup` does what the browser and the installer's questions do: it creates
the first administrator, adds media folders, changes settings and allows
network access. It suits scripts and [AI agents](agent-setup.md).

```sh
sudo lex setup --admin NAME --password-file FILE --movies /srv/movies --shows /srv/shows --lan
```

It only changes what's missing, so it can be run again. If the service can't
read a folder, it names the one in the way and the command that fixes it.
Without flags it shows the current state and what's left to do. `lex library`,
`lex config` and `lex scan` cover changes later, and `lex api` calls any other
route. All take `--json`; see `lex help setup`.

They work on the machine Lex runs on, and need the right to write its database
instead of a password: `sudo` for the installed service.

### Management and diagnostics

| Command | What it does |
| --- | --- |
| `lex version` | Print the version and build commit |
| `lex status` | Show the systemd service state and recent messages |
| `lex logs` | Print up to 100 journal entries. Use sudo if journal access is restricted |
| `sudo lex start`, `sudo lex stop`, `sudo lex restart` | Control the managed service |
| `sudo lex status --json` | Addresses, libraries, scan progress and what's left to do, for scripts |
| `sudo lex doctor` | Check FFmpeg, FFprobe, hardware support, free space, database access and library folders as the service user |
| `lex update --check` | Compare versions without downloading an archive or restarting |

For a portable installation use `LEX_DATA=/path/to/data ./lex doctor`.
It reads the library list, but doesn't change the database or scan media
files. Missing hardware acceleration is only a note, not a failure.

### Updates

[Back up your data](backups.md) before updating the installed service.

```sh
sudo lex update
```

Lex checks the latest stable GitHub release, checks the archive
against the release's signed checksums and unpacks it before switching.
To select a newer stable release, use `sudo lex update --version X.Y.Z`.
Unsigned releases, downgrades and mismatched signatures are refused.
An active service restarts, interrupting streams. A stopped service stays
stopped. If startup fails, Lex restores the previous program files and
tries to restart them. Database migrations are not rolled back. The unit and
data directory stay in place. Docker and Podman users should update the image,
or [set up container updates](#update-a-container-from-settings).

#### Update from Settings

In **Settings › Server › General**, choose **Check for updates** to compare
the running version with the latest stable GitHub release. Checking never
installs anything.

New managed systemd installs enable web updates automatically. Choose
**Update server** when a newer release is available. If you upgraded from
a release without web updates, its older installer could not add the helper.
Run `sudo lex update --enable-web` once for setup alone, or let the next
`sudo lex update` configure it even if Lex is already current.
Back up first. Confirming downloads the release and interrupts playback
when the server restarts.

This works through a systemd socket. It lets the `lex` account ask the
installer for a newer stable, signed release and nothing else. To turn it off,
run `sudo lex update --disable-web`. Later updates keep that choice.
For failures, see `sudo journalctl -u 'lex-update@*'`.

#### Update a container from Settings

This needs rootful Podman and a Quadlet unit named `lex.container` that uses
`ghcr.io/mynamearnav/lex:latest`. From a copy of this repository on the server:

```sh
sudo install -D -m 755 deploy/lex-container-update /usr/local/libexec/lex-container-update
sudo install -m 644 deploy/lex-container-update.socket deploy/lex-container-update@.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now lex-container-update.socket
```

Uncomment the `/var/lib/lex-update` volume in `lex.container`, then run
`sudo systemctl daemon-reload` and `sudo systemctl restart lex`.

Nothing updates until an admin chooses **Update server**. The
container can only ask for a version number. The host script pulls that release
of the official image, refuses older versions and leaves other containers alone.
If Lex doesn't come back healthy, it restores the previous image. Database
migrations are not rolled back. To turn this off, comment the volume out again,
reload and restart Lex, then run
`sudo systemctl disable --now lex-container-update.socket`.
For failures, see `sudo journalctl -u 'lex-container-update@*'`.

### Uninstall or reinstall

Run `sudo lex uninstall` to stop and disable the managed service and remove
its systemd unit, command link and program files. This ends active streams.
Your media, `/var/lib/lex` and the `lex` account stay in place. A file
at `/var/lib/lex.retained` records which account owns the data. To reinstall,
run `sudo ./lex install` from a newly extracted bundle. Lex uses your
existing data and creates a new unit that only listens on localhost. Save any
changes you made to the unit first.

### Command help

Run `lex help` to see commands and server flags, or `lex help uninstall` for
one command. Each command also accepts `-h` and `--help` without sudo.
Use `./lex` in place of `lex` inside an extracted bundle.

### Run without installing

From the directory where you unpacked the archive, run
`./lex/lex -data "$HOME/.local/share/lex"`. To upgrade, back up your data,
stop Lex, extract the new archive in a fresh directory and start it with
the same `-data` path.

### First login

For a managed install, press Enter to use **8240** or type a port from
1024 to 65535. If the port is busy, enter another one. Without a terminal,
installation stops if 8240 is busy. Updates preserve your configured port.
Use your chosen port in place of 8420 in the examples below. Portable and
container installs still default to 8420.

On a trusted home network, answer **yes** when the installer asks whether
other devices should be able to connect. Press Enter to stay on localhost.
Unattended installs without a terminal stay local. To enable access later,
run **`sudo lex lan`** over SSH.

If this is your first login, choose an admin name and password. Lex creates
the account while still on localhost, then restarts on all interfaces.
Open the printed URL matching your server's LAN IP and sign in.
HTTP is unencrypted. Restrict port 8420 to your LAN with a firewall and
never forward it on your router.

To keep Lex local, open <http://localhost:8420> on the server or run
`ssh -N -L 8420:127.0.0.1:8420 user@server` on your computer and open
the same URL there. Create the first admin before allowing LAN access.
For portable runs, use `-addr :8420` after setup. For older managed releases,
change `127.0.0.1:8420` to `:8420` in `/etc/systemd/system/lex.service`,
then run `sudo systemctl daemon-reload` and `sudo lex restart`.
Reverse that edit to return to localhost. The updater reads the configured port.

Add an absolute media path under **Settings › Libraries**.

Keep the extracted directory together. Lex looks for FFmpeg and FFprobe in
`bin/` beside its executable, then on `PATH`. Flags override environment
variables, which override discovery. The Pi archive includes the hardware
codec patches. Hardware acceleration also requires compatible drivers and
device permissions. Check **Settings › Transcoding** for availability.

### Connecting from another device

If you use [Tailscale Serve](https://tailscale.com/kb/1312/serve), its
`https://…ts.net` address works while connected to your tailnet. You can
turn off the exit node and keep Tailscale connected. Sharing Wi-Fi with the
server does not make that address available when Tailscale is off.

#### Keep the same HTTPS address at home

To use the same URL with Tailscale off **on the client**, leave Tailscale
running on the server. Set up a second HTTPS listener and a local DNS
override. This keeps the browser origin and existing sign-in. LAN requests
bypass Tailscale access rules, so only do this on a trusted network with
Lex authentication enabled. Keep Lex on loopback and restrict inbound
TCP 443 to your LAN.

1. Reserve the server's LAN IP. Run a dedicated Caddy instance on the
   server with the [example Caddyfile](../deploy/Caddyfile.lan). Set
   `LEX_HOST` to the full Serve hostname without a scheme, `LEX_LAN_IP`
   to the reserved address and `LEX_LAN_CIDR` to your home subnet.
   Binding only the LAN address leaves Serve's listener intact.
2. Before starting Caddy, use [tailscale cert](https://tailscale.com/kb/1153/enabling-https)
   on the server to obtain the certificate for that hostname. Make the
   certificate and private key available to Caddy as `/certs/lex.crt` and
   `/certs/lex.key` with read-only access. Automate renewal and restart
   this dedicated instance when the files change.
3. From a LAN client with Tailscale off, test the listener before changing
   DNS. With the same variables set in your shell, run
   `curl --resolve "$LEX_HOST:443:$LEX_LAN_IP" -I "https://$LEX_HOST/"`.
   Expect HTTP 200 with a valid certificate.
4. On your home DNS resolver or client, resolve only that hostname to
   the LAN IP while at home with Tailscale off. Avoid a permanent hosts
   entry on a laptop. Verify the original URL with Tailscale off and on.
   Other services on the same hostname need their own LAN listeners.

#### Direct HTTP access

For a temporary test on a trusted LAN, use the server's LAN address and
Lex port, for example `http://192.168.1.50:8420`. This is a separate
sign-in. HTTP sends credentials and media unencrypted.

If the LAN address times out, check the following before changing Lex.

- With an exit node active, enable **Allow LAN access** on the client or
  disconnect the exit node.
- Check that the server firewall permits port 8420 from your LAN only.
  Do not forward it on your router.
- After [first login](#first-login), check the bind address. For Docker or
  Compose, replace only the host IP in `127.0.0.1:8420:8420` with the
  server's LAN IP and recreate the container. For the host-networked
  Podman Quadlet, change `LEX_ADDR` as described for `-addr` above.

## From source

Build with Go **1.26.12 or newer** and install FFmpeg/FFprobe:

```sh
go build -trimpath -o lex ./cmd/lex
./lex -addr 127.0.0.1:8420 -data ./data
```

Open <http://localhost:8420>, create the first admin, and add a library
(an absolute path) in Settings › Libraries. Lex listens on loopback by default;
use `-addr :8420` for LAN access behind a firewall, and read
[security and privacy](../SECURITY.md) before exposing it further.

| Flag | Environment | Default |
| --- | --- | --- |
| `-addr` | `LEX_ADDR` | `127.0.0.1:8420` |
| `-data` | `LEX_DATA` | `./data` |
| `-ffmpeg` / `-ffprobe` | `LEX_FFMPEG` / `LEX_FFPROBE` | bundled, then `PATH` |
| `-debug` | `LEX_DEBUG=1` | off |
| `-version`, `-healthcheck` | — | print version / probe the server and exit |
| `-restore <file>` | — | replace the database with a backup and exit (stop Lex first) |
| `-reset-password <user>` | — | set a new password for an account, sign out its devices and exit (stop Lex first) |

## Docker

A `linux/arm64` image is published to GitHub Container Registry
(`:latest`, `:<major.minor>`, `:<version>`, and `:edge` for manual builds of
`main`). On other platforms, `docker build -t lex .`.

```sh
docker run -d --name lex -p 127.0.0.1:8420:8420 --user 1000:1000 \
  --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges \
  -v lex-data:/data -v /path/to/media:/media:ro ghcr.io/mynamearnav/lex:latest
```

The third line is optional. Lex needs no privileges and writes only to `/data`,
so it leaves less to reach if a crafted media file exploits a bug in FFmpeg.

The container builds FFmpeg and FFprobe 9.1 from source. The default arm64
build applies the Raspberry Pi 9.0.3 hardware codec patches to 9.1.

Or edit the media path in `docker-compose.yml` and run `docker compose up -d`.
Add `/media` as the library path in Lex. On a Raspberry Pi, add
`-f docker-compose.rpi.yml` to pass the hardware codec devices through; for
other arm64 boards build with `--build-arg RPI_FFMPEG=no`. HEVC hardware
decoding also needs the media controllers (`/dev/media*`) and a read-only
`/run/udev`; without them FFmpeg decodes in software and Settings › Transcoding
says why.

## Running as a service

`deploy/` has a systemd unit for the binary, a Podman Quadlet unit that follows
`:latest` with `podman auto-update`, `lex-hwcodec.service` for Raspberry Pi
codec modules, and `deploy.sh` to install either over SSH. Review paths, users
and device group IDs for your host first.

Both units limit what Lex and FFmpeg can reach on the host. With
`lex.service`, Lex can write only to `/var/lib/lex`, `/mnt`, `/media` and
`/srv`. If the backup or SSD cache folder in Settings is somewhere else, add it
with `sudo systemctl edit lex`:

```ini
[Service]
ReadWritePaths=/path/to/folder
```

Updating Lex leaves an existing unit as it is. To get these limits on an older
installation, copy the lines below `NoNewPrivileges=true` from `deploy/`.

For remote access, put Lex behind an HTTPS reverse proxy or a VPN. If you
enable **Trust reverse-proxy headers**, list every proxy in **Trusted proxy
peers**. Clients outside **Local networks** get the **Remote bitrate limit**.

To use the Android app at home and away with one sign-in, list both addresses in
**Settings > Network > Addresses for the Android app**, for example
`http://192.168.1.10:8420, https://lex.example.com`. Signed-in apps get the list
and switch by themselves, the home address first. Before an app uses another
address it checks that your own server is behind it. At an `http` address it
also encrypts the connection, with a key it got when it signed in. That takes a
port that leads straight to Lex: behind a proxy, list the `https` address.

Settings › **Sonarr & Radarr** connects Lex's rescan webhook with one
click (Lex adds it through their API, trying its addresses until the app's own
Test passes). The webhook URL carries its own token; keep it private.

## Disk scheduler for a USB hard drive

Lex runs background disk work in the Linux **idle I/O class**, so a stream
reading the same drive goes first. Only the **BFQ** scheduler honors that
class; `mq-deadline`, the usual default for USB drives, mostly ignores it.

Check the media drive (the scheduler in brackets is active):

```sh
cat /sys/block/sdX/queue/scheduler    # none [mq-deadline] kyber bfq
```

Make BFQ stick with a udev rule. Match the drive's model rather than its
rotational flag: some USB-to-SSD bridges also report `rotational=1`. Find the
model with `cat /sys/block/sdX/device/model`.

```
# /etc/udev/rules.d/60-lex-hdd-bfq.rules
ACTION=="add|change", SUBSYSTEM=="block", KERNEL=="sd[a-z]", ATTRS{model}=="Your Model*", ATTR{queue/scheduler}="bfq"
```

Apply it without a reboot with `sudo udevadm control --reload && sudo udevadm
trigger -s block -c change`, then check the scheduler file again. Leave SSDs on
their default.

To check whether a scheduler change helps, use the
[Linux performance guide](https://gist.github.com/myNameArnav/280545b877fbff619b46482145e795c4)
to compare disk latency and playback stalls before and after the change.
The guide also covers memory pressure and how to undo tuning changes.

See [backups](backups.md) for backing up and restoring the database.

## Lost the admin password

Stop Lex, then run `lex -data <data> -reset-password <user>` on the host. It
asks for the new password twice without showing it (or reads it from the first
line of stdin), then signs that account out everywhere. Start Lex again and sign
in. If the name doesn't exist, it lists the accounts. Run it as the user Lex
runs as, so the database files keep their owner. With the container image:

```sh
docker stop lex
docker run --rm -it --user 1000:1000 -v lex-data:/data \
  ghcr.io/mynamearnav/lex:latest -reset-password admin
docker start lex
```
