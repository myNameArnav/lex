# Embedded by service.go. Run only from a verified Linux release bundle.
set -euo pipefail
umask 022
action=$1
src=$2
target=$3
port=$4
root=/opt/lex
unit=/etc/systemd/system/lex.service
cli=/usr/local/bin/lex
data=/var/lib/lex
retained=/var/lib/lex.retained
reuse=no
die() { echo "$*" >&2; exit 1; }
[[ $(cat "$src/target") == "$target" ]] || die "Wrong release variant"
[[ -d /run/systemd/system ]] || die "Lex installation requires systemd"
if [[ $action == install ]]; then
    for path in "$root" "$cli" "$unit"; do
        [[ ! -e $path && ! -L $path ]] || die "Existing installation or data at $path. Leaving it untouched."
    done
    [[ $(systemctl show -p LoadState --value lex.service) == not-found ]] || die "lex.service already exists"
    # The service user cannot create this marker in the root-owned parent.
    if [[ -f $retained && ! -L $retained && $(stat -c %u "$retained") == 0 ]]; then
        [[ -d $data && ! -L $data && $(stat -c %u:%g "$data") == "$(cat "$retained")" &&
           $(stat -c %U:%G "$data") == lex:lex ]] || die "Retained Lex data or account has changed"
        reuse=yes
    elif [[ -e $data || -L $data || -e $retained || -L $retained ]]; then
        die "Existing data at $data. Leaving it untouched."
    elif id lex >/dev/null 2>&1 || getent group lex >/dev/null; then
        die "Existing lex user or group. Use the manual service instructions."
    fi
    mkdir -p /opt /usr/local/bin
    mkdir "$root"
else
    [[ -f $root/managed && -f $unit && $(readlink "$cli") == "$root/current/lex" ]] ||
        die "This service was not created by lex install"
    if [[ $action == update || $action == check-lan ]]; then
        # Updates keep the existing unit, including any LAN binding.
        port=$(sed -nE 's/^ExecStart=.* -addr [^ ]*:([0-9]+) .*/\1/p' "$unit")
        [[ $port =~ ^[0-9]+$ ]] || die "Cannot determine the Lex port from $unit"
    fi
    old=$(readlink "$root/current")
    [[ $old =~ ^release\.[a-zA-Z0-9]+$ ]] || die "Unexpected installed release path"
fi

socket=/etc/systemd/system/lex-update.socket
worker=/etc/systemd/system/lex-update@.service
disabled=$root/web-updates-disabled
enable_web() {
    if [[ -e $socket || -L $socket || -e $worker || -L $worker ]]; then
        echo "Found web update units that Lex didn't create. Leaving them as they are." >&2
        return 1
    fi
    cat > "$worker" <<'UNIT'
# Managed by Lex web updates
[Unit]
Description=Install signed Lex update
[Service]
ExecStart=/opt/lex/current/lex update --from-socket
StandardInput=socket
StandardOutput=journal
StandardError=journal
RuntimeMaxSec=20min
UNIT
    cat > "$socket" <<'UNIT'
# Managed by Lex web updates
[Unit]
Description=Lex update requests
[Socket]
ListenStream=/run/lex-update.sock
SocketUser=lex
SocketMode=0600
Accept=yes
MaxConnections=1
RemoveOnStop=yes
[Install]
WantedBy=sockets.target
UNIT
    systemctl daemon-reload
    systemctl enable --now lex-update.socket
}

setup_web() {
    [[ ! -e $disabled ]] || return 0
    if [[ ! -e $socket && ! -e $worker ]]; then
        enable_web
    elif [[ ! -L $socket && ! -L $worker ]] &&
        grep -Fxq '# Managed by Lex web updates' "$socket" &&
        grep -Fxq '# Managed by Lex web updates' "$worker"; then
        systemctl enable --now lex-update.socket
    else
        echo "Found web update units that Lex didn't create. Leaving them as they are." >&2
        return 1
    fi
}

if [[ $action == enable-web || $action == setup-web ]]; then
    if [[ $action == enable-web ]]; then rm -f -- "$disabled"; fi
    setup_web
    exit 0
fi

disable_web() {
    if [[ -e $socket || -e $worker ]]; then
        for path in "$socket" "$worker"; do
            [[ ! -L $path ]] && grep -Fxq '# Managed by Lex web updates' "$path" ||
                die "Unexpected web update unit at $path"
        done
        systemctl disable --now lex-update.socket
        rm -- "$socket" "$worker"
        systemctl daemon-reload
    fi
}
if [[ $action == disable-web ]]; then
    disable_web
    touch "$disabled"
    exit 0
fi

if [[ $action == uninstall ]]; then
    [[ ! -L $unit && $(systemctl show -p FragmentPath --value lex.service) == "$unit" ]] &&
        grep -q '^ExecStart=/opt/lex/current/lex ' "$unit" || die "Unexpected lex.service configuration"
    [[ -d $data && ! -L $data && $(stat -c %U:%G "$data") == lex:lex ]] ||
        die "Unexpected Lex data directory or owner"
    [[ ! -e $retained && ! -L $retained ]] || die "Unexpected retention marker"
    disable_web
    rm -f -- "$disabled"
    systemctl disable --now lex.service
    stat -c %u:%g "$data" > "$retained"
    rm -- "$unit" "$cli" "$root/current" "$root/managed"
    systemctl daemon-reload
    rm -rf -- "$root/$old"
    rmdir "$root" || echo "Kept extra files in $root." >&2
    echo "Lex is uninstalled. $data and the lex account are still there in case you reinstall."
    exit 0
fi

