# Notice Service · 通知发送服务

自托管通知发送服务：按你配置的规则，把提醒消息准时发给指定的人。支持邮箱、企业微信、钉钉、飞书、个人微信（PushPlus）等多种渠道，提供深色主题的 Web 管理界面，可多实例高可用部署。

## 界面预览

![仪表盘（中文）](/images/notice-service01.png)

![渠道管理（中文）](/images/notice-service02.png)

![仪表盘（English）](/images/notice-service03.png)

![渠道管理（English）](/images/notice-service04.png)

## 功能特性

- **多渠道通知**：邮箱 (SMTP)、企业微信、钉钉（支持加签）、飞书、个人微信 (PushPlus)，统一适配器接口，易扩展

- **模板 + 变量**：Markdown 模板，`{{变量}}` 占位符，实时预览

- **任务触发**：Cron 定时触发 或 Webhook API 触发（唯一 api\_key，可选 IP 白名单）

- **分布式高可用**：多实例部署时基于 MySQL 租约锁保证 Cron 任务不重复执行，单实例宕机自动接管

- **可靠性**：异步持久化发送队列（Webhook 立即返回 202），失败自动重试 3 次（5s→30s→60s），多副本原子认领不重复 + 崩溃自动接管，完整发送日志与保留期自动清理

- **安全**：JWT 无状态认证（改密/登出即时吊销旧会话）、bcrypt 密码、渠道敏感配置 AES-256-GCM 加密、**双因子认证（TOTP + 一次性备用码，验证失败限流防爆破）**、登录失败按「用户名+IP」限流（防账号锁定 DoS）、Webhook HMAC 签名密钥与 api\_key 独立

- **操作审计**：管理员操作审计日志（含来源 IP、模块分类与操作对象名称），Web 端「操作审计」页可按模块/操作/关键词/日期筛选 + 分页查看（关键词可匹配用户名 / 来源 IP / 详情；详情形如 `删除用户 test1 (id=2)`，对象删除后仍可识别）

- **仪表盘**：今日发送量、成功率、近 7/30 天发送趋势；发送日志含触发方式 / 触发人 / 触发 IP

- **多实例可观测**：各后端实例心跳上报，「信号在线」侧边栏显示健康节点数，点击可查看各节点状态（地址/版本/启动时间/最后心跳）

- **前端**：Vue3 + Element Plus 深色主题（"Signal Relay" 设计），PC/移动端响应式；侧边栏可收缩/展开（状态记忆）；列表支持排序与分页，渠道/模板/任务支持「复制」，模板/任务编辑实时预览，用户管理支持显示名/邮箱、角色调整、禁用/启用与管理员强制 2FA；界面中英文双语可切换（vue-i18n，顶栏 + 个人设置双入口，默认中文）；界面展示构建版本号（侧边栏底部 / 节点状态弹窗 / 个人设置页），升级对比一目了然

- **部署**：Docker 多阶段构建，单实例镜像约 30-50MB；已发布至 Docker Hub（`jacknotes/notice-service`），单镜像 + MySQL 一键启动

## 部署形态速览

本服务后端（Go）与前端（Vue3 静态产物）默认合一，也可拆开部署：

