#!/bin/bash
# Only in the disposable, network-isolated Debian container from linux-releases.sh.
set -euo pipefail
[[ -f /.dockerenv && -x /download/lex && ! -e /usr/bin/systemctl && ! -e /opt/lex ]]
mkdir -p /run/systemd/system /etc/systemd/system
# Stand in for the missing service manager. Run the real server and doctor
# under the unprivileged service account using the installed files.
cat >/usr/bin/systemctl <<'MOCK'
#!/bin/bash
set -eu
echo "$*" >> /tmp/actions
case "$1" in
    show)
        case "$3" in
            LoadState) echo not-found ;;
            FragmentPath) echo /etc/systemd/system/lex.service ;;
            DropInPaths) echo "" ;;
        esac ;;
    enable)
        cd /
        setpriv --reuid=lex --regid=lex --init-groups /opt/lex/current/lex -addr 127.0.0.1:8240 -data /var/lib/lex >/tmp/server.log 2>&1 &
        echo $! >/tmp/lex-pid ;;
    is-active) kill -0 "$(cat /tmp/lex-pid)" ;;
    disable) kill "$(cat /tmp/lex-pid)" ;;
esac
MOCK
chmod +x /usr/bin/systemctl
ln -s /usr/bin/systemctl /usr/bin/journalctl
/download/lex install
lex doctor
lex status
lex logs
for action in stop start restart; do
    lex "$action"
    grep -qx "$action lex.service" /tmp/actions
done
grep -qx -- '--no-pager status lex.service' /tmp/actions
grep -qx -- '--no-pager -n 100 -u lex.service' /tmp/actions

# Set up from start to finish without a terminal, as an AI agent would.
mkdir -p /srv/private/movies
chmod 700 /srv/private
lex setup --json </dev/null | grep -q '"setupRequired": true'
if lex setup --movies /srv/private/movies --json </dev/null; then exit 1; fi
head -c 18 /dev/urandom | base64 >/tmp/password
# The lex account can't enter /srv/private: refuse, and say what to run.
if lex setup --admin admin --password-file /tmp/password --movies /srv/private/movies --json </dev/null >/tmp/setup; then exit 1; fi
grep -q 'setfacl -m u:lex:x /srv/private"' /tmp/setup
chmod 711 /srv/private
lex setup --admin admin --password-file /tmp/password --movies /srv/private/movies --set serverName=Test --json </dev/null >/tmp/setup
grep -q 'Created library' /tmp/setup
lex setup --admin admin --movies /srv/private/movies --set serverName=Test --json </dev/null >/tmp/setup
grep -q '"changes": \[\]' /tmp/setup
lex doctor --json | grep -q '"ok": true'
# Nothing root made may be left where the service has to write.
test -z "$(find /var/lib/lex ! -user lex)"
# No session outlives its command: only this one is listed.
test "$(lex api GET /api/admin/devices | grep -o '"prefix"' | wc -l)" = 1
# Another account gets a clear refusal instead of a prompt.
if setpriv --reuid=65534 --regid=65534 --clear-groups lex setup --json --wait 1s >/tmp/refused; then exit 1; fi
grep -q 'sudo lex' /tmp/refused
