#!/bin/bash
# Runs in the target Debian runtime stage. Keep the host loader and glibc
# together, and ship all other dependencies under their requested SONAME.
set -euo pipefail
cd /bundle/lex
mkdir bin lib licenses
cp /usr/local/bin/{ffmpeg,ffprobe} bin/
cp /usr/share/common-licenses/{GPL*,LGPL*} licenses/
tar -xf /sources/ffmpeg-source.tar -C licenses ./COPYING.GPLv2 ./LICENSE.md

sed -i 's/^Types: deb$/Types: deb deb-src/' /etc/apt/sources.list.d/debian.sources
apt-get update
apt-get install -y --no-install-recommends patchelf
ldd bin/ffmpeg bin/ffprobe > /tmp/dependencies
awk '$2 == "=>" && $3 ~ /^\// {print $1, $3}' /tmp/dependencies | sort -u > /tmp/libs
while read -r soname path; do
    if [[ $path != /usr/local/lib/* ]]; then
        owner=$(dpkg-query -S "$(readlink -f "$path")")
        pkg=${owner%%:*}
        [[ $pkg != libc6 ]] || continue
        cp -L "/usr/share/doc/$pkg/copyright" "licenses/$pkg.copyright"
        dpkg-query -W -f='${source:Package}=${source:Version}\n' "$pkg" >> /tmp/packages
    fi
    cp -L "$path" "lib/$soname"
done < /tmp/libs

# DT_RPATH also applies to indirect dependencies. Avoid changing Lex's
# environment or the library search path of unrelated child processes.
patchelf --force-rpath --set-rpath '$ORIGIN/../lib' bin/ffmpeg bin/ffprobe
cd /sources
sort -u /tmp/packages > packages.txt
xargs -r apt-get source --download-only --only-source < packages.txt
