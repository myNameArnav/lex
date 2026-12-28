# Setting up Lex with an AI agent

Written for the agent. To hand it over, tell yours, on the machine that will
run Lex:

> Set up Lex for me by following
> https://raw.githubusercontent.com/myNameArnav/lex/main/docs/agent-setup.md

## Ask first

Only the user can answer these. Look around before asking (`lsblk`, `df -h`,
`ls /srv /mnt /media`) so you can suggest folders.

1. Which folders hold the movies, and which the TV shows?
2. A username for the administrator.
3. Should other devices on the home network be able to connect? That sends
   passwords and media over unencrypted HTTP, so only on a trusted network.
   Don't turn it on without a yes, and never forward the port on a router.

## Install and set up

You need 64-bit Linux with systemd and sudo. For anything else, see
[Docker and portable runs](#docker-and-portable-runs).

```sh
curl -fsSL https://raw.githubusercontent.com/myNameArnav/lex/main/install.sh | bash -s -- --yes
```

`--port PORT` picks another port than 8240. If Lex is already installed, the
script says so and changes nothing: carry on. If `lex help setup` doesn't know
the command, run `sudo lex update` first.

Make a password without printing it, then set everything up in one go. Leave
out `--lan` unless the user agreed to it.

```sh
(umask 077; openssl rand -base64 18 > ~/lex-password)
sudo lex setup --admin NAME --password-file ~/lex-password \
  --movies /path/to/movies --shows /path/to/shows \
  --lan --wait 90s --json
```

Repeat `--movies` or `--shows` for more folders. The command never prompts and
only changes what's missing, so run the same line again after fixing something.

- **It failed:** the JSON has `error`, often `fix` with the command to run, and
  `changes` with what was done before that. Run the fix, then the same setup
  line. Folders can need this more than once, one level at a time. The fixes
  give the `lex` account read access with `setfacl` (Debian package `acl`)
  and change no owners or modes.
- **It worked:** `next` lists what's left. Steps marked `optional` are the
  user's choice.

| Exit status | Meaning |
| --- | --- |
| 0 | Done, or nothing needed doing |
| 1 | It failed: see `error` and `fix` |
| 2 | The command itself is wrong: see `lex help setup` |

## Check it

```sh
sudo lex status --json
```

Done means `running` is true, every library has `titles` above 0 and `next` has
only optional steps. While `scan.running` is true, `titles` still grows; a big
library takes a while. `sudo lex setup --wait 90s --json` waits for it.
`sudo lex doctor --json` checks FFmpeg, disk space and access.

Then tell the user the address (`url`, or one of `lanUrls` from other devices),
the username, and that the password is in `~/lex-password`: they should save it
in a password manager and delete the file. Don't repeat the password in chat.

## Optional extras

TV shows get artwork and details without a key. Movies need a free
[TMDB](https://www.themoviedb.org/settings/api) key, or Radarr on the same
machine. Have the user save keys to a file rather than paste them.

```sh
sudo lex config tmdbKey=@tmdb.txt serverName=Home   # sudo lex config lists all
sudo lex scan --wait 90s --json
sudo lex library add shows /path/to/anime --name Anime
```

`lex api` reaches the rest of what Settings can do, as the administrator. It can
delete things too, so read the route first. The routes and their types are in
[api.gen.d.ts](../web/types/api.gen.d.ts).

```sh
# An account for someone else; the password stays out of the process list.
jq -n --rawfile p sam-password '{name: "sam", password: ($p | rtrimstr("\n"))}' |
  sudo lex api POST /api/admin/users -
# Rescan when Sonarr or Radarr imports something.
sudo lex api POST /api/admin/arr/radarr/connect '{"url":"http://127.0.0.1:7878","key":"…"}'
```

## Docker and portable runs

The same commands work without `sudo`, run as the user Lex runs as. In a
container, use the paths inside it. Network access depends on the published
port, so there's no `--lan`.

```sh
docker exec -i lex lex setup --admin NAME --password-file - \
  --movies /media/movies --shows /media/shows --wait 90s --json < ~/lex-password
```

For a portable run, pass the `-addr` and `-data` that Lex was started with, or
set `LEX_ADDR` and `LEX_DATA`:

```sh
./lex setup --addr 127.0.0.1:8420 --data ./data --json
```
