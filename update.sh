#!/bin/bash
set -e

INSTALL_DIR="/opt/weibospider"
cd "$INSTALL_DIR"

echo "=== WeiboSpider 更新部署 ==="

# 拉取后重新执行仓库中的新版脚本，避免当前进程继续运行旧内容。
if [ "${1:-}" != "--after-pull" ]; then
    echo "→ 拉取最新代码..."
    git pull --ff-only
    exec "$0" --after-pull
fi

# 新平台服务令牌仅保存在服务器，不进入仓库或前端构建产物。
if [ ! -s .env.platform ]; then
    echo "→ 初始化平台服务配置..."
    umask 077
    printf 'BACKEND_API_TOKEN=%s\n' "$(openssl rand -hex 32)" > .env.platform
fi

# 税务导入/删除管理密钥；读取公开，写入校验此值。密钥只保存在服务器。
if ! grep -q '^TAX_ADMIN_KEY=' .env.platform; then
    umask 077
    printf 'TAX_ADMIN_KEY=%s\n' "$(openssl rand -hex 32)" >> .env.platform
fi

# 1. 重建并重启容器（--build 失败不影响已运行容器）
source scripts/compose-command.sh
echo "→ 重建镜像并重启容器..."
"${COMPOSE[@]}" up -d --build

# Nginx 在启动时解析 upstream 并缓存地址；platform 重建后 IP 变化时，
# 未重建的 market-entry 仍指向旧 IP，导致 /api/platform 502。
echo "→ 刷新入口反向代理的上游地址..."
"${COMPOSE[@]}" restart market-entry >/dev/null

# 2. 健康检查
echo "→ 健康检查微博服务..."
for i in $(seq 1 30); do
    if curl -sf http://localhost:5050/ >/dev/null 2>&1; then
        echo ""
        echo "✓ 微博服务正常"
        break
    fi
    printf "."
    sleep 2
done

if ! curl -sf http://localhost:5050/ >/dev/null 2>&1; then
    echo ""
    echo "✗ 更新后微博服务未恢复"
    echo "查看日志: docker compose logs"
    exit 1
fi

echo "→ 健康检查白酒行情服务..."
for i in $(seq 1 30); do
    if curl -sf http://localhost:5052/healthz >/dev/null 2>&1 \
        && [ "$(curl -s -o /dev/null -w '%{http_code}' http://localhost:5052/api/platform/auth/me)" = 401 ] \
        && [ "$(curl -s -o /dev/null -w '%{http_code}' http://localhost:5052/api/platform/ledger/accounts)" = 401 ] \
        && [ "$(curl -s -o /dev/null -w '%{http_code}' http://localhost:5052/api/stats)" = 401 ]; then
        "${COMPOSE[@]}" exec -T market-entry nginx -t
        echo ""
        echo "✓ 更新成功"
        # 单文件 bind mount 在 git pull 替换 inode 后，容器内看到的仍是旧文件，需检测并重建。
        if ! "${COMPOSE[@]}" exec -T site-tls cat /etc/caddy/Caddyfile | cmp -s - deploy/Caddyfile; then
            "${COMPOSE[@]}" up -d --force-recreate site-tls >/dev/null
        else
            "${COMPOSE[@]}" exec -T site-tls caddy reload --config /etc/caddy/Caddyfile
        fi
        curl --retry 12 --retry-all-errors --retry-delay 5 --connect-timeout 5 -fsS https://gaomanyi.site/login -o /dev/null || exit 1
        echo "→ 清理超出 2GB 上限的旧构建缓存..."
        docker builder prune -f --max-used-space=2GB || echo "⚠ 构建缓存清理未完成，不影响已上线服务"
        echo "全站登录: https://gaomanyi.site/login"
        exit 0
    fi
    printf "."
    sleep 2
done

echo ""
echo "✗ 更新后白酒行情服务未恢复"
echo "查看日志: docker compose logs"
exit 1
