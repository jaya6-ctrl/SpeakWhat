#!/bin/sh
# Back up PostgreSQL plus the persistent secrets and TLS material.
# Files stay under git-ignored backups/; keep them private and copy them off-host.
set -eu
cd "$(dirname "$0")/../.."
umask 077
mkdir -p backups/database
archive="backups/database/$(date -u +%Y%m%dT%H%M%SZ).dump"
docker compose exec -T postgres sh -c 'export PGPASSWORD="$(cat /secrets/postgres_password)"; exec pg_dump -h 127.0.0.1 -U speakwhat -d speakwhat -Fc' > "$archive.tmp"
mv "$archive.tmp" "$archive"
echo "Database backup: $archive"
metadata="${archive%.dump}-secrets-certs.tar.gz"
docker compose --profile maintenance run --rm -T --no-deps backup > "$metadata.tmp"
mv "$metadata.tmp" "$metadata"
echo "Secrets/certificates backup: $metadata (keep private and copy off-server)"
