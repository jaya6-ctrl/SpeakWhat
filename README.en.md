# SpeakWhat

**English** | [简体中文](README.md)

> A self-hosted, ad-free, invite-only voice room web app: a quiet place to talk with friends while gaming.

SpeakWhat is a self-hosted voice room for small circles: create a room or enter a 6-digit room number to join, then talk live on mic, chat in the room, add friends, and send direct messages. Room hosts can manage members, transfer host ownership, and edit or dissolve rooms. Both frontend and backend source code live in this repository, and the whole thing can be deployed on a single machine with Docker Compose.

The author built the project to talk with friends while gaming; **it is already live and in actual use on the author's self-hosted server**. This repository is a sanitized public version: it contains no real domains, server IPs, user data, secrets, certificates, historical work logs, or fixed invite codes, and it does not provide a public online address or open registration.

> **Current verification scope**: During this public-release cleanup, the backend unit tests, the 5 frontend unit tests, and the production build were run on Go 1.26.2 and Node 24.14.1; both Compose files passed static configuration validation; the deployment scripts passed syntax checks, and `init`/`setup`/`invite` were simulated in a temporary directory. **Containers were not started on this machine for end-to-end deployment verification**; real DNS, TLS certificates, cloud security groups, the TURN relay, and two-party voice still need to be accepted by the deployer. See [Tests and verification](#tests-and-verification) and the [deployment guide](docs/DEPLOYMENT.md) (the detailed deployment guide is currently available in Chinese only).

## Why this project

When gaming with friends, the voice room products people commonly use either show a lot of ads or charge a fee (YY, for example). Inspired by Oopz's "team rooms + voice" approach, I decided to build a web voice room that I control, has no ads, and is only for friends: no client to download — just share a room number and meet up. The requirements later grew from "talk and chat" to discovery/bookmarks, host management, friends, and direct messages, which is how the project looks today.

SpeakWhat is not affiliated with third-party products such as Oopz or YY, and it does not use their brands, assets, or code.

## Features

| Module | Implemented capabilities |
|---|---|
| Accounts and invites | Registration with one-time invite codes, sign-in with username + password; Argon2id password hashing; JWT access token (default 1 hour) + rotatable refresh token (default 30 days); logout revokes the refresh token; IP-based rate limiting for registration, sign-in, and token refresh |
| Team lobby | Undissolved rooms listed in reverse creation-time order; exact search by 6-digit room number or keyword search by room name; 24 rooms per page with load-more; favorite/unfavorite; "My rooms"; cards show the host, description, online count, and public/password badges |
| Room lifecycle | 6-digit numeric room numbers; room name ≤60 characters, description ≤240 characters; optional 4–72 character room password; each account can keep at most 3 undissolved rooms that it created at the same time (transferred rooms still count against the creator's quota); empty rooms are not closed automatically; hosts can edit, dissolve, and transfer host ownership from within the room |
| Real-time voice | Built on the LiveKit SFU; listen-only by default on joining, and audio is published only after you turn on your own mic; echo cancellation/noise suppression/automatic gain control, voice optimization, DTX/RED; active-speaker highlighting, connection quality and traffic panel, connection retry; in-room text remains available when voice is unavailable |
| Host moderation | Text mute, voice mute, kick from room, transfer host; restrictions are persisted per "room + user" in PostgreSQL, and member state is re-checked by the LiveKit webhook after a reconnect; voice-muted members cannot unmute themselves |
| In-room text chat | Real-time WebSocket broadcast persisted to the database; the latest 50 messages load on joining; ≤2000 characters per message; text-muted members cannot send; system messages for joins/leaves, mutes, host transfers, and so on |
| Friends and blocking | Search users by nickname or full username; send/accept/decline/withdraw friend requests; remove friends; block/unblock; request and unread badges |
| Direct messages | Can be sent only between friends when neither side has blocked the other; plain text, 1–2000 characters; messages are persisted and remain readable after signing in again following offline time; paginated at 50 messages per page; `client_id` idempotent retry prevents duplicate sends; unread counts and read positions; account-level WebSocket real-time notifications |
| Profile | Nickname (1–32 characters), bio (≤160 characters), JPG/PNG avatar (≤5 MB, cropped to 128×128 in the browser, re-encoded to PNG on the server with dimension and size limits); the sign-in username stays fixed |
| Online / invisible | Online or invisible, selectable; invisible only shows you as offline to friends — members in the same room can still see you |
| Interface | Responsive layout for desktop and mobile; follow-system, light, and dark themes; a bottom call bar that keeps voice running across page changes; direct messages and rooms adapted for mobile |

**Not in scope for now**: ads, a store, memberships, tips, video, screen sharing, voice/image direct messages, native clients.

## Tech stack

| Layer | Choices | Notes |
|---|---|---|
| Frontend | React 18, TypeScript 5.5, Vite 5, Tailwind CSS 3, react-router-dom 6, livekit-client 2.7 | SPA; page styles are mostly hand-written CSS, with Tailwind integrated only as a basic setup |
| Backend | Go 1.26 (`go.mod`), Gin 1.12, gorilla/websocket, pgx v5, go-redis v9, golang-jwt v5, x/crypto | REST API, room and account WebSockets, permission and invite-code logic |
| Real-time voice | LiveKit (SFU) + browser WebRTC | Media flows only through LiveKit; business permissions are synchronized via LiveKit RoomService and webhooks; TURN is built in, so no coturn is needed |
| Data | PostgreSQL 16, Redis 7 | PostgreSQL stores users, invite codes, rooms, messages, direct messages, moderation state, and so on; Redis handles rate limiting for sign-in/registration/social actions and account online records |
| Entry and build | Traefik v3.6, nginx 1.28, Docker Compose v2, Node 24 / Go 1.26.2 build containers | Single-machine all-in-one stack: Let's Encrypt, HTTPS, TURN/TLS SNI routing, built from source |
| Testing and CI | Go `testing` / `httptest`, Node's built-in test runner, `tsc --noEmit`, Vite build, GitHub Actions | Unit tests need no external services; integration tests are isolated behind the `integration` build tag and run separately |

## Architecture

```mermaid
flowchart LR
  subgraph Client["Browser"]
    SPA["React SPA<br/>Discover / Rooms / Friends / Profile"]
    WSC["Room WS + Account WS"]
    RTC["LiveKit JS / WebRTC audio"]
  end
  subgraph Host["Single server · Docker Compose"]
    TR["Traefik<br/>:80/:443 · ACME · SNI routing"]
    NG["nginx<br/>Static site + reverse proxy"]
    BE["Go backend · Gin<br/>REST / WebSocket hub / permissions / invite codes"]
    LK["LiveKit<br/>SFU + built-in TURN"]
    PG[("PostgreSQL 16")]
    RD[("Redis 7")]
  end
  SPA -->|"HTTPS"| TR
  WSC -->|"WSS"| TR
  TR -->|"Host(APP_DOMAIN)"| NG
  NG -->|"/api /ws /health"| BE
  NG -->|"/rtc (WSS)"| LK
  RTC -->|"UDP 50000-50100 / TCP 7881"| LK
  RTC -->|"TURN/UDP 443"| LK
  RTC -->|"TURN/TLS 443 · SNI"| TR
  TR -->|"TCP 443 · forwards plaintext TURN"| LK
  BE --> PG
  BE --> RD
  BE -->|"RoomService · mute / delete room"| LK
  LK -->|"webhook · participant_joined"| BE
```

### Key data flows

1. **Registration / sign-in**: The invite code is moved from `unused` to `used` inside a transaction and bound to the new user; the password is hashed with Argon2id before being stored. The access token is an HS256 JWT; refresh tokens are 256-bit random strings of which only the SHA-256 hash is stored in the database, and on refresh they are rotated and the old token revoked.
2. **Joining a room**: `POST /api/rooms/join` validates the room password (hosts skip the password) and the room status, and issues a 12-hour room JWT and a LiveKit media token. The LiveKit token is initially **subscribe-only and cannot publish**; the browser then connects to `/ws?token=<room_token>`, the backend checks the participant limit and text/voice mute state, and only after the client's voice connection is up and it has sent `voice_ready` does the backend grant microphone publish permission through LiveKit RoomService.
3. **Voice and host moderation**: Audio is relayed through the LiveKit SFU. Voice mute is implemented by revoking publish permission (lifting a mute does not remotely turn on the microphone either); removing a member from the room first revokes voice permission and then closes the room WebSocket; dissolving a room closes the business room and calls LiveKit to delete the media room, and failures are written to `media_cleanup` for periodic background retry. The LiveKit `participant_joined` webhook re-checks member state on reconnect.
4. **In-room text**: The browser sends `chat` over the room WebSocket; the backend checks the text mute and character count, writes to `messages`, then broadcasts to all connections in the room and also broadcasts online members and system messages.
5. **Friends and direct messages**: Friend relationships, messages, and read positions all live in PostgreSQL; sending a message writes idempotently using `client_id` and then notifies both parties to refresh over the account-level WebSocket. Offline messages are not pushed; they are fetched from the history endpoint after signing in again, and unread counts are computed from `dm_reads.last_read_id`.
6. **Edge entry**: Traefik forwards HTTPS requests for `APP_DOMAIN` to nginx and TCP 443 for `TURN_DOMAIN` to LiveKit by SNI; nginx reverse-proxies `/api`, `/ws`, and `/health` to the backend, and `/rtc` to LiveKit. Media data does not pass through nginx.

## Repository layout

```text
.
├── README.md                       # Chinese version
├── README.en.md                    # English version (this file)
├── docs/DEPLOYMENT.md              # the only production deployment guide (currently available in Chinese only)
├── docker-compose.yml              # production: single-machine all-in-one stack (Traefik + nginx + Go + LiveKit + PG + Redis)
├── docker-compose.dev.yml          # local development: PostgreSQL / Redis / LiveKit only
├── livekit.yaml                    # LiveKit configuration for local development (devkey/devsecret are local-only)
├── .env.example                    # production .env template: only 4 placeholder values, no secrets
├── .github/workflows/ci.yml        # unit tests, builds, and Compose static validation
├── backend/
│   ├── cmd/server/                 # API / WebSocket service entry point
│   ├── cmd/smoke/                  # end-to-end smoke client (requires passing two invite codes manually)
│   ├── internal/                   # auth, config, db, handlers, livekit, middleware, models
│   ├── migrations/                 # numbered SQL migrations (embedded; applied automatically at startup)
│   ├── Dockerfile                  # optional standalone image reference (not used by the default all-in-one stack)
│   └── go.mod / go.sum
├── frontend/
│   ├── src/                        # pages, components, hooks, lib, room, social ...
│   ├── tests/                      # Node unit tests for DM merge/gap logic and voice stats
│   ├── Dockerfile / nginx.conf     # optional standalone static image reference (not used by the default all-in-one stack)
│   └── package.json / package-lock.json / vite.config.ts / ...
└── deploy/oneclick/                # production stack scripts and configuration
    ├── init.sh                     # first-time initialization: random secrets, LiveKit configuration, Traefik routes
    ├── backend.sh / frontend.sh    # compile the backend in a container, build the frontend into a shared volume
    ├── setup.sh                    # generate the private first invite code and write it to the database
    ├── invite.sh                   # append one single-use invite code
    ├── update.sh / backup.sh       # source updates; database and secret/certificate backups
    └── nginx.conf / traefik.yml    # entry configuration
```

Directories and files not shipped with the repository: `backups/`, `release/`, `.deployment-test/`, dependency and cache directories, `node_modules`, `dist`, `.env`, certificates, logs, database dumps, old deployment docs, and historical work records. They are covered by `.gitignore` and should not appear in commits.

## Local development

Requirements: Go 1.26.2+, Node 24+, npm, and Docker (only for starting local dependencies). You can also connect directly to your existing PostgreSQL 16, Redis 7, and LiveKit without Docker.

### 1. Start local dependencies

```bash
docker compose -f docker-compose.dev.yml up -d
docker compose -f docker-compose.dev.yml ps
```

Wait until `postgres` becomes `healthy`. This file uses local development credentials only (`speakwhat` / `devkey` / `devsecret`); **do not use it on the public internet**. It exposes 5432, 16379, 7880, 7881, 7882/udp, and 50000-50100/udp.

### 2. Start the backend

```bash
cd backend
go run ./cmd/server
```

The backend applies SQL migrations automatically at startup. Its default configuration matches `docker-compose.dev.yml`: PostgreSQL `localhost:5432`, Redis `localhost:16379`, LiveKit `ws://localhost:7880`; the development JWT secret and LiveKit `devkey/devsecret` are for local use only. Once you see `speakwhat server listening on :8080`, it is ready; `GET http://localhost:8080/health` returns `{"status":"ok"}`.

### 3. Generate a local invite code

A new database is not pre-seeded with any fixed invite code. After the backend has finished migrating, generate one on the fly in the database (random on every run, for local use only):

```bash
docker compose -f docker-compose.dev.yml exec -T postgres \
  psql -U speakwhat -d speakwhat -c \
  "INSERT INTO invite_codes (id, code) VALUES (gen_random_uuid(), replace(gen_random_uuid()::text, '-', '')) RETURNING code;"
```

### 4. Start the frontend

```bash
cd frontend
npm ci
npm run dev
```

Open <http://localhost:5173> and register with the invite code returned in the previous step. Vite proxies `/api` and `/ws` to `http://localhost:8080`; the LiveKit URL defaults to `ws://localhost:7880`, and you can also copy `frontend/.env.example` to `frontend/.env` and change `VITE_LIVEKIT_URL`.

### 5. Optional: smoke test

This requires both the backend and the Vite dev server to be running, plus two **unused** invite codes (repeat step 3 twice):

```bash
cd backend
go run ./cmd/smoke <invite-code-1> <invite-code-2>
```

The smoke client covers registration/invite-code reuse, sign-in and refresh rotation, room creation/joining/password, text chat, host text mute/voice mute/transfer/kick, and the sign-in path through the Vite proxy. It targets locally running services; do not point it at production.

## Production deployment

Production has only one option: [`docker-compose.yml`](docker-compose.yml) in the repository root. For the full steps, ports, TLS/TURN, invite codes, backup and restore, key rotation, and troubleshooting, see **[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)** (the detailed deployment guide is currently available in Chinese only). Summary:

1. Prepare a Linux server with a public IPv4 address and install Docker Engine and Compose v2; point two A records (the site domain and the TURN domain) at that IP.
2. Allow inbound: `80/tcp`, `443/tcp`, `443/udp`, `7881/tcp`, `50000-50100/udp`.
3. `cp .env.example .env` and fill in the real `APP_DOMAIN`, `TURN_DOMAIN`, `PUBLIC_IP`, and `VITE_LIVEKIT_URL` (see [Environment variables](#environment-variables)).
4. Run `docker compose up -d` in the repository root. The first start automatically generates random secrets, compiles the frontend and backend, runs migrations, and generates the private first invite code.
5. Read the first invite code with `docker compose exec -T postgres cat /secrets/first_invite`; after that, append invite codes with `sh deploy/oneclick/invite.sh`.
6. Verify with `curl -fsS https://chat.example.com/health`; test voice and permissions on a real network according to the acceptance checklist in the deployment guide (currently available in Chinese only).

> This cleanup **did not actually start the full production stack in containers**, nor did it verify real DNS, certificate issuance, or voice connectivity; a passing `docker compose config --quiet` only means the configuration parses. Treat the acceptance checklist in the deployment guide as a must-do before going live.

## Environment variables

### Production `.env` (only 4 variables; read automatically by Compose)

| Variable | Example | Description |
|---|---|---|
| `APP_DOMAIN` | `chat.example.com` | Site domain: pages, `/api`, `/ws`, `/rtc` |
| `TURN_DOMAIN` | `turn.example.com` | TURN/TLS domain; its A record points to the same server, and it must not be the same as `APP_DOMAIN` |
| `PUBLIC_IP` | `203.0.113.10` | The server's public IPv4; written to LiveKit `node_ip` and must be the real value |
| `VITE_LIVEKIT_URL` | `wss://chat.example.com` | LiveKit signaling URL injected at frontend build time; it must exactly equal `wss://${APP_DOMAIN}`, without `/rtc` appended |

The domains/IPs above are documentation examples. The database, Redis, JWT, and LiveKit secrets are not in `.env`: `deploy/oneclick/init.sh` generates them randomly on first run and stores them in the `secrets` volume; startup fails with a message if `.env` is missing or still contains placeholder values. `frontend/.env.example` is for local development only (`VITE_LIVEKIT_URL=ws://localhost:7880`).

### Backend runtime variables

The following variables are read by the Go backend process; **the root `.env` is not automatically injected into them**. Locally, `go run ./cmd/server` uses the defaults; in production, `deploy/oneclick/backend.sh` injects the connection strings and secrets from the `secrets` volume, values such as TTLs that are not set explicitly keep their defaults, and `ROOM_MAX_PARTICIPANTS` is passed in from the Compose environment.

| Variable | Local default / production source | Description |
|---|---|---|
| `PORT` | `8080` | Backend listen port |
| `DATABASE_URL` | Local `postgres://speakwhat:speakwhat@localhost:5432/speakwhat?sslmode=disable`; built from `postgres_password` in production | PostgreSQL connection string |
| `REDIS_ADDR` | Local `localhost:16379`; production `redis:6379` | Redis address |
| `REDIS_PASSWORD` | Empty locally; production `secrets/redis_password` | Redis password |
| `JWT_SECRET` | Local development default; production `secrets/jwt_secret` | HS256 key for access tokens / room tokens |
| `ACCESS_TOKEN_TTL` | `1h` | Lifetime of the sign-in access token |
| `REFRESH_TOKEN_TTL` | `720h` (30 days) | Lifetime of the refresh token |
| `ROOM_TOKEN_TTL` | `12h` | Lifetime of the room WebSocket token |
| `LIVEKIT_URL` | Local `ws://localhost:7880`; production `http://livekit:7880` | Address the backend uses to call LiveKit RoomService |
| `LIVEKIT_API_KEY` | Local `devkey`; production fixed as `speakwhat` | LiveKit API key, matching the generated `livekit.yaml` |
| `LIVEKIT_API_SECRET` | Local `devsecret`; production `secrets/livekit_secret` | LiveKit API secret |
| `ROOM_MAX_PARTICIPANTS` | `10` | Room limit written when a room is created; the current all-in-one stack aligns Compose, the LiveKit configuration generated by `init.sh`, and room records on 10 participants, so changing it requires updating several places in sync |

> The production `.env` should not contain secrets such as `JWT_SECRET` or `LIVEKIT_API_SECRET`; they are generated and persisted by `init`, and values placed in `.env` are not used by `backend.sh`.

## Tests and verification

```bash
# Backend unit tests (integration files carry a build tag and are excluded by default)
cd backend && go test ./... && go vet ./...

# Frontend unit tests, type check, and production build
cd frontend && npm ci && npm test && npm run build

# Compose static validation (no Docker daemon needed)
docker compose --env-file .env.example -f docker-compose.yml config --quiet
docker compose -f docker-compose.dev.yml config --quiet
```

Actual results of this public-release cleanup (Go 1.26.2, Node 24.14.1):

- **Backend**: `go test -count=1 ./...` passed in full (15 top-level tests across `internal/auth`, `internal/handlers`, `internal/livekit`, `internal/middleware`, and `migrations`); `go vet ./...` passed. Coverage includes JWT issuance/validation, Argon2id, room numbers, media webhook signature verification and permission re-assertion, text/voice mute isolation and rollback on failure, LiveKit permission updates, access/room token isolation, and migrations not pre-seeding invite codes. Integration tests carry the `integration` build tag; they were compile-checked only and were not actually run.
- **Frontend**: `npm ci` succeeded (152 packages); all 5 `npm test` tests passed; `npm run build` (`tsc --noEmit` + Vite) succeeded. The `Room` (LiveKit SDK) chunk is about 546 KB (about 145 KB gzipped); the build warning that the chunk exceeds 500 KB is expected and is not an error.
- **Compose**: both the production stack (using the `.env.example` placeholder values) and the dev stack pass `docker compose config --quiet`; the generated LiveKit configuration and Traefik routes were validated with a YAML parser.
- **Deployment scripts**: all `deploy/oneclick/*.sh` pass `sh -n`; in a temporary directory, a local shell simulated `init.sh` (placeholder rejection, configuration rendering, idempotent preservation of secrets), `setup.sh`, and `invite.sh` (a fake `psql` checked the SQL and invite-code generation). **No containers were actually started and no database was connected.**

**Not verified on this machine**: Docker container startup and image builds, real Let's Encrypt issuance, DNS/firewall, the TURN relay and two-party media, actual recovery via `backup.sh`/`pg_restore`, and the real PostgreSQL / Redis / LiveKit integration tests required by `go test -tags integration ./...`. In the integration tests, `TestIntegrationFlow` flushes Redis and writes test data, and several other tests require the database name to contain `speakwhat_regression`; run them only in a disposable, isolated environment and **never against production or shared data**.

## Known limitations

- **Single-instance backend**: room members, hosts, online status, and account WebSocket connections are held in Go process memory; Redis only handles rate limiting and account online records, not multi-instance event distribution. Only one backend replica can run today, with no horizontal scaling or high availability; restarting the backend disconnects room/account WebSockets (clients reconnect and mute states reload from the database, but live connections are briefly interrupted).
- **Web only**: no native app, mini program, desktop client, or PWA offline capability; mobile is a responsive web page only. Voice depends on a modern browser, WebRTC, and microphone permission.
- **Voice + text only**: there is no video, screen sharing, image/file/voice direct messaging, or any room message beyond plain text; direct messages are limited to accepted friends and are text-only.
- **No admin console / account self-service**: no password recovery, email/phone verification, self-registration, account deletion, or data export; invite codes can only be managed via scripts and SQL, and user/content handling requires direct database access.
- **Limited content governance**: no sensitive-word filtering, automated moderation, reporting, message deletion/retraction, account bans, or audit log UI; hosts can only manage online members inside their own rooms. Room messages and direct messages remain in the database; the in-room text UI loads only the latest 50 messages and has no pagination for older messages.
- **Simple room and social rules**: the list is ordered by creation time, with no recommendations or popularity ranking; search supports only an exact room number or a keyword in the room name; each account can create at most 3 undissolved rooms; a host can transfer ownership only to a member currently in the room; after a transfer, the creation slot still belongs to the original creator; invite codes are single-use but do not expire. **Exception when upgrading from the old internal version**: if the database has not yet run `004_social_rooms.sql`, that migration backfills the creator of historical rooms as the host at migration time and cannot restore earlier transfer history; see [the legacy-upgrade notes in the deployment guide](docs/DEPLOYMENT.md#从旧内部版本升级已有数据库或旧-compose) (the deployment guide is currently available in Chinese only).
- **Removal is not a ban**: "Remove from room" only disconnects the target user's current room connection and revokes their voice permission; it does not blacklist the account. The person can still join again by entering the room number (the host can remove them again). Text-mute and voice-mute states remain until the host lifts them; after a host transfer, the new host manages them.
- **Rate limiting and security boundaries**: rate limiting for registration/sign-in/refresh allows requests through when Redis is unavailable, whereas rate limiting for social actions rejects them when Redis is unavailable; there is no CAPTCHA or account lockout policy. CORS is currently `*`, tokens are stored in browser `localStorage`, and the frontend has no CSP configured; access tokens are stateless, logout only revokes the refresh token, and an issued access token remains valid until it expires (1 hour by default). Harden the deployment according to your own threat model before exposing it to the public internet.
- **Media and network**: LiveKit runs from a fixed image digest as a single-node deployment; bandwidth and NAT conditions directly affect voice quality. TURN/TLS relies on Traefik routing traffic on port 443 by SNI; using a CDN/proxy to take over 443 will make it unavailable. The repository does not provide multi-region, TURN cluster, or load-balancer configurations.
- **Operations**: no built-in scheduled backups, metrics, alerting, log collection, or distributed tracing; only container logs (10 MB per file × 3 files) and manual backup scripts. Traefik access logging is off, nginx disables access logs for `/ws` and `/rtc`, and the backend skips access logs for WS paths, to avoid writing URLs that carry tokens into logs — which also reduces observability for that traffic.
- **Frontend bundling**: the LiveKit SDK is large and split into an on-demand `Room` chunk; the initial page load does not include it, but the first entry into a voice room downloads about 546 KB (about 145 KB gzipped).

## Security, privacy, and compliance

- **Secrets and access control**: production secrets are generated randomly by `init` using `/dev/urandom` (32 bytes each, 64 hex characters) and stored in the `secrets` volume; do not hard-code secrets in `.env`, scripts, or images, and do not commit `.env`, certificates, `backups/`, or `secrets` archives. After the first deployment, check `.env` permissions, restrict SSH access to the server, and use SQL to invalidate invite codes that are no longer needed as soon as possible (including unused codes left over from upgrading an older version). Invite codes are stored in plaintext in the `invite_codes` table, so anyone who can read the database can see unused codes.
- **Accounts and sessions**: both passwords and room passwords are hashed with Argon2id (`m=64MiB, t=3, p=2`); access tokens and room tokens use separate claims and are not interchangeable; refresh tokens are stored only as SHA-256 hashes and are rotated; LiveKit media tokens cannot publish initially, and publish permission is granted only by the backend through an authenticated room WebSocket; LiveKit webhooks verify signatures and cannot be reached directly from the public internet (Compose does not expose the corresponding backend port).
- **Network**: expose only the ports in section 2 of the deployment guide (currently available in Chinese only) to the public internet; PostgreSQL, Redis, and the LiveKit control port are not published. Also configure cloud security groups and the host firewall, and use HTTPS/WSS; TURN/TLS provides a fallback for strict networks that only allow TCP. Do not let a CDN/reverse proxy take over 443 or the TURN domain. Keep base images and dependencies updated and follow security advisories.
- **Data and privacy**: the server stores usernames, nicknames, bios, avatars (in the database), password hashes, rooms and message content, direct messages, invite-code usage records, text/voice mute state and read positions, refresh token hashes, and so on; access logs and rate-limit keys process IP addresses. Transport uses TLS, but **there is no end-to-end encryption**: server administrators and anyone with access to the database/backups can read text content; data is retained in the database long-term by default, with no retention period or deletion interface. Before going live, clearly inform users of the data scope, put a privacy policy, backup encryption, and deletion/export procedures in place, and restrict operator access.
- **Content governance**: before operating publicly or semi-publicly, establish community guidelines, administrator responsibilities, reporting and handling procedures, minor-protection measures, and an abuse response plan. This project has no built-in automated content moderation; operators must take on content management responsibility themselves and keep necessary records of actions taken.
- **Local regulations**: different countries and regions have different requirements for internet information services, real-time voice/instant messaging, content moderation, personal information protection, protection of minors, data localization, ICP/public-security registration, and business licenses. For example, providing services publicly in mainland China generally requires assessing ICP filing, public-security online filing, and content safety and personal information protection obligations; consult professionals and follow local regulations for what applies. This document does not constitute legal advice.
- **Vulnerabilities and incidents**: do not paste real user data, secrets, invite codes, or directly exploitable vulnerability details in public issues; contact the maintainer privately first and allow time for a fix.

## Contributing

Issues and pull requests are welcome. Before submitting, please:

1. Keep changes focused; when a database change is involved, add a new numbered migration rather than rewriting a released migration (the current deployment cannot roll migrations back automatically).
2. Run the commands in [Tests and verification](#tests-and-verification) and state clearly in the description what you actually verified and what you did not; changes involving media or permissions require a two-party regression in an isolated environment.
3. Do not commit any real domains, IPs, accounts, user data, secrets, certificates, logs, backups, or old deployment records; always use `example.com` / documentation-reserved IPs in examples.
4. For UI changes, check both desktop and mobile widths and light/dark/system themes; do not introduce third-party brand assets or fake data.

## License

This repository currently **has no top-level `LICENSE` file**, and the author has not declared an overall open-source license in the repository; unless the author adds one separately, all rights are reserved by default, and this does not grant a license to copy, modify, or redistribute the project as a whole. If you plan to publish it publicly or accept external contributions, the author should first add an explicit `LICENSE`.

Third-party dependencies remain under their respective licenses:

- **Backend**: Go module names and versions are in [`backend/go.mod`](backend/go.mod) and [`backend/go.sum`](backend/go.sum) (e.g., Gin, pgx, go-redis, gorilla/websocket, golang-jwt, LiveKit protocol/SDK, golang.org/x/crypto, and so on).
- **Frontend**: npm package names and versions are in [`frontend/package.json`](frontend/package.json) and [`frontend/package-lock.json`](frontend/package-lock.json) (e.g., React, React Router, livekit-client, Vite, TypeScript, Tailwind CSS, PostCSS, and so on).
- **Container images**: the PostgreSQL, Redis, LiveKit, Traefik, nginx, Alpine, Go, and Node images referenced by `docker-compose.yml` are each subject to their upstream licenses.

The specific license terms and redistribution requirements of the dependencies above are governed by each upstream project's repository; check them yourself before use, modification, or commercial use. The names and trademarks Oopz, YY, and others belong to their respective owners; this project is not affiliated with them.
