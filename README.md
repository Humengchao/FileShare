# FileShare 个人文件共享网站

单二进制部署的轻量文件共享服务，前端页面已嵌入程序内，无需安装任何其他东西。

## 功能

- **上传 / 下载**：拖拽批量上传（上传队列 + 进度条 + 折叠浮窗）、整个文件夹上传（保留目录结构）、**大文件分片上传 + 断点续传**（>32MB 自动分片）、文件夹打包下载 ZIP、视频拖动进度条（Range 断点下载）
- **强大的在线预览器**：图片 / 视频 / 音频 / PDF / 代码（带行号）/ **Markdown 实时渲染**，支持左右方向键在同目录文件间翻看、预览内直接收藏
- **在线编辑**：文本 / Markdown / 代码文件可网页内直接编辑保存（Ctrl/Cmd+S 保存、Tab 缩进）、可新建文本文件
- **两种存储后端，可混用**：服务器本地磁盘、阿里云对象存储 OSS（管理员可在网页配置并即时启停；管理员可直传 OSS，OSS 下载默认由服务器中转）
- **两种数据库**：默认 SQLite（零配置）；可切换 **PostgreSQL**（`db_url` 一行配置，库不存在自动创建，内置 `-migrate-db` 一键从 SQLite 迁移）
- **权限控制**：每个文件/文件夹可设 `公开` / `需登录` / `私有`，默认继承父文件夹
- **每日下载次数限制**：单文件可设每天最多下载 N 次（普通/分享/打包下载都计入，原子扣减）
- **容量限制**：管理员可动态设置本地硬盘容量上限（OSS 不计入）、单文件大小上限
- **分享外链**：`/s/xxxx` 链接，可设提取码、有效期、总下载次数上限；**扫码分享（二维码）**；文件夹可开「**收集箱**」让访客往里上传（收集来的文件私有，互不可见）
- **收藏 / 最近**：收藏常用文件、自动记录最近访问
- **API 令牌**：生成长期令牌，供脚本 / curl 免登录直传下载（`PUT /api/put?path=...` 自动建目录、可覆盖）
- **文件管理**：网格 / 列表双视图、多选批量操作、右键菜单、拖拽移动、复制、在线解压 ZIP（防 zip-slip / zip 炸弹）、键盘快捷键（`/` 搜索、`Ctrl+A` 全选、`Del` 删除、`Esc`）
- **回收站**：软删除可恢复，支持按天自动清理（站点设置）
- **管理后台**：仪表盘（存储 / 上传下载趋势折线图 / 文件类型分布）、**操作审计日志**（分页搜索）、**站点设置**（站名 / 公告 / 默认权限 / 回收站策略）、用户管理
- **界面**：深色 / 浅色主题、响应式（手机端侧栏抽屉）、图片缩略图、文件搜索
- **安全**：登录失败限流、bcrypt 密码、SameSite Cookie、API 令牌只存哈希、路径穿越 / zip-slip 防御

## 快速开始

```bash
go build -o fileshare .
./fileshare
```

首次启动会：

- 生成默认配置 `config.yaml`（可修改后重启生效）
- 创建数据目录 `./data`（SQLite 数据库 + 本地文件）
- 创建默认管理员 **admin / admin123**（请登录后立即在右上角"改密码"）

浏览器打开 http://localhost:8080 即可使用。

## 配置说明（config.yaml）

```yaml
listen: ":8080"           # 监听地址
data_dir: "./data"        # 数据目录
db_url: ""                # 留空用 SQLite；也可填 postgres://user:pass@host:5432/fileshare
default_access: "public"  # 根目录默认权限: public / login / private
default_storage: "local"  # 新文件默认存到: local / oss
max_storage_gb: 50        # 本地硬盘容量上限(GB), 0=不限；管理页可动态覆盖
max_upload_mb: 4096       # 单文件上限(MB), 0=不限

oss:
  enabled: false          # 改为 true 启用阿里云 OSS
  endpoint: "oss-cn-hangzhou.aliyuncs.com"
  bucket: "你的bucket名"
  access_key_id: "AK"
  access_key_secret: "SK"
  prefix: "fileshare/"    # 对象前缀
```

管理员可在「管理后台 → 站点设置 → 存储设置」中配置 OSS、默认上传位置和本地硬盘容量上限，保存后无需重启即可生效。启用 OSS 后，上传时工具栏会出现「存到本地磁盘 / 存到阿里云 OSS」的选择框；已有文件各自记住自己的存储位置，两种后端可以共存。

管理员登录并选择 OSS 时，浏览器会使用 5 分钟有效、仅允许写入一个随机对象键的签名 URL 直接上传，不经过 FileShare 服务器，也不会获得 AccessKey。上传完成后服务端会读取 OSS 元数据并校验实际大小，验证通过才写入文件记录；普通用户、分享收集箱和 API 上传仍由服务器中转。

