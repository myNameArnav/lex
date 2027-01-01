Install the signed Linux bundle with the [installer](https://github.com/myNameArnav/lex/blob/main/install.sh).

```sh
curl -fsSL https://raw.githubusercontent.com/myNameArnav/lex/main/install.sh | bash
```

Use `lex status`, `lex logs`, `sudo lex doctor` and `lex update --check` for
diagnostics and update checks.

For manual installation, download `lex-linux-amd64.tar.gz` for Intel/AMD, `lex-linux-arm64-rpi.tar.gz`
for 64-bit Raspberry Pi OS or `lex-linux-arm64.tar.gz` for other ARM64 hosts.
Each includes FFmpeg and FFprobe for Debian 13 or compatible systems.
See the [install guide](https://github.com/myNameArnav/lex/blob/main/docs/install.md#linux-downloads)
for signature and checksum verification and first setup. Inside the extracted directory,
use `sudo ./lex install` for a new systemd service and `sudo lex update`
for future releases. Run `lex help` for command details. `sudo lex uninstall`
removes the service and keeps your data. Matching `-sources.tar.gz` files
contain the media tools’ sources and build instructions.

For Android phones, tablets and TVs, download `lex-android.apk`. It connects to
your own Lex server. Its version can be older than this release's: it only
changes when the app does.

This release is published as a `linux/arm64` container image (64-bit Raspberry Pi OS and other 64-bit ARM Linux):

```sh
podman pull ghcr.io/mynamearnav/lex:latest
```

Lex was built by large language models; see the AI disclosure in the README.
