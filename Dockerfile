# syntax=docker/dockerfile:1
# Lex media server.
#   docker build -t lex .                      (native arch)
#   docker buildx build --platform linux/arm64 -t lex .
#
# FFmpeg is compiled here instead of installed from apt. The distribution
# packages enable every optional library (LLVM/Mesa via libplacebo, speech
# synthesis, SDL, x265, ...), which made the image over 500 MB; Lex needs only
# FFmpeg's built-in components plus x264, dav1d, zimg, chromaprint, libdrm and
# GnuTLS (https, for Live TV channels from the internet).
# On arm64 the source carries Raspberry Pi patches, which add the
# Pi's hardware HEVC decoder (-hwaccel drm). Build with --build-arg
# RPI_FFMPEG=no for plain upstream FFmpeg on other arm64 boards.

# Both the container and Linux downloads embed this UI. Build it natively
# even when cross-compiling the Go server for a different architecture.
FROM --platform=$BUILDPLATFORM oven/bun:1.5.0@sha256:01967713f1169462f5d7a800801b3371a1061262bb44b9425a9049cee5d8eed8 AS ui
WORKDIR /src
COPY scripts/build-ui.mjs scripts/build-ui.mjs
COPY web/static ./web/static
RUN bun scripts/build-ui.mjs /out/static

FROM --platform=$BUILDPLATFORM golang:1.26.12-trixie AS build
# COMMIT labels the build (the .git directory isn't part of the build context);
# the version number itself comes from internal/version/VERSION.
WORKDIR /src
ARG TARGETOS TARGETARCH
COPY go.mod go.sum ./
RUN go mod download
# Compiles the standard library and the big dependencies, so that a change to
# Lex only compiles Lex. Any that are missing here are compiled below.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath std modernc.org/sqlite github.com/deepteams/webp golang.org/x/image/draw golang.org/x/image/webp
RUN apt-get update && apt-get install -y --no-install-recommends brotli
COPY scripts/precompress.sh scripts/precompress.sh
COPY web/embed.go ./web/embed.go
COPY --from=ui /out/static ./web/static
RUN bash scripts/precompress.sh
COPY cmd ./cmd
COPY internal ./internal
ARG COMMIT=
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X lex/internal/version.Commit=$COMMIT" -o /out/lex ./cmd/lex

# FFmpeg is compiled on the build machine's architecture, cross-compiling for
# the target, so CI doesn't compile it under QEMU. (The native gcc builds
# FFmpeg's build-time helper tools.)
FROM --platform=$BUILDPLATFORM debian:trixie AS ffmpeg
ARG TARGETARCH
ARG RPI_FFMPEG=yes
ARG FFMPEG_VERSION=9.1
ARG FFMPEG_SHA256=0ac7c9b9806b58eda00a528dcba316a2f33d291d949438900efa811d04b051bd
COPY docker/ffmpeg-rpi.sh /tmp/
RUN set -eux; \
    build_arch="$(dpkg --print-architecture)"; \
    case "$TARGETARCH" in \
      arm64) triplet=aarch64-linux-gnu; arch=aarch64 ;; \
      amd64) triplet=x86_64-linux-gnu; arch=x86_64 ;; \
      *) echo "unsupported TARGETARCH $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    rpi=no; \
    if [ "$TARGETARCH" = "arm64" ] && [ "$RPI_FFMPEG" = "yes" ]; then rpi=yes; fi; \
    if [ "$build_arch" = "$TARGETARCH" ]; then \
      toolchain="gcc libc6-dev"; cross=""; \
    else \
      dpkg --add-architecture "$TARGETARCH"; \
      toolchain="gcc libc6-dev crossbuild-essential-$TARGETARCH"; \
      cross="--enable-cross-compile --cross-prefix=$triplet- --target-os=linux"; \
    fi; \
    devs="libx264-dev libdav1d-dev libzimg-dev libchromaprint-dev libdrm-dev libgnutls28-dev zlib1g-dev libbz2-dev liblzma-dev"; \
    if [ "$rpi" = "yes" ]; then devs="$devs libudev-dev"; fi; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates curl make patch diffutils pkgconf $toolchain; \
    if [ "$TARGETARCH" = "amd64" ]; then apt-get install -y --no-install-recommends nasm; fi; \
    apt-get install -y --no-install-recommends $(for p in $devs; do echo "$p:$TARGETARCH"; done); \
    mkdir /src; cd /src; \
    curl --retry 3 --retry-all-errors -fsSLo ffmpeg.tar.gz "https://codeload.github.com/FFmpeg/FFmpeg/tar.gz/refs/tags/n${FFMPEG_VERSION}"; \
    echo "$FFMPEG_SHA256  ffmpeg.tar.gz" | sha256sum -c -; \
    tar -xzf ffmpeg.tar.gz --strip-components=1; \
    rpi_flags=""; \
    if [ "$rpi" = "yes" ]; then \
      sh /tmp/ffmpeg-rpi.sh; \
      rpi_flags="--enable-v4l2-request --enable-libudev --enable-sand"; \
    fi; \
    # Keep the exact source tree, including any Pi changes, for release downloads.
    tar cf /ffmpeg-source.tar -C /src .; \
    # Everything built into FFmpeg (decoders, demuxers, filters, ...) stays;
    # only external libraries are opt-in. lavfi is the one input device Lex
    # uses (test sources); the rest of libavdevice is left out.
    PKG_CONFIG_LIBDIR="/usr/lib/$triplet/pkgconfig:/usr/share/pkgconfig" \
    ./configure $cross --arch=$arch --pkg-config=pkg-config \
      --prefix=/usr/local --toolchain=hardened \
      --enable-gpl --enable-shared --disable-static \
      --disable-doc --disable-ffplay --disable-debug --disable-autodetect \
      --disable-indevs --enable-indev=lavfi --disable-outdevs \
      --enable-pthreads --enable-zlib --enable-bzlib --enable-lzma --enable-iconv \
      --enable-v4l2-m2m --enable-libdrm \
      --enable-libx264 --enable-libdav1d --enable-libzimg --enable-chromaprint --enable-gnutls \
      $rpi_flags; \
    make -j"$(nproc)"; \
    make install DESTDIR=/out; \
    rm -rf /out/usr/local/include /out/usr/local/share /out/usr/local/lib/pkgconfig