| 形态           | 前端托管            | 后端       | 适合场景                | 详见                  |
| ------------ | --------------- | -------- | ------------------- | ------------------- |
| **单体部署**（默认） | 后端托管 `web/dist` | 后端 + API | 中小流量、内部系统、零额外配置     | [部署形态·单体](#部署形态四种)  |
| **前后端分离**    | Nginx/CDN       | 只出 API   | 前端独立发布、CDN 加速、多前端复用 | [部署形态·分离](#部署形态四种)  |
| **仅后端部署**    | 无               | 纯 API    | 移动端/脚本/纯 API 集成     | [部署形态·仅后端](#部署形态四种) |
| **仅前端部署**    | 静态站             | 远程 API   | 前端独立生命周期、后端在别处      | [部署形态·仅前端](#部署形态四种) |

> 架构本质：前端是纯静态文件（`web/dist`），后端是无状态 API + 可选静态托管（`STATIC_DIR` 无文件时仅 API 照常）。拆开部署不改后端，只是把静态文件挪走。

## 技术栈

| 组件      | 方案                                   |
| ------- | ------------------------------------ |
| 后端      | Go + Gin + database/sql + MySQL      |
| Cron 调度 | robfig/cron + MySQL 租约锁              |
| 前端      | Vue3 + Element Plus + Vite + ECharts |
| 认证      | JWT (golang-jwt) + bcrypt            |
| 部署      | Docker 多阶段 + docker-compose          |

## 一键部署（Docker Hub 镜像，推荐）

适合只想**用起来**的用户：直接拉取已发布镜像 `jacknotes/notice-service:latest`（[Docker Hub](https://hub.docker.com/r/jacknotes/notice-service/tags)），不需要克隆源码、不需要本地构建。前置条件仅 Docker + Docker Compose v2。

**方式一：不克隆仓库（只需两个文件）**

```bash
# 1. 下载 compose 文件与环境变量模板
curl -O https://raw.githubusercontent.com/jacknotes/notice-service/main/docker-compose.quickstart.yml
curl -o .env https://raw.githubusercontent.com/jacknotes/notice-service/main/.env.example

# 2. 修改全部密码与密钥（必改：DB_PASSWORD / MYSQL_ROOT_PASSWORD /
#    JWT_SECRET / ENCRYPT_KEY / ADMIN_PASS；缺任一项启动会直接报错）
vi .env

# 3. 一键启动（notice-service + MySQL 8.0）
docker compose -f docker-compose.quickstart.yml up -d
```

**方式二：克隆仓库**

```bash
git clone https://github.com/jacknotes/notice-service.git
cd notice-service
cp .env.example .env && vi .env          # 同上，必改密码与密钥
docker compose -f docker-compose.quickstart.yml up -d
```

启动完成后访问 **http\://<主机IP>:8080**，默认管理员 `admin` / 你在 `.env` 里设置的 `ADMIN_PASS`。

常用命令：

```bash
docker compose -f docker-compose.quickstart.yml logs -f    # 跟随日志
docker compose -f docker-compose.quickstart.yml down       # 停止（数据保留在 mysql_data 卷）
docker compose -f docker-compose.quickstart.yml pull \
  && docker compose -f docker-compose.quickstart.yml up -d # 升级到新版本镜像
```

> - 镜像版本固定在 compose 文件中的 `image: jacknotes/notice-service:latest`；升级到新版本时先 `pull` 拉新镜像，再把 tag 改为新版本号后 `up -d`。登录后可在「个人设置」或侧边栏底部查看当前运行版本。
>
> - 国内网络拉取 Docker Hub 镜像慢/失败时，在 `.env` 设置 `MYSQL_IMAGE=docker.m.daocloud.io/library/mysql:8.0`，应用镜像同理可换成镜像源前缀形式。
>
> - **MySQL 版本兼容性**：默认 `mysql:8.0`（5.7 已于 2023-10 EOL）。需要老版本兼容时在 `.env` 设置 `MYSQL_IMAGE=mysql:5.7`（amd64 only）。注意：
>
>   - **老 Docker 引擎**（低于 20.10.5）：`mysql:8.0` 镜像因 seccomp 策略无法启动（初始化报 `Can't create thread (errno: 1)`），此类环境请设置 `MYSQL_IMAGE=mysql:5.7`。
>
> - 首启自动建表并创建管理员，数据（渠道配置、模板、任务、日志）持久化在 MySQL 卷中，重启不丢。
>
> - 生产环境建议置于 Nginx 反向代理之后（参考下文「Docker 部署」的反代说明），不要将 8080 直接暴露公网。
>
> - 需要多实例高可用（双实例 + 负载均衡、源码构建）时，见下文「Docker 部署（多实例高可用）」。

## 快速开始（本地开发）

依赖：Go 1.25+、Node 20+、MySQL 5.7+（兼容 MariaDB）。

```bash
# 1. 准备数据库（本地 MariaDB/MySQL），创建库与用户：
#    CREATE DATABASE notice_service CHARACTER SET utf8mb4;
#    CREATE USER 'notice'@'%' IDENTIFIED BY 'notice123';
#    GRANT ALL ON notice_service.* TO 'notice'@'%';

# 2. 启动后端（自动建表 + 创建默认管理员 admin/Admin@123）
export DB_HOST=127.0.0.1 DB_PORT=3306 DB_USER=notice DB_PASSWORD=notice123 DB_NAME=notice_service
export JWT_SECRET=your-secret ENCRYPT_KEY=0123456789abcdef0123456789abcdef
go run ./cmd/server

# 3. 启动前端（开发模式，/api 代理到 :8080）
cd web && npm install && npm run dev
# 访问 http://127.0.0.1:5173
```

> 更简单的方式：直接 `make dev`（见下方「Makefile 使用说明」），一键启动后端 :8080 + 前端 :5173。

## Makefile 使用说明

所有命令见 `make help`。按场景：

### 首次准备

```bash
make deps    # 一键安装：npm install（前端）+ go mod download（后端）
```

### 本地开发（推荐日常用）

```bash
make dev     # 一条命令：启动本地 MySQL（未运行则自动拉起）→ 编译后端 :8080 + 前端 Vite :5173
```

访问 \*\*<http://localhost:5173**。`make> dev`会先执行`db-start`（MySQL 已在跑则跳过），
前提仅剩 :8080 未被占用（有旧进程先 `  kill <pid>\`）。

### 只跑后端 / 只跑前端

```bash
make run             # 编译并启动后端 :8080（默认 release）
make dev-backend     # 后端 :8080，GIN_MODE=debug（多请求日志，便于排查）
make prod-backend    # 后端 :8080，GIN_MODE=release
make frontend-dev    # 仅前端 Vite :5173（代理到 127.0.0.1:8080）
make frontend-build  # 构建前端产物到 web/dist
make frontend-install# 仅安装前端依赖
```

### 构建与检查

```bash
make build    # 先生成 Swagger 文档，再静态编译后端到 .dev/notice-service（CGO_ENABLED=0）
make swagger  # 只重新生成 Swagger 文档（改过 handler 注解后执行）
make test     # 全部 Go 测试（需本地 notice_service_test 测试库）
make vet      # 静态检查
make fmt      # 格式化 Go 代码
cd web && npm run test   # 前端 Vitest 测试
```

### Docker（前后端合一镜像）

```bash
make docker-build   # docker build -t notice-service .（多阶段：前端→后端→运行时，镜像内含前端与 Swagger）
make docker-up      # docker compose up -d（2 实例 + MySQL 5.7 高可用）
make docker-down    # 停止
make docker-logs    # 跟随日志
```

### 本地 MySQL（.dev 裸 MariaDB）

```bash
make db-start     # 启动本地 MySQL（已在运行则跳过；首次会自动初始化数据目录）
make db-stop      # 优雅停止本地 MySQL
make db-status    # 查看运行状态（端口/socket/Uptime）
```

本地开发用的 MySQL 不是 Docker 或系统服务，而是 `.dev` 目录下的独立 MariaDB 实例
（数据 `.dev/mysql-data` / socket `.dev/mysql-run/mysqld.sock` / 日志 `.dev/mysql-run/mariadb.log`）。

### 运维 / 清理

```bash
make db-clean FORCE=1   # 危险：清空 notice_service 与 notice_service_test 全部数据
make clean              # 清理构建产物与可再生缓存（推荐；保留依赖与数据库数据）
make clean-deps         # 额外删除 web/node_modules、.dev/gomodcache、docs/swagger（需联网重下）
make clean-all          # 额外删除 .dev/mysql-data（危险：本地库数据全部丢失）
```

三个层级依次包含前一个：`clean` ⊂ `clean-deps` ⊂ `clean-all`。日常用 `make clean` 即可，
它回收 `.dev/go-cache`（Go 构建缓存，通常数百 MB）、`.dev/npm-cache`、`web/dist`、
后端二进制与测试截图，**不会**动 `node_modules`、Go 模块缓存和数据库，因此清理后无需联网即可继续构建。

> `make clean-deps` 会删除 `docs/swagger`，但该目录是 **git 跟踪文件**（`docs.go` / `swagger.json` /
> `swagger.yaml`），删除后工作区会变脏，请勿提交，用 `make swagger` 可重新生成。
>
> 若后端服务正在运行，其二进制被占用会提示 `Access is denied.` 并跳过——先停止服务再清理即可。

## Docker 部署（多实例高可用）

> 与上文「一键部署」的区别：本节从**源码构建**镜像并运行 **2 个服务实例**（负载均衡、单实例宕机自动接管），适合生产环境或需要自定义代码的场景。只需单实例请直接用 `docker-compose.quickstart.yml`。

```bash
# 1. 复制并修改配置（必须改：DB_PASSWORD / MYSQL_ROOT_PASSWORD / JWT_SECRET /
#    ENCRYPT_KEY（多实例必须一致）/ ADMIN_PASS；未设置时 docker compose 会直接报错）
cp .env.example .env
vi .env

# 2. 启动（自动构建镜像，起 2 个服务实例 + MySQL 5.7）
docker compose up -d

# 3. 宿主机 Nginx 负载均衡 + 健康检查
#    upstream notice { server 127.0.0.1:8080; server 127.0.0.1:8081; }
#    location / { proxy_pass http://notice; proxy_set_header X-Real-IP $remote_addr; proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for; }
#    /api/health 可用于健康检查（主动摘除故障实例，DB 不可达时返回 503）
```

> 首次启动自动创建默认管理员：`admin` / `Admin@123`，请尽快修改。

### 国内网络 / 无法访问 Docker Hub 时

服务构建需拉取基础镜像（node/golang/alpine/mysql）。若服务器访问不到 Docker Hub，在 `.env` 设置镜像源即可（不改服务器 Docker 配置）：

```bash
IMAGE_PREFIX=docker.m.daocloud.io/library/   # 基础镜像前缀（node/golang/alpine）
MYSQL_IMAGE=docker.m.daocloud.io/library/mysql:5.7
```

### 反向代理与 IP 白名单

Webhook 的 IP 白名单依赖 `X-Real-IP` / `X-Forwarded-For` 头，但这些头**只有来自可信反向代理才是可信的**。
服务通过 `TRUSTED_PROXIES`（默认 `127.0.0.1,::1,172.16.0.0/12`）声明可信代理来源：

- 典型部署「宿主 Nginx → docker-compose 容器」：保持默认即可。容器形态下应用看到的连接源是
  Docker 网桥网关（如 `172.18.0.1`）而非 `127.0.0.1`，默认的 `172.16.0.0/12` 覆盖所有默认网桥网段。

- Nginx 在其它节点：把 `TRUSTED_PROXIES` 设为反代所在网段，如 `10.0.0.0/8`。

- 不要直接把服务暴露公网却不设反向代理——此时任何人可伪造 `X-Forwarded-For` 绕过 IP 白名单。

### 发布到 Docker Hub

镜像发布到 `jacknotes/notice-service`，除版本 tag 外**同时维护 `latest`**：每次发布后
`latest` 始终指向最新构建（`README` 的分离部署示例即用 `jacknotes/notice-service:latest` 拉取最新版）。

```bash
make publish            # 等价：./deploy/publish.sh
```

发布流程（`deploy/publish.sh`）：
1. 版本号取 `git describe --tags --always --dirty`（与 `make version` 一致，注入二进制 `buildVersion`）。
2. `docker build` 构建镜像，同时打 `jacknotes/notice-service:<版本号>` 与 `jacknotes/notice-service:latest` 两个 tag。
3. 依次推送两个 tag 到 Docker Hub，保证 `latest` 始终是最新构建。

要点：

- **dirty 保护**：工作区存在未提交改动时默认拒绝发布（避免 `latest` 指向与仓库不一致的构建）。确认要发可加 `--force`。
- **服务器注意**：若在 `/opt/notice-service` 发布，`docker-compose.quickstart.yml` 常因手动维护 tag 有未提交改动，
  发布前需 `git stash` 或使用 `make publish FORCE=1`。
- **国内网络加速**（可选环境变量，与 Dockerfile ARG 对应）：
  ```bash
  IMAGE_PREFIX=docker.m.daocloud.io/library/ make publish
  # NPM_REGISTRY / GOPROXY 默认已指向 npmmirror / goproxy.cn，通常无需改
  ```
- **前置**：已 `docker login`（目标仓库需登录态）。
- **验证**：`docker images jacknotes/notice-service` 查看 latest 与版本 tag 指向同一镜像 ID；
  生产升级见「一键部署」——改 `docker-compose.quickstart.yml` 的 `image:` 后 `up -d`。

## 部署形态（四种）

本服务的后端（Go）与前端（Vue3 静态产物）**默认合一**：后端直接托管 `web/dist`，一个进程一个端口即可运行。但你也可以**拆开部署**，按需选择下面四种形态之一。

> 架构要点：前端是纯静态文件（`web/dist`），可交给任何静态服务器/Nginx/CDN；后端是无状态的 API + 静态托管（`STATIC_DIR` 指向的目录找不到时**仅 API 照常可用**）。因此"分离"只是把静态文件挪出去，后端 API 本身不变。

### 形态一：单体部署（后端托管前端，默认推荐）

后端在启动时托管 `web/dist`（`STATIC_DIR`，默认 `./web/dist`），一个进程同时提供 API 与页面。**零额外配置，本仓库默认形态**。

```bash
# 方案 A：编译 + 生产模式运行（:8080）
make prod-backend          # = go build + GIN_MODE=release

# 方案 B：Docker 单体（单镜像 + MySQL，见上文「一键部署」）
docker compose -f docker-compose.quickstart.yml up -d

# 方案 C：多实例高可用（源码构建 2 实例，见「Docker 部署」）
docker compose up -d
```

- 优点：部署最简单，一个进程搞定；适合中小流量、内部系统。

- 前端产物与后端同镜像/同目录，升级同步、无跨域。

- 访问 `http://<host>:8080` 即打开管理界面。

### 形态二：前后端分离部署（前端交 Nginx/CDN，后端只出 API）

前端静态产物由独立的 Nginx/CDN/对象存储托管，后端**只提供 API**（可关掉静态托管，或保留也无妨）。适合前端要独立发布、多前端复用同一后端、或前端用 CDN 加速的场景。

```bash
# 1. 构建前端产物
cd web && npm ci && npm run build        # 产出 web/dist/

# 2. 后端只跑 API（可指定一个空/不存在目录作为 STATIC_DIR，或直接不管）
#    实际上后端找不到 dist 时本就只出 API，无需额外配置
export STATIC_DIR=/nonexistent
make prod-backend                          # 或 docker compose 跑后端

# 3. 把 web/dist 部署到 Nginx（示例）
#    server {
#        listen 80;
#        root /var/www/notice/dist;          # web/dist 拷贝到此
#        location / { try_files $uri $uri/ /index.html; }   # SPA fallback
#        location /api/ {
#            proxy_pass http://127.0.0.1:8080;               # 后端 API
#            proxy_set_header Host $host;
#            proxy_set_header X-Real-IP $remote_addr;
#            proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
#            proxy_set_header X-Forwarded-Proto $scheme;
#        }
#    }
```

- **静态资源缓存**：`web/dist` 下文件名带内容 hash 的 `/assets/*` 建议配 `Cache-Control: public, max-age=31536000, immutable`；`index.html` 配 `no-cache`（详见下方「缓存策略」）。

- **后端只出 API 时**：后端自身对 `/` 的静态托管若 `STATIC_DIR` 无文件会跳过，API 不受影响；若保留 dist，则后端同时也能直接访问页面（可作兜底）。

### 形态三：仅后端部署（纯 API 服务，无前端页面）

你的场景只有 API（移动端/脚本/其它前端消费），完全不需要管理界面。后端天然支持——`STATIC_DIR` 指向的目录为空或不存在时，只暴露 `/api/*`，`/` 返回 404 而非页面。

```bash
# 构建并运行（纯 API，:8080）
make prod-backend
# 或指定一个空目录，明确关闭静态托管
export STATIC_DIR=/tmp/empty-dir
make prod-backend

# Docker 方式：复用现有镜像，挂空静态目录即可（tag 用最新发布版，见 Docker Hub）
docker run -d --name notice-api -p 8080:8080 \
  -e DB_HOST=... -e DB_PORT=3306 -e DB_USER=notice -e DB_PASSWORD=... \
  -e DB_NAME=notice_service -e JWT_SECRET=... -e ENCRYPT_KEY=... \
  -e ADMIN_USER=admin -e ADMIN_PASS=... \
  -e STATIC_DIR=/tmp/empty-dir \
  jacknotes/notice-service:latest
```

- 所有写操作仍走管理员鉴权（`/api/auth/login` 拿 token）；无页面不影响任何 API 能力。

- 适合：纯 API 集成、给其它前端/脚本复用、网关只暴露 API 网关路由。

### 形态四：仅前端部署（静态站 + 远程 API）

前端单独发布为静态站，API 指向**另一个节点上的后端**（跨域或同域均可）。与形态二的区别：这里强调的是"前端独立生命周期"，后端可能在别的机器。

```bash
# 1. 构建前端（API 地址需与部署环境匹配）
cd web && npm ci && npm run build

# 2. 若 API 与前端不同域，需在后端开启 CORS（后端需支持）或经反代同域转发。
#    最简单：Nginx 把 /api/ 反代到远程后端（同域，无 CORS 问题）
#    server {
#        listen 80;
#        root /var/www/notice/dist;
#        location / { try_files $uri $uri/ /index.html; }
#        location /api/ { proxy_pass http://<backend-host>:8080; ... }
#    }

# 3. 后端在远程节点独立运行（形态一/二/三均可），TRUSTED_PROXIES 加上本机/反代网段
```

- 注意：`web/src/api/client.ts` 的 `baseURL` 是 `/api`（同源）。跨域部署务必走反向代理同域转发 `/api`，避免 CORS 与 cookie 作用域问题。

- 会话 Cookie（`notice_session`）按域名隔离：前端与 API 同域时登录态才能跨标签页共享（浏览器不关闭时保持登录，关闭浏览器后需重新登录）。

### 静态资源缓存策略（分离部署必读）

后端合一形态已内置正确缓存头（`/assets` → immutable、`index.html` → no-cache）。**分离部署把静态交给 Nginx 时，请手动补上**，否则部署新版后用户会一直加载旧 bundle：

```nginx
location /assets/ { add_header Cache-Control "public, max-age=31536000, immutable"; }
location = /index.html { add_header Cache-Control "no-cache"; }
```

## 环境变量

> 除环境变量外，也支持 `config.yml` 配置文件（参考 `config.example.yml`）。优先级：环境变量 > config.yml > 默认值。启动时可用 `--config <path>` 或 `CONFIG_FILE` 环境变量指定配置文件路径（默认 `./config.yml`）。

| 变量                                                            | 默认                                                      | 说明                                                                             |
| ------------------------------------------------------------- | ------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASSWORD` / `DB_NAME` | 127.0.0.1 / 3306 / notice / notice123 / notice\_service | 数据库连接                                                                          |
| `JWT_SECRET`                                                  | change-me                                               | JWT 签名密钥（多实例必须一致）                                                              |
| `ENCRYPT_KEY`                                                 | 随机生成                                                    | 渠道配置 AES 密钥（多实例必须一致）                                                           |
| `PORT`                                                        | 8080                                                    | HTTP 端口                                                                        |
| `INSTANCE_ID`                                                 | 自动 UUID                                                 | 实例标识（租约锁所有权）                                                                   |
| `ADMIN_USER` / `ADMIN_PASS`                                   | admin / Admin@123                                       | 默认管理员（首启创建）                                                                    |
| `QUEUE_WORKERS`                                               | 4                                                       | 每实例发送 worker 数                                                                 |
| `QUEUE_POLL_MS`                                               | 1000                                                    | 队列认领轮询间隔（毫秒）                                                                   |
| `QUEUE_MAX_ATTEMPTS`                                          | 3                                                       | 队列级最大尝试次数（含首次）                                                                 |
| `QUEUE_RETRY_BACKOFF`                                         | 5s,30s,60s                                              | 重试间隔（逗号分隔）                                                                     |
| `QUEUE_CLAIM_TTL`                                             | 120                                                     | 认领后多久算陈旧（秒），超时由其它实例接管                                                          |
| `LOG_RETENTION_DAYS`                                          | 90                                                      | 发送日志保留天数                                                                       |
| `QUEUE_JOB_RETENTION_DAYS`                                    | 30                                                      | 已完成 job 保留天数                                                                   |
| `AUDIT_RETENTION_DAYS`                                        | 180                                                     | 审计日志保留天数（超出自动清理）                                                               |
| `TRUSTED_PROXIES`                                             | 127.0.0.1,::1,172.16.0.0/12                             | 可信反向代理 CIDR（逗号分隔），控制 X-Forwarded-For / X-Real-IP 是否可信                          |
| `METRICS_ENABLED`                                             | false                                                   | 是否暴露 /metrics Prometheus 指标端点（建议仅内网开启，并配合 METRICS\_USER/METRICS\_PASSWORD）     |
| `METRICS_USER` / `METRICS_PASSWORD`                           | 空                                                       | 同时设置时 /metrics 启用 Basic Auth（建议再用反代/内网保护）                                      |
| `ENCRYPT_KEY_FILE`                                            | .notice-encrypt.key                                     | 渠道加密密钥文件路径（未设 ENCRYPT\_KEY 时读取/生成；重启前请确保持久化，否则历史渠道配置无法解密）                      |
| `STATIC_DIR`                                                  | ./web/dist                                              | 前端静态资源目录（SPA 产物；非固定工作目录启动时请指定）                                                 |
| `SWAGGER_ENABLED`                                             | false                                                   | 是否暴露 `/swagger` API 文档（默认关闭：文档枚举全部接口；本地开发可 `SWAGGER_ENABLED=true make run` 开启） |

## 用户与角色管理

「用户管理」（仅管理员可见可操作）支持创建/编辑/删除用户、设置角色、重置密码、禁用/启用与强制 2FA。

- **角色**：管理员 / 普通用户，可随时调整——普通用户可提升为管理员，管理员也可降级回普通用户
  （但至少保留 1 个管理员，防止系统锁死）。

- **内置 admin 账号**（username=`admin`，首启自动创建）：**角色不可修改、密码不可由管理员重置**
  （包括「重置密码」令牌接口），也不可被禁用或删除；其密码仅能通过离线 `reset-password` CLI 恢复（见「密码重置」）。

- **删除 / 禁用 / 启用**：

  - 内置 `admin` 账号可删除、禁用、启用其它管理员与普通用户；

  - 普通管理员只能删除、禁用、启用**普通用户**，不能操作任何管理员账号；

  - 禁用后该用户登录与已签发令牌立即失效，数据保留，可随时重新启用；

  - 任何人不能删除/禁用当前登录账号。

- **其它限制**：不能编辑当前登录账号（个人密码请走「个人设置 → 修改密码」）。

## 密码重置

忘记密码时按场景选择：

1. **多管理员 / 普通用户**：任一管理员登录后，在「用户管理」对该用户点「重置密码」，生成一次性令牌（15 分钟有效、用完即焚），线下转交；该用户到登录页点「忘记密码」，输入用户名 + 令牌 + 新密码即可自助重置。（内置 `admin` 账号不可由此方式重置，需用第 2 条离线方式。）

2. **唯一 admin 忘记密码（离线重置）**：在服务器上运行（不启动服务，不影响运行中的实例）：

   ```bash
   # 需能连上数据库；密码至少 12 位，含大小写字母、数字、特殊字符
   ./notice-service reset-password --username admin --new-password 'NewPass1234!'
   ```

   - 不带 `--new-password` 时进入交互式输入，密码不回显、不落 shell 历史，更安全。

   - `--username` 默认取 `ADMIN_USER`（默认 `admin`）；也支持重置任意普通用户。

   - 使用 `Docker` 部署时：`docker compose exec <service> ./notice-service reset-password --username admin`（交互输入）。

3. **日常改密**：登录后在「个人设置 → 修改密码」（需原密码）。

## API 概览

```
认证   POST /api/auth/login   账号密码登录（已开启 2FA 时返回待验证令牌）
      POST /api/auth/2fa/verify   双因子验证（登录第二步，换取 JWT）
      POST /api/auth/2fa/setup    生成 TOTP 密钥与备用码（个人设置）
      POST /api/auth/2fa/enable   启用双因子认证
      POST /api/auth/2fa/disable  关闭双因子认证（需校验动态码/备用码）
      POST /api/auth/forgot-password   一次性令牌自助重置密码
渠道  GET/POST /api/channels  PUT/DELETE /api/channels/:id  POST /api/channels/:id/test
模板  GET/POST /api/templates  PUT/DELETE /api/templates/:id  POST /api/templates/:id/preview
用户  GET/POST /api/users  PUT/DELETE /api/users/:id  POST /api/users/:id/reset-token
      POST /api/users/:id/disable  禁用用户（登录与令牌立即失效，可重新启用）
      POST /api/users/:id/enable   启用用户
      POST /api/users/:id/2fa-enable  管理员强制开启双因子认证（返回密钥+备用码）
      POST /api/users/:id/2fa-disable 管理员强制关闭双因子认证
      （内置 admin 账号的角色/密码/删除/禁用受保护；普通管理员不可操作管理员账号）
任务  GET/POST /api/tasks  PUT/DELETE /api/tasks/:id  POST /api/tasks/:id/toggle
      POST /api/tasks/preview   任务发送预览（渲染标题/正文/接收地址）
      GET /api/tasks/:id/logs
日志  GET /api/logs   分页/筛选 + 排序（sort_by/sort_order，含触发方式/人/IP）
      POST /api/logs/:id/retry  重试失败日志
      GET /api/logs/export   导出发送日志 CSV（仅管理员，同列表筛选，上限 10 万行）
      GET /api/logs/:id      单条发送日志详情（完整内容）
审计  GET /api/audit   操作审计日志（仅管理员，模块/操作/关键词/日期筛选 + 分页）
系统  GET /api/instances  后端节点健康列表（多实例「信号在线」）
      GET /metrics             Prometheus 指标（METRICS_ENABLED 控制；可选 Basic Auth）
备份  GET /api/export        导出渠道/模板/任务 JSON（仅管理员，含明文 config）
      POST /api/import       导入备份（重映射 id、名称冲突跳过、保留 api_key）
外部  POST /api/webhook/:api_key   （无需登录，可选 IP 白名单；异步入队，返回 202）
Webhook 可选 HMAC 签名：任务开启「需要签名」后须带 X-Timestamp（±300s）与 X-Signature（hex HMAC-SHA256(key=api_key, msg="<ts>\n<body>")）
仪表盘 GET /api/dashboard/stats   GET /api/dashboard/trend   GET /api/dashboard/top-tasks   GET /api/dashboard/channel-stats
```

Webhook 触发示例：

```bash
curl -X POST https://your-host/api/webhook/<api_key> \
  -H 'Content-Type: application/json' \
  -d '{"variables":{"name":"张三","time":"10:00"}}'
```

### 双因子认证（2FA）

登录「个人设置 → 双因子认证」扫码（或手动输入密钥）绑定认证器 App（Google/Microsoft Authenticator、1Password 等），
同时会生成 8 个一次性备用码（仅显示一次，请妥善保存，手机丢失时用于登录）。开启后登录流程变为两步：
密码验证通过后，再输入认证器动态码（或备用码）换取登录令牌。关闭 2FA 时需再次校验动态码/备用码。

管理员可在「用户管理 → 2FA」对任意用户**强制开启**（重新生成密钥与备用码，弹窗展示二维码/密钥/备用码，
线下转交该用户绑定）或**强制关闭**（用户丢失手机与备用码时的恢复路径）。

### 多实例健康（信号在线）

多实例部署时，每个后端实例每 5 秒向 `instance_heartbeats` 表上报心跳。侧边栏「信号在线」显示
健康节点数（全部健康=绿、部分离线=琥珀、全部离线=红），点击弹出节点列表（节点 ID/地址/版本/
启动时间/最后心跳/健康状态）；超过 15 秒未上报的节点判定为离线。实例优雅退出时会移除自身心跳。

## 项目结构

```
cmd/server/           # 入口（含优雅退出/HTTP 超时）
internal/
  config/ model/ crypto/ database/ repository/ service/ channel/ render/
  scheduler/          # Cron + MySQL 租约锁
  handler/ middleware/ router/
web/                  # Vue3 前端
internal/database/migrations/  # 数据库迁移 SQL（go:embed 内嵌，启动自动应用）
Dockerfile  docker-compose.yml  docker-compose.quickstart.yml  .env.example
```

## 文档

- **服务器部署指南**：`docs/deployment.md`（从空服务器 clone 代码 → 构建 → 运行 → Nginx 反代 → 升级 → 排错，含国内镜像与常见坑）

- 设计文档：`docs/superpowers/specs/2026-07-17-notification-service-design.md`

- 实现计划：`docs/superpowers/plans/2026-08-18-notice-service-implementation.md`

## 许可证

本项目基于 [MIT License](LICENSE) 开源。

> 你可以自由使用、修改、分发与商用本项目，仅需在副本中保留版权声明与许可声明。
> 本项目按「现状」提供，不附带任何明示或默示担保（详见 LICENSE 全文）。