if [[ $action == lan || $action == check-lan ]]; then
    [[ ! -L $unit && $(systemctl show -p FragmentPath --value lex.service) == "$unit" &&
       -z $(systemctl show -p DropInPaths --value lex.service) ]] &&
        grep -Fxq "ExecStart=/opt/lex/current/lex -addr 127.0.0.1:$port -data /var/lib/lex" "$unit" ||
        die "Expected the default localhost service without overrides. Check systemctl cat lex.service"
    systemctl is-active --quiet lex.service || die "Start Lex first with sudo lex start"
    if [[ $action == check-lan ]]; then echo "$port"; exit 0; fi
fi

wait_ready() {
    echo "Waiting for Lex to respond on port $port…"
    for attempt in {1..30}; do
        if "$cli" -healthcheck -addr "127.0.0.1:$port" 2>/dev/null && systemctl is-active --quiet lex.service; then
            return 0
        fi
        if (( attempt % 5 == 0 && attempt < 30 )); then
            echo "Still waiting for Lex (health check $attempt of 30)…"
        fi
        sleep 1
    done
    return 1
}
if [[ $action == lan ]]; then
    echo "Restarting Lex so other devices can connect…"
    sed -i "s/-addr 127\.0\.0\.1:$port /-addr :$port /" "$unit"
    if systemctl daemon-reload && systemctl restart lex.service && wait_ready; then exit 0; fi
    sed -i "s/-addr :$port /-addr 127.0.0.1:$port /" "$unit"
    systemctl daemon-reload
    systemctl restart lex.service
    die "Lex didn't start with network access on. It's back to this machine only."
fi

# Copy only the release files, never a portable installation's data or cache.
next=$(mktemp -d "$root/release.XXXXXXXX")
switched=no
created=no
cleanup() {
    status=$?
    set +e
    if [[ $status != 0 ]]; then
        if [[ $action == install ]]; then
            if [[ $switched == yes ]]; then
                systemctl disable --now lex.service
                rm -f "$unit" "$cli" "$root/current" "$root/managed"
                systemctl daemon-reload
            fi
            if [[ $created == yes ]]; then
                if [[ ! -e $data ]] || rmdir "$data" 2>/dev/null; then
                    userdel lex
                else
                    stat -c %u:%g "$data" > "$retained"
                    echo "Lex didn't start. Kept $data and the lex account." >&2
                fi
            fi
        elif [[ $switched == yes ]]; then
            echo "The update failed. Going back to the previous release…" >&2
            ln -s "$old" "$root/rollback" && mv -Tf "$root/rollback" "$root/current" || exit 1
            if [[ $running == yes ]]; then
                systemctl reset-failed lex.service
                if systemctl restart lex.service && wait_ready; then
                    echo "The previous release is running again." >&2
                else
                    echo "The previous files are back, but Lex isn't running properly. See journalctl -u lex.service" >&2
                fi
            fi
        fi
        rm -rf -- "$next"
        rm -f "$root/pending"
        if [[ $action == install ]]; then rmdir "$root"; fi
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
echo "Copying Lex and media tools to $root…"
chmod 755 "$next"
install -m 755 "$src/lex" "$next/"
install -m 644 "$src"/{target,lex.service,LICENSE,THIRD_PARTY_NOTICES.md} "$next/"
mkdir "$next"/{lib,bin,licenses}
install -m 755 "$src"/bin/{ffmpeg,ffprobe} "$next/bin/"
install -m 644 "$src"/lib/* "$next/lib/"
install -m 644 "$src"/licenses/* "$next/licenses/"
echo "Checking that FFmpeg, FFprobe and Lex can run…"
"$next/bin/ffmpeg" -version >/dev/null
"$next/bin/ffprobe" -version >/dev/null
"$next/lex" -version
ln -s "${next##*/}" "$root/pending"
running=yes
if [[ $action == install ]]; then
    if [[ $reuse == no ]]; then
        echo "Creating the lex account and $data…"
        useradd --system --user-group --no-create-home --home-dir "$data" --shell /usr/sbin/nologin lex
        created=yes
        install -d -m 700 -o lex -g lex "$data"
        for group in video render; do
            if getent group "$group" >/dev/null; then usermod -aG "$group" lex; fi
        done
    fi
    switched=yes
    echo "Configuring the systemd service…"
    sed -e "s/127[.]0[.]0[.]1:8420/127.0.0.1:$port/" -e '/^SupplementaryGroups=/d' -e 's|/opt/lex/lex|/opt/lex/current/lex|' "$next/lex.service" > "$unit"
    ln -s "$root/current/lex" "$cli"
    touch "$root/managed"
    systemctl daemon-reload
else
    case $(systemctl show -p ActiveState --value lex.service) in
        active) running=yes ;;
        inactive|failed) running=no ;;
        *) die "Wait for lex.service to finish starting or stopping" ;;
    esac
fi
mv -Tf "$root/pending" "$root/current"
switched=yes
if [[ $action == install ]]; then
    echo "Enabling and starting lex.service…"
    systemctl enable --now lex.service
elif [[ $running == yes ]]; then
    systemctl restart lex.service
fi
if [[ $running == yes ]]; then
    wait_ready || die "Lex didn't start. See journalctl -u lex.service"
fi
trap - EXIT
# Configure only after successful startup. A helper failure must never
# roll back a healthy install or leave the old release behind.
set +e
( set -e; setup_web )
web_status=$?
set -e
if [[ $web_status != 0 ]]; then
    echo "Updating from Settings isn't available. Check lex-update.socket, then run sudo lex update --enable-web." >&2
fi
if [[ $action == update ]]; then
    rm -rf -- "$root/$old"
    echo "Lex is updated."
else
    if [[ $reuse == yes ]]; then rm -- "$retained"; fi
    echo "Lex is installed."
    echo "Give the lex user permission to read your media and open the folders above it."
fi
