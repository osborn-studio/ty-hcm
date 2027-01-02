#!/usr/bin/env bash
# common.sh：演练脚本共用的工具。只在 GitHub 的临时机器上用，服务器上不要运行。

set -Eeuo pipefail
umask 077

CHECK_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
REPO=$(cd "$CHECK_DIR/../.." && pwd -P)
ROOT=${HRM_CHECK_ROOT:?缺少演练目录}
STAGE=${HRM_CHECK_STAGE:?缺少环境类别}
RELEASE=${HRM_CHECK_RELEASE:?缺少成品目录}
# 部署目录、口令目录、模拟网关的目录。
SITE=$ROOT/site SECRET=$ROOT/secret GATEWAY=$ROOT/gateway
# 示例域名，用 hosts 文件指到这台机器。
DOMAIN=hr.example.net OTHER=https://other.example.net/
ADMIN=check_admin

say() { printf '== %s\n' "$*"; }
fail() { printf '::error::%s\n' "$*" >&2; exit 1; }

# 出错时说明停在哪一行。公开日志里只写脚本位置，不写命令内容。
trap 'printf "::error::演练停在 %s 第 %s 行\n" "${BASH_SOURCE[0]##*/}" "$LINENO" >&2' ERR

# mask 值：先登记遮挡再使用，之后任何日志里出现都会变成星号。
mask() { [ "${GITHUB_ACTIONS:-}" != true ] || printf '::add-mask::%s\n' "$1"; }

# make_secret 名称：现场生成随机口令，登记遮挡后存成只有本人可读的文件。
make_secret() {
  local value
  value=$(openssl rand -hex 24)
  mask "$value"
  printf '%s' "$value" >"$SECRET/$1"
}

secret() { cat "$SECRET/$1"; }

# set_line 文件 名称 值：填写配置里的一行，没有这一行就停。
set_line() {
  FILE=$1 NAME=$2 VALUE=$3 python3 -I -c '
import os
path, name, value = (os.environ[k] for k in ("FILE", "NAME", "VALUE"))
rows = open(path, encoding="utf-8").read().split("\n")
# 每个名称只能出现一次，和部署脚本的规则相同。
hit = [i for i, row in enumerate(rows) if row.startswith(name + "=")]
assert len(hit) == 1, name
rows[hit[0]] = name + "=" + value
open(path, "w", encoding="utf-8").write("\n".join(rows))'
}

# expect_fail 说明 提示文字 命令…：命令必须失败，而且要给出预期的原因。
expect_fail() {
  local title=$1 want=$2 out
  shift 2
  if out=$("$@" 2>&1); then fail "$title：应该被拒绝，却成功了"; fi
  grep -qF -- "$want" <<<"$out" || { printf '%s\n' "$out" | tail -n 5; fail "$title：拒绝了，但原因不是「$want」"; }
  say "$title：已按预期拒绝"
}

# same 说明 预期 实际：两个值必须相同。
same() { [ "$2" = "$3" ] || fail "$1：应为 $2，实际 $3"; say "$1：$3"; }

# compose：和手册写法一致，在部署目录里执行。
compose() { docker compose --env-file compose.env "$@"; }

# sql：以容器内超级用户执行一条语句。
sql() { compose exec -T db psql -X -qAt -v ON_ERROR_STOP=1 -U postgres -d "hrm_$STAGE"; }

# site_image 用途：清单里这个用途的镜像名称。
site_image() { sed -n "s/^$1_name=//p" "$RELEASE/release.txt"; }

# sign_in 地址 账号 口令：按页面的方式加密口令并登录，输出状态码，回应存进 login.json。
sign_in() {
  local key cipher
  key=$(sed -n 's/^HRM_LOGIN_KEY=//p' "$SITE/compose.env")
  cipher=$(printf '%s' "$3" | openssl enc "-aes-$((${#key} * 8))-cbc" -K "$(printf '%s' "$key" | xxd -p -c 64)" \
    -iv "$(printf '%s' "${key:0:16}" | xxd -p)" -a -A)
  jq -cn --arg u "$2" --arg p "$cipher" '{username: $u, password: $p, grant_type: "password"}' |
    curl -sS -o "$ROOT/login.json" -w '%{http_code}' -H 'Content-Type: application/json' --data-binary @- "$1/admin/v1/login"
}

# token：取出刚才登录得到的令牌，并登记遮挡。
token() { jq -er .access_token "$ROOT/login.json"; }

# status 地址 [令牌]：只取状态码。
status() {
  if [ -n "${2:-}" ]; then curl -sS -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $2" "$1"
  else curl -sS -o /dev/null -w '%{http_code}' "$1"; fi
}

# check_login 地址：真实登录一次，再核对有权限和没登录两种情况。
check_login() {
  local pass
  same '登录' 200 "$(sign_in "$1" "$ADMIN" "$(secret admin)")"
  pass=$(token); mask "$pass"
  same '读取本人信息' 200 "$(status "$1/admin/v1/me" "$pass")"
  same '读取要系统管理员权限的账号列表' 200 "$(status "$1/admin/v1/hcm/accounts?page=1&pageSize=20" "$pass")"
  same '没有登录时读取账号列表' 401 "$(status "$1/admin/v1/hcm/accounts?page=1&pageSize=20")"
}

# other_state：别的站点现在的样子，包括容器、配置文件和页面内容。
other_state() {
  docker inspect --format '{{.Name}} {{.Id}} {{.State.StartedAt}} {{.RestartCount}}' check-gateway check-other
  sudo sha256sum "$GATEWAY/Caddyfile" "$GATEWAY/sites/other.caddy"
  curl -fsS "$OTHER"
}

# check_other 说明：别的站点和演练开始前完全一样。
check_other() { same "$1后别的站点没有变化" "$(cat "$ROOT/other.before")" "$(other_state)" >/dev/null; say "$1后别的站点没有变化"; }
