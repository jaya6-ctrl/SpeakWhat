#!/bin/sh
# Create one additional single-use invite code in a running deployment and print it.
# Run from anywhere: sh deploy/oneclick/invite.sh
set -eu
cd "$(dirname "$0")/../.."
code=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
[ "${#code}" -eq 32 ] || { echo 'failed to generate an invite code' >&2; exit 1; }
docker compose exec -T postgres sh -c '
set -eu
export PGPASSWORD="$(cat /secrets/postgres_password)"
psql -v ON_ERROR_STOP=1 -h 127.0.0.1 -U speakwhat -d speakwhat -tA -c "INSERT INTO invite_codes (id, code) VALUES (gen_random_uuid(), '\''$1'\'') ON CONFLICT (code) DO NOTHING RETURNING code;"
' sh "$code"
printf 'New single-use invite code: %s\n' "$code"
