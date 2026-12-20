#!/bin/sh
# Apply source updates to a running deployment without touching persistent data.
# Pull the new source first, then run this from the repository root.
set -eu
cd "$(dirname "$0")/../.."
docker compose config --quiet
docker compose run --rm --no-deps frontend-build
docker compose restart backend
docker compose up -d --wait --wait-timeout 900 backend
docker compose restart frontend
echo 'Source update complete. Verify with: docker compose ps && curl -fsS https://<APP_DOMAIN>/health'
