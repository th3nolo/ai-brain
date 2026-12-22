#!/usr/bin/env bash
# Download only the two pinned files needed at runtime. No remote model code.
set -euo pipefail
umask 077
dest=${1:?usage: download.sh MODEL_DIRECTORY}
mkdir -p "$dest"
base=https://huggingface.co/sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2/resolve/e8f8c211226b894fcb81acc59f3b34ba3efd5f42
fetch_model_file() (
  local tmp
  tmp=$(mktemp "$dest/.download.XXXXXX")
  trap 'rm -f -- "$tmp"' EXIT
  curl -qfsSL --proto '=https' --proto-redir '=https' --retry 3 --max-time 900 "$base/$1" -o "$tmp"
  printf '%s  %s\n' "$2" "$tmp" | sha256sum -c -
  mv -T "$tmp" "$dest/${1##*/}"
  trap - EXIT
)
fetch_model_file tokenizer.json 2c3387be76557bd40970cec13153b3bbf80407865484b209e655e5e4729076b8
fetch_model_file onnx/model.onnx 10f7a088420252b26caf819236ca2c9d2987afd0fc06fec7553b542a5655a05a
