#!/bin/sh
# Runs once after the backend is healthy. Creates one private, single-use invite
# code for the first account. The code lives in the persistent secrets volume,
# so re-running setup preserves the same code. Additional codes are created
# with deploy/oneclick/invite.sh.
set -eu
umask 077
export PGHOST=postgres PGUSER=speakwhat PGDATABASE=speakwhat
export PGPASSWORD="$(cat /secrets/postgres_password)"
if [ ! -s /secrets/first_invite ]; then
  od -An -N16 -tx1 /dev/urandom | tr -d ' \n' > /secrets/first_invite.tmp
  mv /secrets/first_invite.tmp /secrets/first_invite
fi
# Readable by the postgres container so operators can retrieve it with
# `docker compose exec -T postgres cat /secrets/first_invite`.
chmod 644 /secrets/first_invite
psql -v ON_ERROR_STOP=1 -v invite="$(cat /secrets/first_invite)" <<'SQL'
BEGIN;
INSERT INTO invite_codes(id, code) VALUES(gen_random_uuid(), :'invite') ON CONFLICT(code) DO NOTHING;
COMMIT;
SQL
echo 'First-use invite prepared. Read it with: docker compose exec -T postgres cat /secrets/first_invite'
