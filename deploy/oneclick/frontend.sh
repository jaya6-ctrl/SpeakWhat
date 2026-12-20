#!/bin/sh
set -eu
if [ -z "${APP_DOMAIN:-}" ]; then
  echo 'APP_DOMAIN is required; set it in .env.' >&2
  exit 1
fi
if [ -z "${VITE_LIVEKIT_URL:-}" ]; then
  echo 'VITE_LIVEKIT_URL is required; set it in .env (for example wss://chat.example.com).' >&2
  exit 1
fi
case "$VITE_LIVEKIT_URL" in
  wss://*) ;;
  *) echo 'VITE_LIVEKIT_URL must be a wss:// URL, for example wss://chat.example.com.' >&2; exit 1 ;;
esac
if [ "$VITE_LIVEKIT_URL" != "wss://${APP_DOMAIN}" ]; then
  echo "VITE_LIVEKIT_URL must be exactly wss://${APP_DOMAIN}; LiveKit is served behind APP_DOMAIN/rtc." >&2
  exit 1
fi
if [ "$VITE_LIVEKIT_URL" = 'wss://chat.example.com' ]; then
  echo 'Refusing to build with the placeholder VITE_LIVEKIT_URL from .env.example; set the real URL in .env.' >&2
  exit 1
fi
build_dir=$(mktemp -d)
cd "$build_dir"
cp /src/package.json /src/package-lock.json ./
cp /src/index.html /src/tsconfig*.json /src/vite.config.* /src/postcss.config.* /src/tailwind.config.* ./
cp -R /src/src ./src
if [ -d /src/public ]; then cp -R /src/public ./public; fi
npm ci --no-audit --no-fund
npm run build
# Keep old hashed assets so existing browser pages still work during updates.
cp -R dist/assets /web/
for path in dist/*; do
  case "$path" in dist/assets|dist/index.html) continue ;; esac
  cp -R "$path" /web/
done
cp dist/index.html /web/index.html.next
mv /web/index.html.next /web/index.html
echo 'Frontend published.'
