#!/usr/bin/env bash
set -euo pipefail
umask 077

root="$HOME/verified-delivery"
cd "$root"
test -f .env && test -f current/image
[[ -t 0 ]] || { echo "Run this in an interactive VPS terminal." >&2; exit 1; }

read -r -s -p 'Sim Hours endpoint signing secret: ' signing_key
printf '\n'
[[ "$signing_key" =~ ^whsec_[A-Za-z0-9+/=]+$ ]] || { echo "Expected a whsec_ signing secret." >&2; exit 1; }
read -r -p 'Model provider (gemini or groq): ' provider
case "$provider" in
  gemini) prefix=GEMINI ;;
  groq) prefix=GROQ ;;
  *) echo "Choose gemini or groq." >&2; exit 1 ;;
esac
read -r -p 'Model ID: ' model
read -r -s -p 'Model API key: ' model_key
printf '\n'
[[ "$model" =~ ^[A-Za-z0-9./_:-]+$ && "$model_key" =~ ^[A-Za-z0-9._-]+$ ]] || {
  echo "Expected a provider model ID and API key." >&2
  exit 1
}

exec 9>.deploy.lock
flock -x 9
candidate="$(mktemp .env.candidate.XXXXXX)"
previous="$(mktemp .env.previous.XXXXXX)"
trap 'rm -f -- "$candidate" "$previous"' EXIT
cp .env "$previous"
awk -F= -v model="$prefix"_MODEL -v key="$prefix"_API_KEY '
  $1 != "STOP_MUTATIONS" && $1 != "SIMHOURS_SIGNING_SECRET" && $1 != model && $1 != key
' .env > "$candidate"
{
  printf 'STOP_MUTATIONS=false\n'
  printf 'SIMHOURS_SIGNING_SECRET=%s\n' "$signing_key"
  printf '%s_MODEL=%s\n' "$prefix" "$model"
  printf '%s_API_KEY=%s\n' "$prefix" "$model_key"
} >> "$candidate"

restart_factory() {
  FACTORY_IMAGE="$(cat current/image)" docker compose --env-file "$root/.env" -p verified-delivery \
    -f current/compose.yaml up -d --no-build --wait --wait-timeout 90 factory
}

mv "$candidate" .env
if ! restart_factory; then
  echo "The candidate failed readiness. Restoring the previous environment." >&2
  mv "$previous" .env
  restart_factory
  exit 1
fi
echo "Factory is healthy. Run Check health and Check contract in Sim Hours."
