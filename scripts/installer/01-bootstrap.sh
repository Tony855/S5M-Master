# shellcheck shell=bash
# S5M-Master installer phase 1: 01-bootstrap.sh
# Sourced by scripts/install.sh in a single strict-mode shell.
# 定位源码目录
if [[ -f "$ROOT/source/main.go" ]]; then SRC="$ROOT/source"; elif [[ -f "$ROOT/main.go" ]]; then SRC="$ROOT"; else echo "❌ 源码目录不完整" >&2; exit 1; fi

# 全局路径与变量
ENV_FILE="/etc/s5m-server.env"
OLD_ENV_FILE="/etc/s5m-server/server.env"
DB_DIR="/var/lib/s5m-server"
S5M_DOMAIN="${S5M_DOMAIN:-}"
S5M_EMAIL="${S5M_EMAIL:-}"
REQUESTED_DOMAIN="$S5M_DOMAIN"
HTTPS_ALREADY_CONFIGURED=0
NGINX_SITE="/etc/nginx/sites-available/s5m-server"
NGINX_ENABLED="/etc/nginx/sites-enabled/s5m-server"
if [[ -n "${1:-}" && -z "$REQUESTED_DOMAIN" ]]; then
  REQUESTED_DOMAIN="$1"
  S5M_DOMAIN="$REQUESTED_DOMAIN"
fi

[[ $EUID -eq 0 ]] || { echo "请使用 sudo bash scripts/install.sh" >&2; exit 1; }

# [修复 P1-7] 先补齐基础依赖，再检测现有 HTTPS
# 原因：原脚本在 apt 安装前就用 python3/openssl，最小化系统会漏检现有证书
export DEBIAN_FRONTEND=noninteractive
_bootstrap_deps=()
for c in curl python3 openssl; do
  command -v "$c" >/dev/null 2>&1 || _bootstrap_deps+=("$c")
done
[[ -d /etc/ssl/certs ]] || _bootstrap_deps+=(ca-certificates)
if [[ ${#_bootstrap_deps[@]} -gt 0 ]]; then
  echo "ℹ️ 缺少基础依赖：${_bootstrap_deps[*]}，正在安装..."
  if ! apt-get update -qq; then
    echo "❌ apt-get update 失败，请检查网络或 apt 源配置" >&2
    exit 1
  fi
  if ! apt-get install -y -qq "${_bootstrap_deps[@]}" >/dev/null; then
    echo "❌ 基础依赖安装失败：${_bootstrap_deps[*]}" >&2
    exit 1
  fi
fi

# 解析 nginx -T 输出，查找已存在的 S5M HTTPS 虚拟主机
# 只复用 443+ssl+proxy_pass 127.0.0.1:8080 且证书有效的 server 块
if command -v nginx >/dev/null 2>&1; then
  while IFS=$'\t' read -r detected_domain cert_path key_path source_file; do
    [[ -n "$detected_domain" && -n "$cert_path" && -n "$key_path" ]] || continue
    [[ "$detected_domain" != "_" && "$detected_domain" != *'*'* ]] || continue
    [[ -z "$REQUESTED_DOMAIN" || "$REQUESTED_DOMAIN" == "$detected_domain" ]] || continue
    [[ -s "$cert_path" && -s "$key_path" ]] || continue
    command -v openssl >/dev/null 2>&1 || continue
    # 校验证书是否匹配域名且未过期
    openssl x509 -in "$cert_path" -noout -checkhost "$detected_domain" >/dev/null 2>&1 || continue
    openssl x509 -in "$cert_path" -noout -checkend 0 >/dev/null 2>&1 || continue
    if nginx -t >/dev/null 2>&1; then
      S5M_DOMAIN="$detected_domain"
      HTTPS_ALREADY_CONFIGURED=1
      echo "🔐 检测到现有 S5M HTTPS 配置：$S5M_DOMAIN（$source_file），复用现有证书，不重新询问域名或签发证书。"
      break
    fi
  done < <(nginx -T 2>/dev/null | python3 -c '
import re, sys
text = re.sub(r"(?m)^\s*#.*$", "", sys.stdin.read())
# 按大括号切分 server 块
for match in re.finditer(r"(?m)^\s*server\s*\{", text):
    start = match.end()
    depth = 1
    i = start
    while i < len(text) and depth:
        if text[i] == "{": depth += 1
        elif text[i] == "}": depth -= 1
        i += 1
    block = text[start:i-1]
    listen = re.search(r"(?m)^\s*listen\s+(?:\[::\]:)?443\s+[^;]*\bssl\b[^;]*;", block)
    proxy = re.search(r"(?m)^\s*proxy_pass\s+http://127\.0\.0\.1:8080(?:[/;\s]|$)", block)
    cert = re.search(r"(?m)^\s*ssl_certificate\s+([^;]+);", block)
    key = re.search(r"(?m)^\s*ssl_certificate_key\s+([^;]+);", block)
    names = re.search(r"(?m)^\s*server_name\s+([^;]+);", block)
    if not (listen and proxy and cert and key and names): continue
    cert_path, key_path = cert.group(1).strip(), key.group(1).strip()
    for domain in names.group(1).split():
        if domain != "_" and "*" not in domain and not domain.startswith("$"):
            print("\t".join((domain, cert_path, key_path, "nginx -T server block")))
')
fi

# 未检测到现有 HTTPS 且是交互终端时，才询问域名
if [[ -z "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 0 && -t 0 ]]; then
  echo "尚未检测到可复用的 S5M HTTPS 配置。"
  read -r -p "请输入面板域名（留空则暂不配置 HTTPS）: " S5M_DOMAIN
  if [[ -n "$S5M_DOMAIN" ]]; then
    read -r -p "Let's Encrypt 邮箱 [v2wallid@gmail.com]: " S5M_EMAIL
    S5M_EMAIL="${S5M_EMAIL:-v2wallid@gmail.com}"
  fi
fi
