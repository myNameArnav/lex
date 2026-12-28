#!/usr/bin/env bash
# Exercise the bootstrap with an ephemeral signer and offline release fixtures.
set -euo pipefail
root=$PWD
source install.sh
test "$(bundle_target x86_64 '')" = amd64
test "$(bundle_target aarch64 'Raspberry Pi 4 Model B')" = arm64-rpi
test "$(bundle_target aarch64 'Other board')" = arm64
if bundle_target armv7l ''; then exit 1; fi
openssl pkey -pubin -in cmd/lex/release.pub -noout
sed -n '/^-----BEGIN PUBLIC KEY-----/,/^-----END PUBLIC KEY-----/p' install.sh | cmp - cmd/lex/release.pub
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
cd "$fixture"
mkdir -p existing/current
touch existing/managed existing/current/lex
chmod +x existing/current/lex
if check_existing_install existing; then exit 1; fi
rm existing/managed
check_existing_install existing
# Keep offline tests independent of any live installation on this host.
export fixture
export LEX_RELEASE_KEY
LEX_RELEASE_KEY=$(openssl genpkey -algorithm ED25519)
printf '%s\n' "$LEX_RELEASE_KEY" | openssl pkey -pubout > test.pub
sed -e 's|check_existing_install /opt/lex|check_existing_install "$fixture/existing"|' -e "s|$(sed -n 2p "$root/cmd/lex/release.pub")|$(sed -n 2p test.pub)|" "$root/install.sh" > test.sh
mkdir lex
printf '%s\n' '#!/bin/sh' 'echo "$*" > "$fixture/result"' > lex/lex
chmod +x lex/lex
echo '# v1.2.3' > checksums.txt
for target in amd64 arm64 arm64-rpi; do
    file=lex-linux-$target.tar.gz
    tar czf "$file" lex
    sha256sum "$file" >> checksums.txt
done
bash "$root/scripts/sign-release.sh" test.pub
unset LEX_RELEASE_KEY
curl() {
    local url=${@: -3:1}
    echo "$url" >> "$fixture/urls"
    cp "$fixture/${url##*/}" "${@: -1}"
}
sudo() { "$@"; }
export -f curl sudo
run_test() { bash -c 'source ./test.sh; install_lex "$@"' bash "$@"; }
touch existing/managed
if run_test; then exit 1; fi
test ! -e urls
rm existing/managed
run_test | tee progress.log
grep -q "Verifying the downloaded archive" progress.log
grep -q "Extracting Lex" progress.log
grep -qx install result
rm result
grep -q '/latest/download/checksums.txt$' urls
: > urls
run_test --version 1.2.3
grep -qx install result
grep -q '/download/v1.2.3/checksums.txt$' urls
rm result
run_test --port 9000 --version 1.2.3 --yes
grep -qx 'install --port 9000 --yes' result
rm result
if run_test --version v1.2.4; then exit 1; fi
: > urls
if run_test --version ../invalid; then exit 1; fi
if run_test --unknown; then exit 1; fi
if run_test --version; then exit 1; fi
if run_test --port; then exit 1; fi
if run_test --port 80; then exit 1; fi
if run_test --port 70000; then exit 1; fi
test ! -s urls
test ! -e result
for file in *.tar.gz; do echo corruption >> "$file"; done
if run_test; then exit 1; fi
echo corruption >> checksums.txt
if run_test; then exit 1; fi
test ! -e result
