# SpeakWhat

[English](README.en.md) | **简体中文**

> 一个无广告、邀请制、自己部署的语音房 Web 应用：和朋友开黑时，找个安静的地方说话。

SpeakWhat 是一个面向小圈子的自建语音房：创建或输入 6 位房间号加入房间，实时开麦、房内文字聊天、加好友、私聊；房主可以管理成员、转交房主、编辑或解散房间。前后端源码都在本仓库，单机 Docker Compose 即可部署。

项目由作者为和朋友打游戏开黑而做，**已在作者自建服务器上线并实际使用**。当前仓库是脱敏后的公开版本：不包含真实域名、服务器 IP、用户数据、密钥、证书、历史工作日志或固定邀请码，也不提供公开在线地址或开放注册。

> **当前验证范围**：本次公开整理在 Go 1.26.2、Node 24.14.1 下运行了后端单元测试、前端 5 项单测与生产构建；两套 Compose 均通过静态配置校验；部署脚本通过语法检查，并在临时目录模拟验证了 `init`/`setup`/`invite`。**未在本机启动容器做端到端部署验证**，真实 DNS、TLS 证书、云安全组、TURN 中继与双端语音需由部署者验收。详见[测试与验证](#测试与验证)与[部署指南](docs/DEPLOYMENT.md)。

## 为什么做这个

和朋友打游戏时，常见的语音房要么广告多，要么要收费（比如 YY）。参考 Oopz 的“组队房间 + 语音”思路，我决定做一个自己可控、无广告、只给朋友用的 Web 语音房：不用下载客户端，发个房间号就能碰头。后来需求从“能开麦、能聊天”逐渐扩展到发现/收藏、房主管理、好友与私聊，形成现在的样子。

SpeakWhat 与 Oopz、YY 等第三方产品没有关联，也没有使用它们的品牌、素材或代码。

## 功能

| 模块 | 已实现能力 |
|---|---|
| 账号与邀请制 | 一次性邀请码注册，用户名 + 密码登录；Argon2id 密码哈希；JWT access token（默认 1 小时）+ 可轮换 refresh token（默认 30 天）；登出吊销 refresh token；注册/登录/刷新按 IP 限流 |
| 组队大厅 | 未解散房间按创建时间倒序展示；按 6 位房间号精确搜索或按房间名关键词搜索；每页 24 个、可加载更多；收藏/取消收藏；“我的房间”；卡片显示房主、简介、在线人数、公开/密码标签 |
| 房间生命周期 | 6 位数字房间号；房间名 ≤60 字、简介 ≤240 字；可选 4–72 位房间密码；每账号最多同时保留 3 个自己创建的未解散房间（转交后仍计入创建者名额）；空房间不会自动关闭；房主可编辑、解散、在房内转交房主 |
| 实时语音 | 基于 LiveKit SFU；进房默认只听，自己开麦才发布音频；回声消除/降噪/自动增益、语音优化、DTX/RED；说话高亮、连接质量与流量面板、重试连接；语音不可用时房内文字仍可用 |
| 房主管理 | 文字禁言、语音禁麦、移出房间、转交房主；限制按「房间 + 用户」持久化到 PostgreSQL，成员断线重连后由 LiveKit webhook 重新校验；被禁麦者不能自行开麦 |
| 房内文字 | WebSocket 实时广播并落库；进房加载最近 50 条；单条 ≤2000 字；被文字禁言者不能发送；进/离房、禁言、转交等系统消息 |
| 好友与屏蔽 | 按昵称或完整用户名搜索用户；发送/接受/拒绝/撤回好友申请；删除好友；屏蔽/取消屏蔽；申请与未读角标 |
| 私聊 | 仅好友且未被屏蔽时可发；纯文字 1–2000 字；消息持久化，离线后重新登录仍可读；每页 50 条分页；`client_id` 幂等重试避免重复发送；未读数与已读位置；账号级 WebSocket 实时通知 |
| 个人资料 | 昵称（1–32 字）、简介（≤160 字）、JPG/PNG 头像（≤5 MB，浏览器裁剪为 128×128，服务端重编码为 PNG 并限制尺寸与大小）；登录用户名稳定不变 |
| 在线 / 隐身 | 在线或隐身可选；隐身只让好友侧显示离线，同一房间里的成员仍能看到你 |
| 界面 | 桌面与手机响应式布局；跟随系统/浅色/深色主题；切页不中断语音的底部通话条；移动端私聊与房间适配 |

**当前不做**：广告、商城、会员、打赏、视频、屏幕共享、语音/图片私聊、原生客户端。

## 技术栈

| 层 | 选型 | 说明 |
|---|---|---|
| 前端 | React 18、TypeScript 5.5、Vite 5、Tailwind CSS 3、react-router-dom 6、livekit-client 2.7 | SPA；页面样式以手写 CSS 为主，Tailwind 只做基础接入 |
| 后端 | Go 1.26（`go.mod`）、Gin 1.12、gorilla/websocket、pgx v5、go-redis v9、golang-jwt v5、x/crypto | REST API、房间与账号 WebSocket、权限与邀请码逻辑 |
| 实时语音 | LiveKit（SFU） + 浏览器 WebRTC | 媒体只走 LiveKit；业务权限通过 LiveKit RoomService 与 webhook 同步；内置 TURN，无需 coturn |
| 数据 | PostgreSQL 16、Redis 7 | PostgreSQL 存用户、邀请码、房间、消息、私聊、审核状态等；Redis 用于登录/注册/社交操作限流与账号在线记录 |
| 入口与构建 | Traefik v3.6、nginx 1.28、Docker Compose v2、Node 24 / Go 1.26.2 构建容器 | 单机一键栈：Let's Encrypt、HTTPS、TURN/TLS SNI 分流、源码内构建 |
| 测试与 CI | Go `testing` / `httptest`、Node 内置测试运行器、`tsc --noEmit`、Vite build、GitHub Actions | 单测无需外部服务；集成测试使用 `integration` build tag 单独隔离运行 |

## 架构

```mermaid
flowchart LR
  subgraph Client["浏览器"]
    SPA["React SPA<br/>发现 / 房间 / 好友 / 我的"]
    WSC["房间 WS + 账号 WS"]
    RTC["LiveKit JS / WebRTC 音频"]
  end
  subgraph Host["单台服务器 · Docker Compose"]
    TR["Traefik<br/>:80/:443 · ACME · SNI 分流"]
    NG["nginx<br/>静态站点 + 反向代理"]
    BE["Go 后端 · Gin<br/>REST / WebSocket Hub / 权限 / 邀请码"]
    LK["LiveKit<br/>SFU + 内置 TURN"]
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
  TR -->|"TCP 443 · 转发明文 TURN"| LK
  BE --> PG
  BE --> RD
  BE -->|"RoomService：禁麦 / 删除房间"| LK
  LK -->|"webhook · participant_joined"| BE
```

### 关键数据流

1. **注册 / 登录**：邀请码在事务中从 `unused` 置为 `used` 并绑定新用户；密码经 Argon2id 哈希入库。access token 是 HS256 JWT；refresh token 是 256 位随机串，只把 SHA-256 哈希存入数据库，刷新时轮换并吊销旧 token。
2. **进入房间**：`POST /api/rooms/join` 校验房间密码（房主免密码）与房间状态，签发 12 小时房间 JWT 和 LiveKit 媒体 token。LiveKit token 初始**只订阅、不可发布**；浏览器再连接 `/ws?token=<room_token>`，后端检查人数上限与禁言/禁麦状态，待客户端语音连上并发送 `voice_ready` 后，才通过 LiveKit RoomService 授予麦克风发布权限。
3. **语音与房主管理**：音频经 LiveKit SFU 转发。禁麦通过撤销发布权限实现（解除禁麦也不会远程打开麦克风）；移出房间会先撤销语音权限再关闭房间 WebSocket；解散房间会关闭业务房间并调用 LiveKit 删除媒体房间，失败写入 `media_cleanup` 由后台定时重试。LiveKit `participant_joined` webhook 在重连时重新校验成员状态。
4. **房内文字**：浏览器通过房间 WebSocket 发送 `chat`；后端检查禁言、字数后写入 `messages`，再向房间内所有连接广播，同时广播在线成员与系统消息。
5. **好友与私聊**：好友关系、消息与已读位置都在 PostgreSQL；发送消息时用 `client_id` 幂等写入，再通过账号级 WebSocket 通知双方刷新。离线消息不推送，重新登录后从历史接口补齐；未读数由 `dm_reads.last_read_id` 计算。
6. **边缘入口**：Traefik 将 `APP_DOMAIN` 的 HTTPS 请求转给 nginx，将 `TURN_DOMAIN` 的 TCP 443 按 SNI 转给 LiveKit；nginx 把 `/api`、`/ws`、`/health` 反代到后端，把 `/rtc` 反代到 LiveKit。媒体数据不经过 nginx。

## 目录结构

```text
.
├── README.md                       # 中文说明（本文件）
├── README.en.md                    # English README
├── docs/DEPLOYMENT.md              # 唯一生产部署指南
├── docker-compose.yml              # 生产：单机一键栈（Traefik + nginx + Go + LiveKit + PG + Redis）
├── docker-compose.dev.yml          # 本地开发：仅 PostgreSQL / Redis / LiveKit
├── livekit.yaml                    # 本地开发用 LiveKit 配置（devkey/devsecret 仅限本机）
├── .env.example                    # 生产 .env 模板：只有 4 个占位值，不含密钥
├── .github/workflows/ci.yml        # 单元测试、构建与 Compose 静态校验
├── backend/
│   ├── cmd/server/                 # API / WebSocket 服务入口
│   ├── cmd/smoke/                  # 端到端冒烟客户端（需手动传两个邀请码）
│   ├── internal/                   # auth、config、db、handlers、livekit、middleware、models
│   ├── migrations/                 # 编号 SQL 迁移（embed，启动时自动执行）
│   ├── Dockerfile                  # 可选独立镜像参考（默认一键栈不使用）
│   └── go.mod / go.sum
├── frontend/
│   ├── src/                        # pages、components、hooks、lib、room、social ...
│   ├── tests/                      # 私聊合并/缺口与语音统计的 Node 单测
│   ├── Dockerfile / nginx.conf     # 可选独立静态镜像参考（默认一键栈不使用）
│   └── package.json / package-lock.json / vite.config.ts / ...
└── deploy/oneclick/                # 生产栈脚本与配置
    ├── init.sh                     # 首次初始化：随机密钥、LiveKit 配置、Traefik 路由
    ├── backend.sh / frontend.sh    # 容器内编译后端、构建前端到共享卷
    ├── setup.sh                    # 生成私有首次邀请码并写库
    ├── invite.sh                   # 追加一个一次性邀请码
    ├── update.sh / backup.sh       # 源码更新、数据库与密钥/证书备份
    └── nginx.conf / traefik.yml    # 入口配置
```

没有随仓库发布的目录/文件：`backups/`、`release/`、`.deployment-test/`、依赖与缓存目录、`node_modules`、`dist`、`.env`、证书、日志、数据库 dump、旧部署文档与历史工作记录。它们已被 `.gitignore` 覆盖，也不应出现在提交中。

## 本地开发

需要：Go 1.26.2+、Node 24+、npm、Docker（仅用于启动本地依赖）。不需要 Docker 也能直接连接你已有的 PostgreSQL 16、Redis 7 与 LiveKit。

### 1. 启动本地依赖

```bash
docker compose -f docker-compose.dev.yml up -d
docker compose -f docker-compose.dev.yml ps
```

等 `postgres` 变为 `healthy`。该文件只使用本地开发凭据（`speakwhat` / `devkey` / `devsecret`），**不要用于公网**。它会暴露 5432、16379、7880、7881、7882/udp、50000-50100/udp。

### 2. 启动后端

```bash
cd backend
go run ./cmd/server
```

后端启动时自动执行 SQL 迁移，默认配置与 `docker-compose.dev.yml` 对齐：PostgreSQL `localhost:5432`、Redis `localhost:16379`、LiveKit `ws://localhost:7880`，开发用 JWT 密钥与 LiveKit `devkey/devsecret` 仅用于本机。看到 `speakwhat server listening on :8080` 即就绪；`GET http://localhost:8080/health` 返回 `{"status":"ok"}`。

### 3. 生成本地邀请码

新数据库不会预置任何固定邀请码。后端完成迁移后，用数据库临时生成一个（每次执行随机，仅用于本地）：

```bash
docker compose -f docker-compose.dev.yml exec -T postgres \
  psql -U speakwhat -d speakwhat -c \
  "INSERT INTO invite_codes (id, code) VALUES (gen_random_uuid(), replace(gen_random_uuid()::text, '-', '')) RETURNING code;"
```

### 4. 启动前端

```bash
cd frontend
npm ci
npm run dev
```

打开 <http://localhost:5173>，用上一步返回的邀请码注册。Vite 把 `/api` 与 `/ws` 代理到 `http://localhost:8080`；LiveKit 地址默认 `ws://localhost:7880`，也可复制 `frontend/.env.example` 为 `frontend/.env` 后修改 `VITE_LIVEKIT_URL`。

### 5. 可选：冒烟测试

需要后端与 Vite 开发服务器都在运行，并准备两个**未使用**的邀请码（重复第 3 步两次）：

```bash
cd backend
go run ./cmd/smoke <邀请码1> <邀请码2>
```

冒烟客户端覆盖注册/邀请码复用、登录与 refresh 轮换、建房/进房/密码、文字聊天、房主禁言/禁麦/转交/踢人，以及经由 Vite 代理的登录链路。它面向本地运行中的服务，不要指向生产环境。

## 生产部署

生产只有一套方案：仓库根目录的 [`docker-compose.yml`](docker-compose.yml)。完整步骤、端口、TLS/TURN、邀请码、备份恢复、密钥轮换与故障排查见 **[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)**。摘要：

1. 准备一台有公网 IPv4 的 Linux 服务器，安装 Docker Engine 与 Compose v2；两条 A 记录（站点域名、TURN 域名）指向该 IP。
2. 放行入站：`80/tcp`、`443/tcp`、`443/udp`、`7881/tcp`、`50000-50100/udp`。
3. `cp .env.example .env`，填写真实 `APP_DOMAIN`、`TURN_DOMAIN`、`PUBLIC_IP`、`VITE_LIVEKIT_URL`（见[环境变量](#环境变量)）。
4. 在仓库根目录执行 `docker compose up -d`。首次启动会自动生成随机密钥、编译前后端、执行迁移并生成私有首次邀请码。
5. `docker compose exec -T postgres cat /secrets/first_invite` 读取首次邀请码；之后用 `sh deploy/oneclick/invite.sh` 追加邀请码。
6. `curl -fsS https://chat.example.com/health` 验证；按部署指南的验收清单测试真实网络下的语音与权限。

> 本次整理**未在容器中实际启动整套生产栈**，也未验证真实 DNS、证书签发与语音连通性；`docker compose config --quiet` 通过只说明配置可解析。请把部署指南的验收清单当作上线前必做项。

## 环境变量

### 生产 `.env`（仅 4 个；Compose 自动读取）

| 变量 | 示例 | 说明 |
|---|---|---|
| `APP_DOMAIN` | `chat.example.com` | 站点域名：页面、`/api`、`/ws`、`/rtc` |
| `TURN_DOMAIN` | `turn.example.com` | TURN/TLS 域名；A 记录指向同一服务器，不能与 `APP_DOMAIN` 相同 |
| `PUBLIC_IP` | `203.0.113.10` | 服务器公网 IPv4；写入 LiveKit `node_ip`，必须是真实值 |
| `VITE_LIVEKIT_URL` | `wss://chat.example.com` | 前端构建时注入的 LiveKit 信令地址，必须严格等于 `wss://${APP_DOMAIN}`，不要加 `/rtc` |

以上域名/IP 是文档示例值。数据库、Redis、JWT、LiveKit 密钥都不在 `.env` 中：`deploy/oneclick/init.sh` 首次运行时随机生成并保存到 `secrets` 卷，`.env` 缺失或仍是占位值时启动会失败并给出提示。`frontend/.env.example` 仅用于本地开发（`VITE_LIVEKIT_URL=ws://localhost:7880`）。

### 后端运行时变量

以下变量由 Go 后端进程读取；**根 `.env` 不会自动注入这些变量**。本地 `go run ./cmd/server` 使用默认值；生产由 `deploy/oneclick/backend.sh` 从 `secrets` 卷注入连接串与密钥，未显式设置的 TTL 等沿用默认值，`ROOM_MAX_PARTICIPANTS` 由 Compose 环境传入。

| 变量 | 本地默认 / 生产来源 | 说明 |
|---|---|---|
| `PORT` | `8080` | 后端监听端口 |
| `DATABASE_URL` | 本地 `postgres://speakwhat:speakwhat@localhost:5432/speakwhat?sslmode=disable`；生产由 `postgres_password` 拼装 | PostgreSQL 连接串 |
| `REDIS_ADDR` | 本地 `localhost:16379`；生产 `redis:6379` | Redis 地址 |
| `REDIS_PASSWORD` | 本地空；生产 `secrets/redis_password` | Redis 密码 |
| `JWT_SECRET` | 本地开发默认值；生产 `secrets/jwt_secret` | access token / 房间 token 的 HS256 密钥 |
| `ACCESS_TOKEN_TTL` | `1h` | 登录 access token 有效期 |
| `REFRESH_TOKEN_TTL` | `720h`（30 天） | refresh token 有效期 |
| `ROOM_TOKEN_TTL` | `12h` | 房间 WebSocket token 有效期 |
| `LIVEKIT_URL` | 本地 `ws://localhost:7880`；生产 `http://livekit:7880` | 后端调用 LiveKit RoomService 的地址 |
| `LIVEKIT_API_KEY` | 本地 `devkey`；生产固定 `speakwhat` | LiveKit API key，与生成的 `livekit.yaml` 对应 |
| `LIVEKIT_API_SECRET` | 本地 `devsecret`；生产 `secrets/livekit_secret` | LiveKit API secret |
| `ROOM_MAX_PARTICIPANTS` | `10` | 建房时写入房间上限；当前一键栈在 Compose、`init.sh` 的 LiveKit 配置和房间记录中均按 10 人对齐，修改需同步多处 |

> 生产 `.env` 不应填写 `JWT_SECRET`、`LIVEKIT_API_SECRET` 等密钥；它们由 `init` 生成并持久化，写在 `.env` 中不会被 `backend.sh` 使用。

## 测试与验证

```bash
# 后端单元测试（integration 文件带 build tag，默认不参与）
cd backend && go test ./... && go vet ./...

# 前端单测与类型检查 + 生产构建
cd frontend && npm ci && npm test && npm run build

# Compose 静态校验（无需 Docker daemon）
docker compose --env-file .env.example -f docker-compose.yml config --quiet
docker compose -f docker-compose.dev.yml config --quiet
```

本次公开整理的实际结果（Go 1.26.2、Node 24.14.1）：

- **后端**：`go test -count=1 ./...` 全部通过（`internal/auth`、`internal/handlers`、`internal/livekit`、`internal/middleware`、`migrations` 共 15 个顶层测试）；`go vet ./...` 通过。覆盖 JWT 签发/校验、Argon2id、房间号、媒体 webhook 验签与权限重申、禁言/禁麦隔离与失败回滚、LiveKit 权限更新、access/room token 隔离、迁移文件不预置邀请码等。集成测试带 `integration` build tag，仅做编译检查，未实际运行。
- **前端**：`npm ci` 成功（152 个包）；`npm test` 5 项全部通过；`npm run build`（`tsc --noEmit` + Vite）成功。`Room`（LiveKit SDK）分包约 546 KB（gzip 约 145 KB），构建提示 chunk 大于 500 KB 属预期，不是错误。
- **Compose**：生产栈（使用 `.env.example` 占位值）与开发栈均通过 `docker compose config --quiet`；生成后的 LiveKit 配置与 Traefik 路由用 YAML 解析器校验通过。
- **部署脚本**：`deploy/oneclick/*.sh` 全部通过 `sh -n`；在临时目录用本地 shell 模拟了 `init.sh`（占位值拒绝、配置渲染、密钥幂等保留）、`setup.sh` 与 `invite.sh`（伪 `psql` 校验 SQL 与邀请码生成）。**未真实启动容器或连接数据库。**

**未在本机验证**：Docker 容器启动与镜像构建、真实 Let's Encrypt 签发、DNS/防火墙、TURN 中继与双端媒体、`backup.sh`/`pg_restore` 实际恢复，以及 `go test -tags integration ./...` 所需的真实 PostgreSQL / Redis / LiveKit 集成测试。集成测试中 `TestIntegrationFlow` 会清空 Redis 并写入测试数据，其余若干测试要求数据库名包含 `speakwhat_regression`；请只在一次性隔离环境中运行，**绝不要指向生产或共享数据**。

## 已知限制

- **单实例后端**：房间成员、房主、在线状态与账号 WebSocket 连接保存在 Go 进程内存；Redis 只承担限流与账号在线记录，不做多实例事件分发。当前只能运行一个后端副本，不能水平扩容或做高可用；重启后端会断开房间/账号 WebSocket（客户端会重连，禁言/禁麦状态从数据库重新加载，但正在进行的实时连接会短暂中断）。
- **仅 Web**：没有原生 App、小程序、桌面端或 PWA 离线能力；移动端只有响应式网页。语音依赖现代浏览器、WebRTC 与麦克风权限。
- **仅语音 + 文字**：没有视频、屏幕共享、图片/文件/语音私聊或房间消息；私聊仅限已接受的好友，且仅文字。
- **无管理后台 / 账号自助体系**：没有找回密码、邮箱/手机验证、自助注册、账号注销或数据导出；邀请码只能通过脚本与 SQL 管理，用户/内容处理需直接操作数据库。
- **内容治理能力有限**：没有敏感词过滤、自动审核、举报、消息删除/撤回、封禁账号或审计日志界面；房主只能管理自己房间内的在线成员。房间消息和私聊会保留在数据库中；房内文字界面只加载最近 50 条，没有更早消息分页。
- **房间与社交规则较简单**：列表按创建时间排序，无推荐/热度；搜索仅支持精确房间号或房间名关键词；每账号最多 3 个未解散自建房；房主只能转交给当前在房间里的成员；转交后创建名额仍归原创建者；邀请码一次性但不过期。**旧内部版本升级的例外**：若数据库尚未执行 `004_social_rooms.sql`，该迁移会把历史房间的创建者回填为迁移时的房主，无法还原更早的转交记录；详见[部署指南的旧版升级说明](docs/DEPLOYMENT.md#从旧内部版本升级已有数据库或旧-compose)。
- **移出不是封禁**：“移出房间”只断开目标用户当前的房间连接并撤销其语音权限，不会把账号加入黑名单；对方仍可重新输入房间号加入（房主可再次移出）。被禁言/禁麦状态会保留到房主解除，房主转交后由新房主管理。
- **限流与安全边界**：注册/登录/刷新限流在 Redis 不可用时放行；社交操作限流不可用时拒绝；没有验证码或账号锁定策略。CORS 当前为 `*`，token 存在浏览器 `localStorage`，前端未配置 CSP；access token 无状态，登出只吊销 refresh token，已签发的 access token 在有效期内仍可用（默认 1 小时）。对公网开放前请结合自己的威胁模型加固。
- **媒体与网络**：LiveKit 以固定镜像摘要运行、单节点部署；带宽与 NAT 环境直接影响语音质量。TURN/TLS 依赖 Traefik 在 443 上按 SNI 分流，使用 CDN/代理接管 443 会导致不可用。仓库未提供多区域、TURN 集群或负载均衡配置。
- **运维能力**：没有内置定时备份、指标、告警、日志收集或链路追踪；只有容器日志（单文件 10 MB × 3）与手工备份脚本。Traefik 未开启访问日志、nginx 对 `/ws` 与 `/rtc` 关闭访问日志、后端跳过 WS 路径访问日志，避免把带 token 的 URL 写入日志，但也降低了这部分流量的可观测性。
- **前端打包**：LiveKit SDK 体积较大，被拆为按需加载的 `Room` 分包；首屏不加载该包，但首次进入语音房间需下载约 546 KB（gzip 约 145 KB）。

## 安全、隐私与合规

- **密钥与访问控制**：生产密钥由 `init` 使用 `/dev/urandom` 随机生成（每个 32 字节，十六进制 64 位），保存在 `secrets` 卷；不要在 `.env`、脚本或镜像中写死密钥，不要提交 `.env`、证书、`backups/` 或 `secrets` 归档。首次部署后请确认 `.env` 权限、限制服务器 SSH 访问，并尽快用 SQL 作废不再需要的邀请码（包括从旧版本升级后遗留的未使用码）。邀请码以明文保存在 `invite_codes` 表中，能读数据库的人就能看到未使用的码。
- **账号与会话**：密码与房间密码均用 Argon2id 哈希（`m=64MiB, t=3, p=2`）；access token 与房间 token 使用独立 claims，互不通用；refresh token 只存 SHA-256 哈希并轮换；LiveKit 媒体 token 初始不可发布，发布权限只由已鉴权的房间 WebSocket 经后端授予；LiveKit webhook 校验签名，不能从公网直接访问（Compose 未暴露对应后端端口）。
- **网络**：只对公网开放部署指南第 2 节端口；PostgreSQL、Redis、LiveKit 控制端口不发布。请同时配置云安全组与主机防火墙，使用 HTTPS/WSS；TURN/TLS 可为只放行 TCP 的严格网络提供兜底。CDN/反代不要抢占 443/TURN 域名。定期更新基础镜像与依赖，关注安全公告。
- **数据与隐私**：服务端保存用户名、昵称、简介、头像（存数据库）、密码哈希、房间与消息内容、私聊、邀请码使用记录、禁言/禁麦与已读位置、refresh token 哈希等；访问日志/限流键会处理 IP 地址。传输层使用 TLS，但**没有端到端加密**：服务器管理员与能接触数据库/备份的人可以读取文字内容；数据在数据库中默认长期保留，没有保留期限与删除界面。上线前请明确告知用户数据范围，制定隐私政策、备份加密与删除/导出流程，并限制运维人员访问。
- **内容治理**：公开或半公开运营前，请制定社区规范、管理员职责、举报与处置流程、未成年人保护措施和滥用应急方案。本项目没有内置自动内容审核，运营者需自行承担内容管理责任，并保留必要的处置记录。
- **所在地法规**：不同国家和地区对互联网信息服务、实时语音/即时通信、内容审核、个人信息保护、未成年人保护、数据本地化、ICP/公安备案、经营许可等有不同要求。例如在中国大陆公网提供服务，通常需要评估 ICP 备案、公安联网备案以及内容安全与个人信息保护义务；具体适用请咨询专业人士并按所在地法规办理。本文不构成法律意见。
- **漏洞与事件**：不要在公开 Issue 中粘贴真实用户数据、密钥、邀请码或可直接利用的漏洞细节；请先私下联系维护者并预留修复时间。

## 贡献

欢迎 Issue 与 Pull Request。提交前请：

1. 保持改动聚焦；涉及数据库变更时新增编号迁移，不要改写已发布的迁移（当前部署无法自动回滚迁移）。
2. 运行[测试与验证](#测试与验证)中的命令，并在说明中写清实际验证了什么、没验证什么；涉及媒体/权限的改动需在隔离环境做双端回归。
3. 不要提交任何真实域名、IP、账号、用户数据、密钥、证书、日志、backup 或旧部署记录；示例一律使用 `example.com` / 文档保留 IP。
4. 界面改动请同时检查桌面与手机宽度、浅色/深色/跟随系统主题；不要引入第三方品牌素材或虚假数据。

## 许可说明

本仓库当前**没有顶层 `LICENSE` 文件**，作者也未在仓库中声明整体开源许可证；除非作者另行补充，默认保留所有权利，这不构成对整体复制、修改或再分发的许可。如计划公开发布或接受外部贡献，请先由作者补充明确的 `LICENSE`。

第三方依赖仍遵循各自许可证：

- **后端**：Go 模块及版本见 [`backend/go.mod`](backend/go.mod) 与 [`backend/go.sum`](backend/go.sum)（如 Gin、pgx、go-redis、gorilla/websocket、golang-jwt、LiveKit protocol/SDK、golang.org/x/crypto 等）。
- **前端**：npm 包及版本见 [`frontend/package.json`](frontend/package.json) 与 [`frontend/package-lock.json`](frontend/package-lock.json)（如 React、React Router、livekit-client、Vite、TypeScript、Tailwind CSS、PostCSS 等）。
- **容器镜像**：`docker-compose.yml` 引用的 PostgreSQL、Redis、LiveKit、Traefik、nginx、Alpine、Go、Node 镜像分别受其上游许可证约束。

以上依赖的具体许可条款与再分发要求以各上游项目仓库为准；使用、修改或商用前请自行核对。Oopz、YY 等名称与商标归其各自所有者，本项目与它们无关联。
