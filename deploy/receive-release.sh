#!/usr/bin/env bash
set -euo pipefail
umask 077

# This is an OpenSSH forced command. The caller controls only the release ID,
# the digest of an image from this repository, and the registry login.
command_text="${SSH_ORIGINAL_COMMAND:-}"
pattern='^release ([0-9]+-[0-9]+) (ghcr\.io/abiywondimu5758/verified-delivery-harness@sha256:[a-f0-9]{64}) ([A-Za-z0-9_-]+)$'
if [[ ! "$command_text" =~ $pattern ]]; then
  echo 'Only deployment of verified-delivery-harness image digests is allowed.' >&2
  exit 2
fi
release="${BASH_REMATCH[1]}"
image="${BASH_REMATCH[2]}"
registry_user="${BASH_REMATCH[3]}"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
target="$HOME/verified-delivery/releases/$release"
mkdir -p "$target"
install -m 600 "$script_dir/compose.yaml" "$target/compose.yaml"
exec /bin/bash "$script_dir/release.sh" "$release" "$image" "$registry_user"
