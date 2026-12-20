#!/bin/sh
set -eu
export PORT=8080
export DATABASE_URL="postgres://speakwhat:$(cat /secrets/postgres_password)@postgres:5432/speakwhat?sslmode=disable"
export REDIS_ADDR=redis:6379
export REDIS_PASSWORD="$(cat /secrets/redis_password)"
export JWT_SECRET="$(cat /secrets/jwt_secret)"
export LIVEKIT_URL=http://livekit:7880
export LIVEKIT_API_KEY=speakwhat
export LIVEKIT_API_SECRET="$(cat /secrets/livekit_secret)"
echo 'Compiling mounted backend source...'
go build -p 2 -trimpath -o /tmp/speakwhat-server ./cmd/server
exec /tmp/speakwhat-server
