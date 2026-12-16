#!/usr/bin/env bash
set -euo pipefail
umask 077

root="${HOME}/verified-delivery"
candidate="${1:?release directory required}"
image="${2:?image digest required}"
registry_user="${3:-}"
[[ "$candidate" =~ ^[0-9]+-[0-9]+$ ]]
[[ "$image" =~ ^ghcr\.io/[a-z0-9._/-]+@sha256:[a-f0-9]{64}$ ]]
cd "$root"
exec 9>.deploy.lock
flock -x 9

release="releases/$candidate"
test -f "$release/compose.yaml"
test -f "$root/.env"
ln -sfn "$root/.env" "$release/.env"
previous="$(readlink current || true)"
previous_image=""
if [[ -n "$previous" ]]; then
  previous_image="$(cat "$previous/image")"
fi
printf '%s\n' "$image" > "$release/image"

compose() {
  local directory="$1" digest="$2"
  shift 2
  FACTORY_IMAGE="$digest" docker compose --env-file "$root/.env" -p verified-delivery -f "$directory/compose.yaml" "$@"
}

if [[ -n "$registry_user" ]]; then
  original_config="${DOCKER_CONFIG:-$HOME/.docker}"
  export DOCKER_CONFIG
  DOCKER_CONFIG="$(mktemp -d)"
  trap 'rm -r "$DOCKER_CONFIG"' EXIT
  # Preserve a user-installed Compose plugin while isolating registry credentials.
  if [[ -x "$original_config/cli-plugins/docker-compose" ]]; then
    mkdir -p "$DOCKER_CONFIG/cli-plugins"
    ln -s "$original_config/cli-plugins/docker-compose" "$DOCKER_CONFIG/cli-plugins/docker-compose"
  fi
  docker login ghcr.io --username "$registry_user" --password-stdin
fi

compose "$release" "$image" config --quiet
compose "$release" "$image" pull
if compose "$release" "$image" up -d --no-build --wait --wait-timeout 150; then
  ln -sfn "$release" ".current-$candidate"
  mv -Tf ".current-$candidate" current
  exit 0
fi

if [[ -n "$previous" ]]; then
  echo "Candidate failed readiness. Restoring the previous release." >&2
  compose "$previous" "$previous_image" up -d --no-build --wait --wait-timeout 150
fi
exit 1