浏览器直传前需要在 OSS Bucket 配置 CORS：允许 FileShare 站点来源使用 `PUT`，允许请求头 `Content-Type`。生产环境不要把来源设为 `*`，应填写实际 HTTPS 域名；OSS Endpoint 也必须能被用户浏览器访问。

OSS 文件默认由 FileShare 服务器中转下载（包括 Range 断点/视频拖动），防止公开链接被刷 OSS 流量。登录管理员可直连 OSS；管理员也可在文件的「访问权限」中设置匿名 OSS 直链总额度。额度用完后自动回到服务器中转，非管理员登录用户始终走中转。直链仅有效 5 分钟，额度统计的是签名直链的签发次数。

> 通过管理页填写的 AccessKey Secret 会保存在 FileShare 数据库中且不会在页面回显，请保护数据库及备份文件。对密钥管理要求较高的部署，仍建议使用 `FS_OSS_*` 环境变量。

## 使用 PostgreSQL（可选）

默认用 SQLite，零配置、单文件、够个人使用。若想用 PostgreSQL（多实例共享、更强并发），填 `db_url` 即可，**目标库不存在会自动创建**：

```yaml
# config.yaml —— 或用环境变量 FS_DB_URL(推荐, 避免密码落盘)
db_url: "postgres://user:pass@host:5432/fileshare"
```

```bash
# 推荐: 密码走环境变量
FS_DB_URL="postgres://user:pass@host:5432/fileshare" ./fileshare
```

`data_dir` 仍用于存放本地文件、图片缩略图和分片上传临时目录。

**从 SQLite 迁移到 PostgreSQL**（一次性搬迁已有数据）：

```bash
FS_DB_URL="postgres://user:pass@host:5432/fileshare" ./fileshare -migrate-db
```

会把 `data_dir` 下 SQLite 里的用户、文件树、分享、收藏、审计等全部搬进 PostgreSQL（会话等临时数据不迁移），完成后按上面的 `db_url` 正常启动即可。

## 用 API 令牌 / 脚本上传

在网页「API 令牌」页创建令牌，即可免登录直传（自动逐级建目录，同名文件覆盖）：

```bash
curl -H "Authorization: Bearer <令牌>" \
     -T ./db.tar.gz "https://你的站点/api/put?path=备份/db.tar.gz"
```

## 权限模型

- 权限值：`公开`（任何人可看可下载）、`需登录`（未登录可以看到但不能下载）、`私有`（列表中对他人隐藏）
- 未单独设置时**继承父文件夹**，父级都没设置则用 `default_access`
- 文件操作（改名/移动/删除/分享/改权限）：仅文件所有者和管理员
- 每日下载限额对普通下载和分享链接下载都生效

## 部署到服务器

```bash
GOOS=linux GOARCH=amd64 go build -o fileshare .
# 把 fileshare 传到服务器, 直接运行即可; 建议配 systemd + nginx 反代 https
```

## 自动部署（push main → GitHub Actions → 服务器 Docker）

仓库已内置完整流水线：[.github/workflows/deploy.yml](.github/workflows/deploy.yml)

```
push 到 main → Actions 构建镜像(带缓存) → 推送 GHCR(latest + commit sha 双 tag)
            → SSH 到服务器 docker compose pull && up -d → 健康检查
```

### 服务器架构

域名、HTTPS、证书续期由服务器级通用反代体系 **nginx-proxy + acme-companion**
(部署在 `/opt/nginx-proxy`, 整台服务器共用) 自动处理:

```
浏览器 → nginx-proxy(80/443, HTTP 强制 301 HTTPS, 证书自动签发续期)
       → fileshare:8080 (proxy 网络内部, 不对公网暴露)
```

fileshare 只需在 compose 里声明三个环境变量 (`VIRTUAL_HOST` / `VIRTUAL_PORT` /
`LETSENCRYPT_HOST`) 并接入外部网络 `proxy`, 反代与证书全自动完成, 无需手写 nginx 配置。

### 服务器一次性准备

```bash
# 1. 把仓库 deploy/ 目录拷到服务器 (本机执行)
ssh root@服务器IP "mkdir -p /opt/fileshare"
scp -r deploy/* root@服务器IP:/opt/fileshare/

# 2. 服务器上: 准备密钥文件 (管理员初始密码建议随机生成)
cd /opt/fileshare
cp fileshare.env.example fileshare.env
sed -i "s/^FS_ADMIN_PASSWORD=$/FS_ADMIN_PASSWORD=$(openssl rand -base64 24 | tr -dc 'a-zA-Z0-9' | head -c 20)/" fileshare.env
chmod 600 fileshare.env

# 3. 大文件上传的 per-vhost nginx 配置 (nginx-proxy 按域名同名文件加载)
cp vhost.d/file.wqnmd.net /var/lib/docker/volumes/nginx-proxy_vhost/_data/

# 4. DNS A 记录指向服务器、安全组放行 80/443 后, 启动:
docker compose up -d
# acme-companion 会在容器启动后自动完成证书签发, 约半分钟后 https 即可访问
```

