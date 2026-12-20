# SpeakWhat 部署指南

本文只描述仓库根目录 [`docker-compose.yml`](../docker-compose.yml) 这一套**单机 Docker Compose 生产方案**：Traefik 入口（ACME 证书、HTTPS 与 TURN/TLS 复用 443）、nginx 静态站点、Go 后端、PostgreSQL、Redis、LiveKit（SFU + 内置 TURN）以及备份任务。本地开发只需用 `docker-compose.dev.yml` 启动依赖，见 [README](../README.md)。

> **验证状态**：Compose 配置已通过 `docker compose --env-file .env.example -f docker-compose.yml config --quiet` 与 `docker compose -f docker-compose.dev.yml config --quiet` 静态校验；初始化、首次邀请码和追加邀请码脚本已做 `sh -n` 语法检查，并在本机临时目录用伪 `psql` 模拟验证了密钥生成、配置渲染与邀请码写入。**未在本机启动容器做端到端验证**，也未验证真实 DNS、证书签发、云安全组、运营商网络与双端语音。上线前请按[第 10 节](#10-上线验收清单)在目标服务器完成验收。

`backend/Dockerfile` 与 `frontend/Dockerfile` 是可选独立镜像参考，不参与一键生产栈；默认栈直接挂载源码构建，更新只需拉取代码并重启对应服务。

## 1. 前置条件

- 一台有公网 IPv4 的 Linux 服务器（建议 Ubuntu 22.04/24.04，至少 2 vCPU / 4 GB 内存；LiveKit 对带宽敏感，请按并发规模选择带宽与流量包）。
- Docker Engine（含 Compose v2 插件，建议 v2.20+；`update.sh` 使用了 `--wait-timeout`）、`git`、`curl`、`openssl`；服务器可访问 Docker Hub / GHCR 等镜像源及 npm、Go 模块源。首次构建需要拉取 `golang`、`node`、`postgres`、`redis`、`livekit`、`traefik`、`nginx`、`alpine` 镜像并下载依赖。
- 两个域名：一个站点域名（下称 `APP_DOMAIN`，例如 `chat.example.com`），一个 TURN/TLS 域名（`TURN_DOMAIN`，例如 `turn.example.com`）。两条 A 记录都指向服务器公网 IPv4（`PUBLIC_IP`）。
- **不要**把域名接入会代理 443 的 CDN（如 Cloudflare 橙云）；TURN/TLS 依赖 Traefik 按 SNI 分流，ACME HTTP-01 也依赖 80 端口。只做 DNS 解析即可。
- 服务器时区/时钟正确（启用 NTP）；JWT 与 TLS 证书都依赖系统时间。

## 2. 端口与防火墙

以下端口需在**云安全组和主机防火墙**同时放行入站：

| 端口 | 协议 | 用途 |
|---|---|---|
| `80` | TCP | Traefik：HTTP→HTTPS 跳转；Let's Encrypt HTTP-01 验证 |
| `443` | TCP | Traefik：站点 HTTPS（`APP_DOMAIN`）与 TURN/TLS（`TURN_DOMAIN`，按 SNI 分流）；同时承载 `/api`、`/ws`、`/rtc` |
| `443` | UDP | LiveKit 内置 TURN/UDP（兼 STUN） |
| `7881` | TCP | LiveKit WebRTC ICE/TCP，UDP 不可达时的回退 |
| `50000-50100` | UDP | LiveKit 媒体端口范围（每位参与者占用少量端口） |

- 不要对公网发布 `5432`（PostgreSQL）、`6379`（Redis）、`7880`（LiveKit 信令/控制）；本 Compose 未映射这些端口。
- 出站需允许 80/443（拉镜像、依赖、ACME）以及 LiveKit 正常工作所需流量。云厂商 NAT/安全组与主机防火墙是两层，别只改一层。

Ubuntu `ufw` 示例：

```bash
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw allow 443/udp
sudo ufw allow 7881/tcp
sudo ufw allow 50000:50100/udp
sudo ufw enable
```

## 3. 准备 `.env`

```bash
cd /path/to/SpeakWhat
cp .env.example .env
chmod 600 .env
$EDITOR .env
```

`.env` 只有 4 个变量，且只用于 Compose 插值与前端构建；**数据库/Redis/JWT/LiveKit 密钥由 `init` 容器首次启动时随机生成并保存在 Docker 卷中，不需要也不应写进 `.env`**。

| 变量 | 示例 | 说明 |
|---|---|---|
| `APP_DOMAIN` | `chat.example.com` | 站点域名：页面、`/api`、`/ws`、`/rtc` |
| `TURN_DOMAIN` | `turn.example.com` | TURN/TLS 域名，A 记录指向同一服务器 |
| `PUBLIC_IP` | `203.0.113.10` | 服务器公网 IPv4，写入 LiveKit `node_ip` |
| `VITE_LIVEKIT_URL` | `wss://chat.example.com` | 浏览器连接 LiveKit 的信令地址，必须严格等于 `wss://APP_DOMAIN`；不要追加 `/rtc` |

注意：

- `init.sh` 会拒绝 `.env.example` 中的占位域名与占位 IP；`frontend.sh` 会拒绝占位、非 `wss://` 或与 `APP_DOMAIN` 不一致的 `VITE_LIVEKIT_URL`，避免“配置忘了改但服务看起来正常”。
- `.env` 已被 `.gitignore` 忽略；不要提交，也不要把它复制进镜像或工单。
- 域名/DNS 需要先就绪；Traefik 在 `edge` 启动并加载路由后才会申请证书。

## 4. 启动

在仓库根目录执行：

```bash
# 1) 用你填好的 .env 做静态检查
docker compose config --quiet

# 2) 启动（首次会编译后端和前端，可能需要几分钟）
docker compose up -d

# 3) 观察一次性任务与健康状态
docker compose ps -a
docker compose logs --tail=200 init setup frontend-build backend edge
docker compose logs -f backend edge   # 需要持续跟踪常驻服务时
```

启动顺序由 Compose 依赖控制：

1. `init`：生成/保留 `postgres_password`、`redis_password`、`jwt_secret`、`livekit_secret`（各 32 字节随机数，64 位十六进制），渲染 `secrets/livekit.yaml` 与 `routes/routes.yml`。
2. `postgres`、`redis`、`livekit` 就绪；`backend` 在 `golang` 容器内编译源码、运行数据库迁移并监听 `:8080`。
3. `backend` 健康后，`setup` 生成私有首次邀请码并写入 `invite_codes`；同时 `frontend-build` 在 `node` 容器内 `npm ci` + 构建。
4. `frontend` 依赖 `frontend-build`、`setup`、`backend` 全部成功；`edge` 加载路由并申请证书。

验收时 `docker compose ps -a` 应看到 `backend` 为 `healthy`，`init`、`setup`、`frontend-build` 退出码为 `0`，其余常驻服务为 `running`。`docker compose up -d` 返回时一次性构建可能仍在进行，请以 `ps`/日志为准。

健康检查：

```bash
curl -fsS https://chat.example.com/health
# {"status":"ok"}
```

`init` 或 `frontend-build` 退出非 0 时，先看日志修正问题，再执行 `docker compose up -d`；已生成的密钥与数据卷会保留。

## 5. 邀请码

注册必须使用一次性邀请码。公开发布版本不包含任何固定邀请码。

**读取首次邀请码**（`setup` 随机生成，保存在 `secrets` 卷）：

```bash
docker compose exec -T postgres cat /secrets/first_invite
```

在 `https://chat.example.com/register` 使用它注册第一个账号。该码只能使用一次；`setup` 重跑不会更换已有的 `first_invite`。

**生成后续邀请码**（每执行一次生成一个新码并打印）：

```bash
sh deploy/oneclick/invite.sh
# 输出示例：New single-use invite code: 4f0c...（32 位十六进制）
```

**查看/作废邀请码**（进入数据库交互终端）：

```bash
docker compose exec postgres sh -c 'PGPASSWORD="$(cat /secrets/postgres_password)" psql -h 127.0.0.1 -U speakwhat -d speakwhat'
```

```sql
-- 查看全部邀请码与状态
SELECT code, status, created_at, used_at FROM invite_codes ORDER BY created_at;

-- 作废某个未使用的邀请码（只有 status = 'unused' 的码可以注册）
UPDATE invite_codes SET status = 'revoked' WHERE code = '<要作废的邀请码>';
```

- 邀请码没有过期时间，靠一次性使用与人工作废控制；泄露后请立即作废并换新码。
- 若 `first_invite` 丢失，直接运行 `invite.sh` 生成新码，并把旧的未使用码作废即可。
- **从早期内部版本升级的实例**：旧数据库里可能仍有当时写入、未被使用的邀请码。本版本不会再写入它们，也不会自动清理；请用上面的 SQL 检查并按需作废。
- `setup` 和 `invite.sh` 只负责写库，不会把邀请码打印到容器日志；请通过上述命令读取并私下发送。

## 6. 入口、TLS 与 TURN

```
浏览器 ── HTTPS/WSS ──► Traefik :443 (Let's Encrypt)
                         ├─ Host(APP_DOMAIN) ──► frontend(nginx):80 ──► /api /ws /health → backend:8080
                         │                                          └─► /rtc → livekit:7880
                         └─ HostSNI(TURN_DOMAIN) ──► livekit:443（TLS 由 Traefik 终止，转发明文 TURN）
浏览器 ── WebRTC 媒体 ──► LiveKit：UDP 50000-50100 / TCP 7881 / TURN-UDP 443 / TURN-TLS 443
```

- **证书**：由 Traefik 通过 Let's Encrypt **HTTP-01** 自动申请与续期，保存在 `certificates` 卷的 `acme.json`。必须放行 80/TCP，且域名直接解析到本机。申请失败时看 `docker compose logs edge`。本仓库不包含 DNS-01 配置。
- **TURN**：使用 LiveKit 内置 TURN，无需 coturn 或手写 TURN 证书；`init` 生成 `turn.domain=TURN_DOMAIN`、`tls_port=443`、`udp_port=443`、`external_tls=true`。TURN 凭据由 LiveKit 与信令自动签发/下发，客户端无需配置。
- **TURN/TLS 端口**：`turn.example.com:443` 的 TLS 在 Traefik 终止后转给 `livekit:443`；UDP 443 直接映射到 LiveKit。两者都依赖第 2 节端口。
- 不要删除 `certificates` 卷来“修复”证书问题（会重新申请，受 ACME 频率限制）；排障先查 DNS、80 端口与 `edge` 日志。
- 如未来使用 CDN/负载均衡：仅代理 HTTP 层且保留 `/ws`、`/rtc` 升级支持，同时单独让 TURN 域名解析到本机；不要用会接管 443 的代理，否则 TURN/TLS 失效。

## 7. 更新

```bash
git pull
sh deploy/oneclick/update.sh
```

`update.sh` 会：校验 Compose → 重新构建前端（`frontend-build`）→ 重启 `backend`（重新编译并自动执行新增迁移）→ 等待后端健康（最多 900 秒）→ 重启 `frontend`。**它不会 `git pull`，也不会更新镜像标签或 `.env`。**

- 更新前先备份（见第 8 节）；数据库迁移只向前执行，回滚代码一般不回滚数据库结构。
- 若修改了 `.env`：执行 `docker compose up -d`，让 `init` 与 `frontend-build` 按新值重建（重新渲染 Traefik 路由与前端）；若改动涉及 `TURN_DOMAIN` 或 `PUBLIC_IP`，再执行 `docker compose restart livekit`。后端不读取 `.env`，无需因此重启。若改了 `APP_DOMAIN`，要同步把 `VITE_LIVEKIT_URL` 改为 `wss://<新域名>`，否则构建会失败并给出提示。
- 若修改了 `docker-compose.yml`：执行 `docker compose up -d`，让配置变化的服务重建。只改脚本/配置时，按影响范围处理：`backend.sh` → `docker compose restart backend`（或直接运行 `update.sh`）；`frontend.sh` → `docker compose run --rm --no-deps frontend-build`；`init.sh` → `docker compose run --rm --no-deps init`（随后按需重启 `livekit`/`backend`）；`nginx.conf` → `docker compose restart frontend`。
- 回滚：切回上一个可用提交，再执行 `sh deploy/oneclick/update.sh`；若新迁移已写入且旧代码不兼容，用第 8 节的备份恢复数据库。
- 不要把 `docker compose down -v` 当作重启：`-v` 会删除 `pgdata`、`secrets`、`certificates` 等卷，等于清空用户数据、密钥与证书。普通停止用 `docker compose down` 或 `docker compose stop`。

### 从旧内部版本升级（已有数据库或旧 Compose）

公开仓库以当前结构为起点，不提供旧内部版本的发布包或自动升级工具。如果你要把自己旧服务器上的历史实例切换到本仓库这一版，除上面的常规更新外，还要注意：

1. **先备份**：用你原有的方式备份数据库、旧 compose/nginx/Traefik 配置、`secrets` 与 `certificates` 卷；确认可回滚后再操作。不要执行 `docker compose down -v`，也不要删除原有数据卷（新 Compose 继续使用同一项目名 `speakwhat-online` 下的 `pgdata`、`secrets`、`certificates`、`redisdata`）。
2. **补齐新的 `.env`**：旧内部 Compose 可能把域名/IP 写死在文件里，而这一版要求根目录 `.env` 提供 `APP_DOMAIN`、`TURN_DOMAIN`、`PUBLIC_IP`、`VITE_LIVEKIT_URL`。先按第 3 节从 `.env.example` 创建并填写真实值；否则 `docker compose config` 会在变量缺失处直接失败。旧 `deploy/oneclick/routes.yml` 不再被挂载，路由改由 `init` 按 `.env` 渲染到 `routes` 卷。
3. **首次切换用 `docker compose up -d`**：在填好 `.env` 后执行一次 `docker compose config --quiet` 和 `docker compose up -d`，让 `init`、使用新路由卷的 `edge`、`frontend-build` 等按新 Compose 创建/重建。`update.sh` 只负责源码更新时的重建，不负责从旧 Compose 结构迁移。之后升级才可继续用 `sh deploy/oneclick/update.sh`。
4. **核对历史房间的创建者回填**：如果旧库还没有执行过 `004_social_rooms.sql`，新后端启动时会执行它。迁移会把所有历史房间的 `created_by_user_id` 回填为**执行迁移时的 `host_user_id`**（原库未保存更早的创建者）。因此，历史上发生过房主转交的房间无法自动还原原始创建者，每账号“最多 3 个未解散自建房”的名额也会按迁移时的房主计算；迁移之后新建或转交的房间不受影响。升级前/后可在维护窗口核对：

   ```sql
   SELECT id, room_number, name, host_user_id, created_by_user_id, status
   FROM rooms ORDER BY created_at;
   ```

   如确认某房间的创建者不对，请先备份，再在维护窗口按实际历史记录手工修正 `created_by_user_id`；不要批量猜测。新部署不存在这项历史包袱。
5. **清理旧固定邀请码**：旧库可能仍有未使用的旧版固定邀请码，新代码不会写入或自动删除它们。按第 5 节查询并作废，必要时用 `invite.sh` 重新生成。

## 8. 备份与恢复

### 备份

```bash
sh deploy/oneclick/backup.sh
```

生成（UTC 时间戳）：

- `backups/database/<timestamp>.dump`：`pg_dump -Fc` 的数据库逻辑备份（用户、房间、消息、私聊、邀请码、审核状态等）。
- `backups/database/<timestamp>-secrets-certs.tar.gz`：`secrets` 与 `certificates` 卷归档（含数据库/Redis/JWT/LiveKit 密钥、首次邀请码与 TLS 私钥）。

`backups/` 已被 `.gitignore` 忽略。这两个文件都含敏感数据：请限权保存、加密后复制到异地，不要提交仓库或放进公共网盘。建议用 cron/systemd timer 每日执行并监控失败；仓库不内置定时任务。示例 crontab（路径、日志位置按实际修改）：

```cron
17 3 * * * cd /opt/speakwhat && sh deploy/oneclick/backup.sh >> /var/log/speakwhat-backup.log 2>&1
```

### 恢复数据库（生产或新服务器）

逻辑备份可在新栈上恢复：新栈使用自己新生成的 `secrets`，不需要复制旧密钥；恢复后邀请码表来自旧库，若没有可用邀请码，用 `invite.sh` 再生成一个。

```bash
# 1) 停止会写库的服务
docker compose stop frontend backend

# 2) 用逻辑备份覆盖恢复（先确认备份时间点；建议先在测试环境演练）
docker compose exec -T postgres sh -c 'export PGPASSWORD="$(cat /secrets/postgres_password)"; exec pg_restore -h 127.0.0.1 -U speakwhat -d speakwhat --clean --if-exists --no-owner' < backups/database/<timestamp>.dump

# 3) 重新启动；backend 启动时会应用备份之后的新迁移
docker compose up -d backend frontend
docker compose ps -a
sh deploy/oneclick/invite.sh   # 如恢复后的库里没有可用邀请码
```

若第 2 步报连接占用，确认 `backend` 已停止后重试；不要对正在写入的生产库做恢复。恢复前建议再对当前库执行一次 `backup.sh`。

### 恢复 secrets / certificates 归档

`backup.sh` **不备份 `pgdata` 卷**，只备份数据库逻辑 dump 与 `secrets`、`certificates`。因此：

- **新服务器推荐方案**：先按第 4 节让新栈正常启动（生成新的 `secrets`、`certificates` 与 `pgdata`），再按上一节恢复数据库逻辑 dump。新栈使用自己的密钥和证书，最不容易出错。
- **需要沿用旧密钥 / 证书 / `first_invite` 时**：在**首次启动新栈之前**，把归档解入尚不存在的空 Docker 卷，再启动整套栈。这样 PostgreSQL 会用恢复出的 `postgres_password` 初始化全新的 `pgdata`，两者匹配；`init` 也会保留已有密钥。顺序如下（仅在全新部署、卷尚未创建时进行；已有正常运行的栈不要用旧归档覆盖它的 `secrets`）：

  ```bash
  # 在仓库根目录；项目名来自 docker-compose.yml 的 name: speakwhat-online
  # 若这些卷已存在（旧栈或之前启动过新栈），先确认其中的 pgdata 与归档匹配，否则不要覆盖
  docker run --rm \
    -v speakwhat-online_secrets:/secrets \
    -v speakwhat-online_certificates:/certificates \
    -v "$PWD/backups/database/<timestamp>-secrets-certs.tar.gz:/restore.tar.gz:ro" \
    alpine:3.22 sh -c 'tar xzf /restore.tar.gz -C / && chmod 755 /secrets /certificates && chmod 644 /secrets/postgres_password /secrets/redis_password'

  # 启动后 init 保留已有密钥，postgres 以恢复出的密码初始化空 pgdata
  docker compose up -d
  docker compose ps -a
  # 数据库此时为空：再按上一节执行 pg_restore 恢复逻辑 dump
  ```

`secrets` 与 `pgdata` 是绑定的：PostgreSQL/Redis 数据卷是用首次生成的密码初始化的，单独替换 `secrets` 里的密码文件（或把旧 `secrets` 覆盖到已用新密钥初始化的 `pgdata` 上）会导致认证失败。只恢复了逻辑 dump、没有恢复旧 `pgdata` 时，不要恢复旧的 `secrets` 归档。TLS 证书可以重新申请，也可在备份中保留以缩短恢复时间；归档里的 `acme.json` 含私钥，请同样保密。

## 9. 密钥与轮换

`init` 在首次启动时生成 4 个独立的 32 字节随机密钥（64 位十六进制），保存在 `secrets` 卷：

| 文件 | 用途 |
|---|---|
| `postgres_password` | PostgreSQL `speakwhat` 角色密码；`backend.sh`、`setup.sh`、`invite.sh` 等读取 |
| `redis_password` | Redis `requirepass`；Redis 启动命令与后端读取 |
| `jwt_secret` | 登录 access token、房间 token 的 HS256 签名 |
| `livekit_secret` | LiveKit API 密钥（key 固定为 `speakwhat`），同时写入生成的 `livekit.yaml` 与后端环境 |
| `first_invite` | 首次邀请码种子（由 `setup` 生成）；不属于上述 4 个随机密钥 |

`init` 是幂等的：**已有非空文件会被保留**。请不要删除 `secrets` 卷或手动删除其中某个文件来“重置密码”；如果只需要新邀请码，用 `invite.sh`，不要动密钥。

- **轮换 JWT 密钥**：写入新的随机值后重启后端。旧 access token 与房间 token 立即失效；refresh token 是不透明随机串、存在数据库里，仍可换到新 access token（房间内用户需重新进房以取得新房间 token）。要强制所有会话下线，同时吊销全部 refresh token：

  ```bash
  docker compose run --rm --no-deps --entrypoint sh init -c 'od -An -N32 -tx1 /dev/urandom | tr -d " \n" > /secrets/jwt_secret'
  docker compose exec -T postgres sh -c 'PGPASSWORD="$(cat /secrets/postgres_password)" psql -h 127.0.0.1 -U speakwhat -d speakwhat -c "UPDATE refresh_tokens SET revoked_at = now() WHERE revoked_at IS NULL;"'
  docker compose restart backend
  ```

- **轮换 LiveKit 密钥**：写入新的 `livekit_secret`，重跑 `init` 重新渲染 `livekit.yaml`，再重启 `livekit` 与 `backend`（两者都必须在同一时间使用新密钥；现有媒体连接会断开，用户需重新进入房间以获取新的媒体 token）：

  ```bash
  docker compose run --rm --no-deps --entrypoint sh init -c 'od -An -N32 -tx1 /dev/urandom | tr -d " \n" > /secrets/livekit_secret'
  docker compose run --rm --no-deps init
  docker compose restart livekit backend
  ```

- **轮换 PostgreSQL / Redis 密码**：没有一键命令，需要维护窗口并先备份。PostgreSQL 必须在数据库里执行 `ALTER ROLE speakwhat PASSWORD '...'`，再更新 `/secrets/postgres_password` 并重启 `postgres` 与 `backend`；Redis 更新 `/secrets/redis_password` 后重启 `redis` 与 `backend`（启动命令以该文件作 `requirepass`）。顺序错误会导致短暂认证失败，请先在测试环境演练。
- **轮换/变更域名与证书**：先更新 DNS 与 `.env`，执行 `docker compose up -d`，必要时重启 `livekit`；Traefik 会为新域名申请证书。旧证书仍留在 `certificates` 卷，确认无误后再按需清理。
- **邀请码泄露**：用第 5 节的 SQL 作废未使用的旧码，再用 `invite.sh` 生成新码；已用邀请码绑定到现有账号，不能也不应“回收”。
- 任何密钥、证书、备份都不要提交到 Git 或贴到公开 Issue；本仓库不包含真实密钥。

## 10. 上线验收清单

- [ ] `docker compose ps -a`：`backend` healthy；`init`、`setup`、`frontend-build` 退出码 0；`edge`、`frontend`、`livekit`、`postgres`、`redis` running。
- [ ] `curl -fsS https://chat.example.com/health` 返回 `{"status":"ok"}`；HTTP 自动跳到 HTTPS；浏览器地址栏证书有效。
- [ ] `docker compose logs edge` 无 ACME 报错；`openssl s_client -connect turn.example.com:443 -servername turn.example.com -brief </dev/null` 能完成 TLS 握手并显示证书。
- [ ] 首次邀请码可注册；同一码第二次注册被拒；`invite.sh` 生成的新码可用；作废的码不可用。
- [ ] 创建公开房与密码房；错误密码无法进入；搜索、收藏、我的房间、编辑、解散、空房保留均符合预期；第 4 个未解散自建房被拒绝。
- [ ] 两个用户分别用 Wi-Fi 与手机蜂窝网络进入同一房间，能互相听到并看到说话高亮；开麦/关麦、重试语音、房间文字正常；关闭一个网络后重连。
- [ ] 房主文字禁言、语音禁麦、解除、移出、转交房主生效；被禁麦者重连/重新进房后仍受限（语音服务 webhook 生效）；被移出者当前连接立即断开（注意：移出不是封禁，对方仍可重新输入房间号加入）。
- [ ] 好友申请/接受/拒绝/删除/屏蔽；私聊在线即时到达、离线后重新登录可读、未读数正确、历史分页；在线/隐身仅影响好友侧显示。
- [ ] 手机浏览器可完成注册、浏览、进房、聊天；切页时底部通话条不中断语音；`system` / 浅色 / 深色主题正常。
- [ ] 执行 `sh deploy/oneclick/backup.sh` 并在隔离环境演练一次恢复；确认 `backups/` 不在 Git 中、已加密并复制到异地。
- [ ] 云安全组/主机防火墙只开放第 2 节端口；SSH 使用密钥登录；服务器时间同步正常；已配置磁盘、健康检查与日志监控。

## 11. 常见问题

**`init` 退出并提示 `Refusing to start with the placeholder values...`**  
`.env` 仍是示例值。填写真实 `APP_DOMAIN`、`TURN_DOMAIN`、`PUBLIC_IP` 后重新 `docker compose up -d`。若 Compose 提示 `required variable ... is missing a value`（或 `init` 提示 `APP_DOMAIN is required`），通常是没在仓库根目录放 `.env`、变量名拼错，或用了错误的 `--env-file`。

**`edge` 报 ACME / 证书错误**  
确认两条 A 记录已生效（`dig +short chat.example.com`、`dig +short turn.example.com`）、80/TCP 对公网开放、域名未被 CDN 代理、Let's Encrypt 未触发频率限制。先看 `docker compose logs edge`。不要把 80 端口重定向到别处。

**站点 502 / 一直打不开**  
首次启动后端还在编译，或后端未通过健康检查。看 `docker compose ps -a` 与 `docker compose logs backend`；`init`/`frontend-build` 失败时前端不会发布。修复后 `docker compose up -d`。

**能打开页面、能文字聊天，但语音失败**  
依次检查：`.env` 中 `PUBLIC_IP` 与 `VITE_LIVEKIT_URL` 是否正确；第 2 节 UDP/TCP 端口是否在**云安全组**放行；`docker compose logs livekit`；浏览器麦克风权限与 HTTPS；房间内“连接质量与流量”面板中的 ICE/RTT 数据；换一个网络对比。TURN/TLS 可用于只允许 TCP 的网络，但仍需 443/TCP 到 `TURN_DOMAIN`。在 `chrome://webrtc-internals` 中确认候选包含公网地址或 relay。

**注册提示 `invalid or used invite code`**  
邀请码只能使用一次，也可能已被作废或输错。用 `invite.sh` 生成新码；首次码用 `docker compose exec -T postgres cat /secrets/first_invite` 读取。

**看不到首次邀请码文件**  
`setup` 在 `backend` 健康后才会运行。看 `docker compose ps -a` 与 `docker compose logs setup`；`secrets` 卷只有完整启动过一次后才有 `first_invite`。

**前端构建有大 chunk 警告**  
LiveKit 语音 SDK 约 546 KB（gzip 约 145 KB），被拆成按需加载的 `Room` 分包，构建时的 `>500 kB` 提示属于预期，不是失败。首屏主包约 189 KB（gzip 约 62 KB）。

**忘记密码 / 需要删除用户或内容**  
当前没有找回密码、管理后台、举报或自助删除账号功能。只能由运维在数据库中处理；操作前先备份，并见 README 的“安全、隐私与合规”一节。不要在没有审计与备份的情况下直接改生产库。

**升级后想彻底重置（会丢数据）**  
仅在你明确要清空全部数据、邀请码、密钥、证书时：`docker compose down -v`，然后重新 `docker compose up -d`。执行前确认没有需要保留的备份；该操作不可撤销。
