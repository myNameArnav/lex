#!/bin/sh
# Apply the Pi maintainer's changes relative to pristine 9.0.3 to the
# unpacked 9.1 source. Retire this bridge when a 9.1 Pi package is available.
set -eu
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
ref=3d2e4f437aa9b4895de92d1175e3bd2a525d1df1
curl --retry 3 --retry-all-errors -fsSL https://codeload.github.com/FFmpeg/FFmpeg/tar.gz/refs/tags/n9.0.3 -o "$tmp/base.tar.gz"
curl --retry 3 --retry-all-errors -fsSL "https://codeload.github.com/jc-kynesim/rpi-ffmpeg/tar.gz/$ref" -o "$tmp/pi.tar.gz"
(
    cd "$tmp"
    echo "c29fc47a22563cefcb860cdd38c9defbf839d6ea81604229dda95415caca996f  base.tar.gz" | sha256sum -c -
    echo "2da6c368207f6c22ebe3c73bc352089ca6811d7d2eb43d04dd286fa69a168e62  pi.tar.gz" | sha256sum -c -
    tar xf base.tar.gz
    mkdir pi
    tar xf pi.tar.gz -C pi --strip-components=1
    diff -rN -U1 -x .gitignore -x .gitattributes -x VERSION -x tests FFmpeg-n9.0.3 pi >pi.patch || test "$?" = 1
    # Only adjust unchanged context lines. 9.1 inserted libcurl and the
    # NVDEC CUARRAY backend at the same insertion points as the Pi changes.
    sed -i '
        /^     libxcb$/s/libxcb/libcurl/
        /^ hevc_nvdec_hwaccel_select=/s/nvdec/nvdec_cuarray/
        /^ extern .*ff_hevc_nvdec_hwaccel;/s/nvdec/nvdec_cuarray/
        /^ .*CONFIG_HEVC_NVDEC_HWACCEL +/s/NVDEC/NVDEC_CUARRAY/
        /^ .*_nvdec_hwaccel)$/s/CUDA,         CUDA/CUARRAY,      CUDA/
        /^ .*_nvdec_hwaccel)$/s/_nvdec_hwaccel/_nvdec_cuarray_hwaccel/
    ' pi.patch
)
patch --batch --fuzz=0 -p1 < "$tmp/pi.patch"
# The Pi encoder calls avpriv_report_missing_feature outside the upstream
# conditional. Include the declaring header explicitly on 9.1.
sed -i '/^#include "libavutil\/mem.h"/a #include "libavutil/internal.h"' libavcodec/v4l2_m2m_enc.c
