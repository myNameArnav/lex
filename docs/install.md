# Installing lex

## Linux downloads

Choose an archive from [GitHub Releases](https://github.com/myNameArnav/lex/releases).
These builds target Debian 13 (Trixie) and compatible glibc systems.

| Machine | Archive |
| --- | --- |
| Intel or AMD 64-bit Linux | `lex-linux-amd64.tar.gz` |
| 64-bit Raspberry Pi OS | `lex-linux-arm64-rpi.tar.gz` |
| Other 64-bit ARM Linux | `lex-linux-arm64.tar.gz` |

Download the archive and `checksums.txt` into an empty directory. For example,
on a 64-bit Raspberry Pi, run as a regular user with read access to your media.

```sh
archive=lex-linux-arm64-rpi.tar.gz
sha256sum --check --ignore-missing checksums.txt &&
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
The service stores its data in `/var/lib/lex`. Give the account read and
directory traversal access to your media. For example, if your media group
is named `media`, run `sudo usermod -aG media lex` and restart the service
with `sudo systemctl restart lex`. The installer refuses to replace an
unrelated account, service, installation or data directory. It does not
import data from a portable run.

To update the installed service, [back up your data](backups.md) and run the update command.

```sh
sudo lex update
```

Lex checks the latest stable GitHub release, verifies the matching archive
against the release's SHA256 checksums and stages it before switching.
An active service restarts, interrupting streams. A stopped service stays
stopped. If startup fails, Lex restores the previous program files and
tries to restart them. Database migrations are not rolled back. The unit and
data directory stay in place. Docker and Podman users should update the image.

### Uninstall or reinstall

Run `sudo lex uninstall` to stop and disable the managed service and remove
its systemd unit, command link and program files. This ends active streams.
Your media, `/var/lib/lex` and the `lex` account stay in place. A root-owned
marker at `/var/lib/lex.retained` records the data owner's IDs. To reinstall,
run `sudo ./lex install` from a newly extracted bundle. Lex reuses the retained
data and creates a fresh localhost-only unit. Save any custom unit edits first.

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

Open <http://localhost:8420> on the server. For a headless server, forward
the port from your computer with `ssh -L 8420:127.0.0.1:8420 user@server`
and open the same URL there. Create the first administrator before allowing
LAN access. Add an absolute media path under **Settings → Libraries**.
For LAN access behind a firewall, use `-addr :8420` for a portable run.
For the installed service, change `127.0.0.1:8420` to `:8420` in
`/etc/systemd/system/lex.service`, then run `sudo systemctl daemon-reload`
and `sudo systemctl restart lex`. Keep port 8420 for the updater's health check.

Keep the extracted directory together. Lex looks for FFmpeg and FFprobe in
`bin/` beside its executable, then on `PATH`. Flags override environment
variables, which override discovery. The Pi archive includes the hardware
codec patches. Hardware acceleration also requires compatible drivers and
device permissions. Check **Settings → Transcoding** for availability.

## From source

Build with Go **1.26.12 or newer** and install FFmpeg/FFprobe:

```sh
go build -trimpath -o lex ./cmd/lex
./lex -addr 127.0.0.1:8420 -data ./data
```

Open <http://localhost:8420>, create the first administrator, and add a library
(an absolute path) in Settings → Libraries. lex listens on loopback by default;
use `-addr :8420` for LAN access behind a firewall, and read
[security and privacy](../SECURITY.md) before exposing it further.

| Flag | Environment | Default |
| --- | --- | --- |
| `-addr` | `LEX_ADDR` | `127.0.0.1:8420` |
| `-data` | `LEX_DATA` | `./data` |
| `-ffmpeg` / `-ffprobe` | `LEX_FFMPEG` / `LEX_FFPROBE` | bundled, then `PATH` |
| `-debug` | `LEX_DEBUG=1` | off |
| `-version`, `-healthcheck` | — | print version / probe the server and exit |
| `-restore <file>` | — | replace the database with a backup and exit (stop lex first) |
| `-reset-password <user>` | — | set a new password for an account, sign out its devices and exit (stop lex first) |

## Docker

A `linux/arm64` image is published to GitHub Container Registry
(`:latest`, `:<major.minor>`, `:<version>`, and `:edge` for manual builds of
`main`). On other platforms, `docker build -t lex .`.

```sh
docker run -d --name lex -p 127.0.0.1:8420:8420 --user 1000:1000 \
  -v lex-data:/data -v /path/to/media:/media:ro ghcr.io/mynamearnav/lex:latest
```

The container builds FFmpeg and FFprobe 9.1 from source. The default arm64
build applies the Raspberry Pi 9.0.3 hardware codec patches to 9.1.

Or edit the media path in `docker-compose.yml` and run `docker compose up -d`.
Add `/media` as the library path in lex. On a Raspberry Pi, add
`-f docker-compose.rpi.yml` to pass the hardware codec devices through; for
other arm64 boards build with `--build-arg RPI_FFMPEG=no`. HEVC hardware
decoding also needs the media controllers (`/dev/media*`) and a read-only
`/run/udev`; without them FFmpeg decodes in software and Settings → Transcoding
says why.

## Running as a service

`deploy/` has a systemd unit for the binary, a Podman Quadlet unit that follows
`:latest` with `podman auto-update`, `lex-hwcodec.service` for Raspberry Pi
codec modules, and `deploy.sh` to install either over SSH. Review paths, users
and device group IDs for your host first.

For remote access, put lex behind an HTTPS reverse proxy or a VPN. If you
enable **Trust reverse-proxy headers**, list every proxy in **Trusted proxy
peers**. Clients outside **Local networks** get the **Remote bitrate limit**.
Settings → **Sonarr & Radarr** connects lex's rescan webhook with one
click (lex adds it through their API, trying its addresses until the app's own
Test passes). The webhook URL carries its own token; keep it private.

## Disk scheduler for a USB hard drive

lex runs background disk work in the Linux **idle I/O class**, so a stream
reading the same drive goes first. Only the **BFQ** scheduler honours that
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

See [backups](backups.md) for backing up and restoring the database.

## Lost the admin password

Stop lex, then run `lex -data <data> -reset-password <user>` on the host. It
asks for the new password twice without showing it (or reads it from the first
line of stdin), signs out every device of that account, and exits; start lex
again and sign in. An unknown name lists the accounts. Run it as the user lex
runs as, so the database files keep their owner. With the container image:

```sh
docker stop lex
docker run --rm -it --user 1000:1000 -v lex-data:/data \
  ghcr.io/mynamearnav/lex:latest -reset-password admin
docker start lex
```