FROM debian:trixie-slim AS runtime
LABEL org.opencontainers.image.source="https://github.com/myNameArnav/lex" \
      org.opencontainers.image.title="Lex" \
      org.opencontainers.image.description="Lightweight self-hosted media server for small Linux hosts such as the Raspberry Pi" \
      org.opencontainers.image.licenses="MIT"
ARG TARGETARCH
ARG RPI_FFMPEG=yes
# Raspberry Pi archive keys (from the raspberrypi-archive-keyring package;
# the key published on their website only has SHA-1 bindings, which trixie
# rejects).
COPY docker/raspberrypi-archive-*.pgp /usr/share/keyrings/
# Runtime libraries for the FFmpeg build above, plus vcgencmd on the Pi.
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates tzdata \
      libx264-164 libdav1d7 libzimg2 libchromaprint1 libdrm2 libgnutls30t64 libudev1 libbz2-1.0 liblzma5 zlib1g; \
    if [ "$TARGETARCH" = "arm64" ] && [ "$RPI_FFMPEG" = "yes" ]; then \
      echo "deb [signed-by=/usr/share/keyrings/raspberrypi-archive-keyring.pgp,/usr/share/keyrings/raspberrypi-archive-automatic.pgp] https://archive.raspberrypi.com/debian trixie main" > /etc/apt/sources.list.d/raspberrypi.list; \
      apt-get update; \
      apt-get install -y --no-install-recommends raspi-utils-core || true; \
    fi; \
    rm -rf /var/lib/apt/lists/*; \
    useradd --uid 1000 --user-group --no-create-home --home-dir /data lex; \
    usermod -aG video lex; \
    mkdir -p /data && chmod 0700 /data && chown lex:lex /data
COPY --from=ffmpeg /out/usr/local/ /usr/local/
# Live TV reads https streams (HLS, often with AES keys): fail the build
# without what that needs.
RUN ldconfig && ffmpeg -hide_banner -version >/dev/null && ffprobe -hide_banner -version >/dev/null \
    && ffmpeg -hide_banner -protocols 2>/dev/null | grep -qx '  https' \
    && ffmpeg -hide_banner -protocols 2>/dev/null | grep -qx '  crypto' \
    && ffmpeg -hide_banner -bsfs 2>/dev/null | grep -qx 'aac_adtstoasc' \
    && ffmpeg -hide_banner -demuxers 2>/dev/null | grep -q ' hls '
# A generic DRM device alone does not mean the HEVC decoder supports it.
RUN if [ "$TARGETARCH" = "arm64" ] && [ "$RPI_FFMPEG" = "yes" ]; then \
      ffmpeg -hide_banner -h decoder=hevc 2>&1 | grep -q 'Supported hardware devices:.*drm' && \
      ffmpeg -hide_banner -encoders 2>/dev/null | grep -q ' h264_v4l2m2m '; \
    fi
# Export native downloads separately. Keep packaging tools out of the image.
FROM runtime AS package
COPY --from=ffmpeg /ffmpeg-source.tar /sources/
COPY docker/package-linux.sh /sources/docker/
RUN mkdir -p /bundle/lex && bash /sources/docker/package-linux.sh
COPY Dockerfile /sources/
COPY scripts/linux-releases.sh /sources/scripts/
COPY docker/ffmpeg-rpi.sh /sources/docker/
COPY LICENSE THIRD_PARTY_NOTICES.md deploy/lex.service /bundle/lex/

FROM scratch AS download
COPY --from=package /bundle/lex /lex
COPY --from=build /out/lex /lex/lex
COPY --from=package /sources /sources

# Run the same executable as the native download, with the runtime stage’s
# FFmpeg and libraries already on the system paths.
FROM runtime
COPY --from=build /out/lex /usr/local/bin/lex
ENV LEX_ADDR=:8420 LEX_DATA=/data GOMEMLIMIT=96MiB GOGC=50
USER lex
EXPOSE 8420
VOLUME ["/data"]
HEALTHCHECK --interval=60s --timeout=10s --start-period=30s CMD ["lex", "-healthcheck"]
ENTRYPOINT ["lex"]