### GitHub 仓库 Secrets（Settings → Secrets and variables → Actions）

| Secret | 内容 |
|---|---|
| `SSH_HOST` | 服务器 IP 或域名 |
| `SSH_USER` | 部署用户 |
| `SSH_PASSWORD` | 该用户的 SSH 密码（更安全的替代: 专用部署密钥, 见下） |
| `SSH_PORT` | SSH 端口，一般 22 |

> 建议尽快切换为专用部署密钥: 服务器 `ssh-keygen -t ed25519 -f deploy_key` 后把公钥追加进
> `~/.ssh/authorized_keys`, workflow 里 `password:` 换回 `key: ${{ secrets.SSH_KEY }}`,
> 然后就可以在 sshd 里关闭密码登录(`PasswordAuthentication no`), 根除公网爆破面。

配好后，向 main 推任意代码改动即自动部署；改动只涉及 `*.md` 或 `deploy/` 时不会触发。回滚：在服务器把 compose 里的 `latest` 换成任一历史 commit 的 sha tag 再 `up -d`。

### 不想给 GitHub 任何服务器凭证？

用方案 B：删掉 workflow 里的 `Deploy to server over SSH` 步骤，在服务器 compose 里取消 Watchtower 段的注释——它每 5 分钟自动检查并更新镜像，代价是部署延迟且无失败反馈。

### 流水线安全要点

- 部署仅由 `push` 到 main 触发——fork 的 PR 不会触发该 workflow，也拿不到任何 Secrets
- SSH 用专用密钥对 + 专用低权限用户，不要用 root 的常用密钥
- 业务密钥（OSS AK、管理员密码）始终只在服务器的 `fileshare.env` 里，GitHub Secrets 里只有连接服务器的凭证，两边职责分离

## 密钥与敏感信息管理（公开仓库须知）

**原则：仓库里只有模板（config.example.yaml），真实配置和密钥永远不进版本库。**

.gitignore 已忽略以下内容，克隆者按模板自建：

| 路径 | 内容 | 原因 |
|---|---|---|
| `config.yaml` | 本地配置 | 可能含 OSS 密钥 |
| `data/` | SQLite 库 + 上传的文件 | 含密码哈希、会话令牌、用户数据 |
| `.env` / `*.env` | 环境变量文件 | 密钥本体 |
| `fileshare` / `*.log` | 编译产物与日志 | 无需入库 |

**所有敏感配置支持环境变量注入（启动时优先级高于 config.yaml；管理页保存的存储设置会作为运行时配置）：**

| 环境变量 | 说明 |
|---|---|
| `FS_ADMIN_PASSWORD` | 首次启动时 admin 的初始密码（不设则为 admin123） |
| `FS_OSS_ENABLED` | `1`/`true` 启用 OSS |
| `FS_OSS_ACCESS_KEY_ID` / `FS_OSS_ACCESS_KEY_SECRET` | 阿里云 AccessKey，**只通过环境变量传入** |
| `FS_OSS_ENDPOINT` / `FS_OSS_BUCKET` / `FS_OSS_PREFIX` | OSS 连接信息 |
| `FS_LISTEN` / `FS_DATA_DIR` | 监听地址 / 数据目录 |
| `FS_DB_URL` | PostgreSQL 连接串（留空则使用 SQLite） |

### systemd 部署示例

密钥放在只有 root 可读的独立文件里：

```ini
# /etc/fileshare.env  (chmod 600)
FS_ADMIN_PASSWORD=换成强密码
FS_OSS_ENABLED=1
FS_OSS_BUCKET=my-bucket
FS_OSS_ACCESS_KEY_ID=LTAI...
FS_OSS_ACCESS_KEY_SECRET=...
```

```ini
# /etc/systemd/system/fileshare.service
[Unit]
Description=FileShare
After=network.target

[Service]
WorkingDirectory=/opt/fileshare
EnvironmentFile=/etc/fileshare.env
ExecStart=/opt/fileshare/fileshare
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

### 阿里云 AccessKey 的正确姿势

- **不要用主账号 AK**。在 RAM 控制台建一个子用户，只授予目标 bucket 的读写权限（`oss:GetObject` / `PutObject` / `DeleteObject`，Resource 限定到 `acs:oss:*:*:your-bucket/fileshare/*`）
- 万一泄漏，损失被限制在这个 bucket 前缀内；到 RAM 控制台**禁用并轮换**该 AK 即可，不影响其他业务

### GitHub 侧防护

- 公开仓库免费提供 **Secret scanning + Push protection**，在仓库 Settings → Code security 里开启，误提交阿里云 AK 时推送会被直接拦下
- 若某天真的把密钥提交过：轮换密钥是第一步（历史清洗 `git filter-repo` 只是善后，密钥一旦推上公网就视为已泄漏）
