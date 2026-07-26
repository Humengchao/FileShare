#!/bin/sh
# 首次签发 file.wqnmd.net 的 Let's Encrypt 证书, 之后由 certbot 容器自动续期。
# 在服务器 /opt/fileshare/ 目录下执行: sh init-ssl.sh
#
# 前提:
#   1. DNS: file.wqnmd.net 的 A 记录已指向本服务器
#   2. 阿里云安全组已放行 80 和 443 端口
#   3. 本脚本执行时 80 端口空闲 (nginx 尚未启动)
#
# 注意: --agree-tos 表示同意 Let's Encrypt 服务条款
#       https://letsencrypt.org/repository/
set -e
cd "$(dirname "$0")"

DOMAIN=file.wqnmd.net
EMAIL=mc@wower.org   # 证书到期提醒邮箱, 可自行修改

mkdir -p certbot/conf certbot/www data

# standalone 模式临时占用 80 端口完成首次签发
docker compose run --rm -p 80:80 --entrypoint "" certbot \
  certbot certonly --standalone -d "$DOMAIN" \
  --email "$EMAIL" --agree-tos --no-eff-email

# 证书就绪, 启动全套服务 (fileshare + nginx + certbot 续期守护)
docker compose up -d
echo ""
echo "部署完成: https://$DOMAIN"
