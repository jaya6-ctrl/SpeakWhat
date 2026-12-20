#!/bin/sh
# First-run initialization for the one-click production stack.
# Generates persistent secrets once, renders the LiveKit config from .env, and
# renders the Traefik routes for APP_DOMAIN / TURN_DOMAIN into the routes volume.
set -eu
umask 077

: "${APP_DOMAIN:?APP_DOMAIN is required; set it in .env}"
: "${TURN_DOMAIN:?TURN_DOMAIN is required; set it in .env}"
: "${PUBLIC_IP:?PUBLIC_IP is required; set it in .env}"

case "$APP_DOMAIN" in
  *[!A-Za-z0-9.-]*|.*|*..*|*.) echo 'APP_DOMAIN must be a hostname such as chat.example.com' >&2; exit 1 ;;
esac
case "$TURN_DOMAIN" in
  *[!A-Za-z0-9.-]*|.*|*..*|*.) echo 'TURN_DOMAIN must be a hostname such as turn.example.com' >&2; exit 1 ;;
esac
case "$APP_DOMAIN" in *.*) ;; *) echo 'APP_DOMAIN must be a fully qualified domain name such as chat.example.com' >&2; exit 1 ;; esac
case "$TURN_DOMAIN" in *.*) ;; *) echo 'TURN_DOMAIN must be a fully qualified domain name such as turn.example.com' >&2; exit 1 ;; esac
case "$PUBLIC_IP" in
  *[!0-9.]*|.*|*..*|*.) echo 'PUBLIC_IP must be an IPv4 address such as 203.0.113.10' >&2; exit 1 ;;
esac
if [ "$APP_DOMAIN" = "$TURN_DOMAIN" ]; then
  echo 'APP_DOMAIN and TURN_DOMAIN must be different hostnames' >&2
  exit 1
fi
if [ "$APP_DOMAIN" = 'chat.example.com' ] || [ "$TURN_DOMAIN" = 'turn.example.com' ] || [ "$PUBLIC_IP" = '203.0.113.10' ]; then
  echo 'Refusing to start with the placeholder values from .env.example; set real values in .env first.' >&2
  exit 1
fi

mkdir -p /secrets /routes
for key in postgres_password redis_password jwt_secret livekit_secret; do
  if [ ! -s "/secrets/$key" ]; then
    od -An -N32 -tx1 /dev/urandom | tr -d ' \n' > "/secrets/$key.tmp"
    mv "/secrets/$key.tmp" "/secrets/$key"
  fi
done

cat > /secrets/livekit.yaml.tmp <<EOF
port: 7880
rtc:
  use_external_ip: false
  node_ip: "${PUBLIC_IP}"
  tcp_port: 7881
  port_range_start: 50000
  port_range_end: 50100
keys:
  speakwhat: $(cat /secrets/livekit_secret)
webhook:
  api_key: speakwhat
  urls:
    - http://backend:8080/internal/livekit/webhook
room:
  max_participants: 10
turn:
  enabled: true
  domain: "${TURN_DOMAIN}"
  tls_port: 443
  external_tls: true
  udp_port: 443
EOF
mv /secrets/livekit.yaml.tmp /secrets/livekit.yaml

cat > /routes/routes.yml.tmp <<EOF
http:
  routers:
    app:
      rule: Host(\`${APP_DOMAIN}\`)
      entryPoints: [websecure]
      service: app
      tls:
        certResolver: letsencrypt
  services:
    app:
      loadBalancer:
        servers:
          - url: http://frontend:80
tcp:
  routers:
    turn:
      rule: HostSNI(\`${TURN_DOMAIN}\`)
      entryPoints: [websecure]
      service: turn
      tls:
        certResolver: letsencrypt
  services:
    turn:
      loadBalancer:
        servers:
          - address: livekit:443
EOF
mv /routes/routes.yml.tmp /routes/routes.yml

chmod 755 /secrets /routes
chmod 644 /secrets/postgres_password /secrets/redis_password /routes/routes.yml
echo 'Runtime configuration ready: persistent secrets preserved; LiveKit config and Traefik routes rendered.'
