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
