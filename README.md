# FileShare 个人文件共享网站

单二进制部署的轻量文件共享服务，前端页面已嵌入程序内，无需安装任何其他东西。

## 功能

- **上传 / 下载**：网页拖拽批量上传（上传队列 + 进度条）、整个文件夹上传（保留目录结构）、文件夹打包下载 ZIP、在线预览（图片 / 视频 / 音频 / PDF / 文本 / 代码）、视频支持拖动进度条（Range 断点下载）
- **两种存储后端，可混用**：服务器本地磁盘、阿里云对象存储 OSS（下载时 302 跳转到 OSS 签名地址，不占服务器带宽）
- **权限控制**：每个文件/文件夹可设 `公开` / `需登录才能下载` / `私有（仅自己和管理员可见）`，默认继承父文件夹
- **每日下载次数限制**：单个文件可设每天最多被下载 N 次（普通下载、分享下载、打包下载都计入）
- **容量限制**：全站占用磁盘空间上限、单文件大小上限（config.yaml 配置）
- **分享外链**：生成 `/s/xxxx` 链接，可设提取码、有效期（1小时~30天/永久）、总下载次数上限；支持分享整个文件夹供浏览、单个下载或整体打包下载
- **回收站**：删除先进回收站，可恢复或彻底删除
- **多用户**：管理员可添加用户、重置密码；文件默认归上传者所有
- **界面**：深色 / 浅色主题（跟随系统 + 手动切换）、列表按名称/大小/时间排序、复制下载直链、文件搜索
- **安全**：登录失败限流（同 IP 10 分钟 10 次）、bcrypt 密码、SameSite Cookie
- **其他**：下载统计与排行、存储用量仪表盘、重名自动加 (1)、过期会话自动清理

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
default_access: "public"  # 根目录默认权限: public / login / private
default_storage: "local"  # 新文件默认存到: local / oss
max_storage_gb: 50        # 全站容量上限(GB), 0=不限
max_upload_mb: 4096       # 单文件上限(MB), 0=不限

oss:
  enabled: false          # 改为 true 启用阿里云 OSS
  endpoint: "oss-cn-hangzhou.aliyuncs.com"
  bucket: "你的bucket名"
  access_key_id: "AK"
  access_key_secret: "SK"
  prefix: "fileshare/"    # 对象前缀
```

启用 OSS 后，上传时工具栏会出现「存到本地磁盘 / 存到阿里云 OSS」的选择框；已有文件各自记住自己的存储位置，两种后端可以共存。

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

**所有敏感配置支持环境变量注入（优先级高于 config.yaml）：**

| 环境变量 | 说明 |
|---|---|
| `FS_ADMIN_PASSWORD` | 首次启动时 admin 的初始密码（不设则为 admin123） |
| `FS_OSS_ENABLED` | `1`/`true` 启用 OSS |
| `FS_OSS_ACCESS_KEY_ID` / `FS_OSS_ACCESS_KEY_SECRET` | 阿里云 AccessKey，**只通过环境变量传入** |
| `FS_OSS_ENDPOINT` / `FS_OSS_BUCKET` / `FS_OSS_PREFIX` | OSS 连接信息 |
| `FS_LISTEN` / `FS_DATA_DIR` | 监听地址 / 数据目录 |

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
