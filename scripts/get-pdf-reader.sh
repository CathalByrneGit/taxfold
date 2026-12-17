#!/usr/bin/env bash
# Downloads what taxfold needs to read scanned PDF statements itself: ONNX
# Runtime (MIT, from Microsoft) and two models from Pleias-OCR (MIT, from
# Hugging Face). Every file is pinned to a version and checked before use.
set -euo pipefail

[ "$(uname -s)-$(uname -m)" = "Linux-x86_64" ] || { echo "This script is for Linux on x86-64; see the README." >&2; exit 1; }

dir="${TAXFOLD_OCR_DIR:-$HOME/models/pdf}"
ort=1.32.0
hf=https://huggingface.co/PleIAs/Pleias-OCR/resolve/c156e83be3c54dd39a61e2645a4c7bdc9a6da2c3/onnx

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
get() { # url file sha256
	echo "  $2"
	curl -fsSL -o "$tmp/$2" "$1"
	echo "$3  $tmp/$2" | sha256sum -c --quiet || { echo "$2 is not the file that was expected; nothing was installed." >&2; exit 1; }
}

echo "Downloading to $dir"
get "https://github.com/microsoft/onnxruntime/releases/download/v$ort/onnxruntime-linux-x64-$ort.tgz" ort.tgz bb169b7e374731730d2ae406fb39de7be4b315f413a9132efe896261c31bb503
get "$hf/det.onnx" det.onnx 99f7fac15b80f93a7baa1116d0f95dc4a11376747afd24459e7418e6850bfa63
get "$hf/rec_base.onnx" rec_base.onnx 9497f6f647c9c6e4e16ab635427a2675e419dacdb9fca310cc9860aadfa72a9e
get "$hf/vocabs.json" vocabs.json 1b827be666595c2f5e573a30416eeaa1facf54aea063f7fc53ce829c3334fe18
tar -xzf "$tmp/ort.tgz" -C "$tmp" "onnxruntime-linux-x64-$ort/lib/libonnxruntime.so.$ort"

mkdir -p "$dir"
install -m 644 "$tmp/onnxruntime-linux-x64-$ort/lib/libonnxruntime.so.$ort" "$dir/libonnxruntime.so"
install -m 644 "$tmp/det.onnx" "$tmp/rec_base.onnx" "$tmp/vocabs.json" "$dir/"
echo "Done. In taxfold: Settings, AI, Reading PDFs, choose Pleias-OCR."
