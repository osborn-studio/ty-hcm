#!/usr/bin/env bash
# feishu.sh：由用户本人在服务器的网页终端里填写飞书登录的几项，写进 app.env 并重启后端。
#
# 用法
#   ./feishu.sh on     逐项提问。应用密钥输入时不显示，也不会打印出来
#   ./feishu.sh off    关闭飞书登录，并从 app.env 里去掉这几项
#
# 应用密钥只在这里输入，不要发到聊天里，也不要写进命令行。重启后所有人要重新登录。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

APP_ENV=$HRM_DIR/app.env
NAMES='PLAT_FEISHU_LOGIN PLAT_FEISHU_APP_ID PLAT_FEISHU_APP_SECRET PLAT_FEISHU_TENANT_KEY PLAT_FEISHU_TENANT_ID PLAT_PUBLIC_URL'

# ask 名称 说明 格式 [secret]：格式不对就重新问，最多三次。机密项不回显，只说收到几位。
ask() {
  local value n
  for n in 1 2 3; do
    printf '%s：' "$2"
    if [ "${4:-}" = secret ]; then IFS= read -rs value; printf '（已收到 %s 位）\n' "${#value}"; else IFS= read -r value; fi
    if [[ $value =~ $3 ]]; then printf -v "$1" '%s' "$value"; export "${1?}"; return 0; fi
    say '格式不对，检查有没有多复制空格或少复制字符。'
  done
  die '三次都不对，没有改动。'
}

# write_app：六项写进 app.env，原来注释掉的也换掉。值从环境变量读，不出现在命令行里。
write_app() {
  awk -v names=" $NAMES " '{ k = $0; sub(/^#[ ]*/, "", k); sub(/=.*/, "", k) }
    index(names, " " k " ") && $0 ~ /=/ { if (!seen[k]++) print k "=" ENVIRON[k]; next } { print }' "$APP_ENV" >"$WORK/app.env"
}

# clear_app：六项换回样例里的注释写法，不留下任何值。
clear_app() {
  awk -v names=" $NAMES " '{ k = $0; sub(/^#[ ]*/, "", k); sub(/=.*/, "", k) }
    index(names, " " k " ") && $0 ~ /=/ { if (!seen[k]++) print "# " k "=<未填写>"; next } { print }' "$APP_ENV" >"$WORK/app.env"
}

# replace 文件：先放到同一目录再改名，中断时原文件仍完整。
replace() {
  cp -- "$1" "$APP_ENV.new"
  chmod 600 "$APP_ENV.new"
  mv -- "$APP_ENV.new" "$APP_ENV"
}

restart() { dc up -d --no-deps app && wait_healthy app 180; }

# apply：换上新配置并重启。起不来就换回原来的，再重启一次。
apply() {
  cp -p -- "$APP_ENV" "$WORK/old.env"
  replace "$WORK/app.env"
  if restart; then return 0; fi
  replace "$WORK/old.env"
  restart || die '后端没有启动成功，配置已换回原来的。请保持现状并联系维护人员。'
  die '用新配置启动失败，已换回原来的配置。'
}

# logs_off：这次启动的日志里，后端说没有开启的次数。
logs_off() { dc logs --no-color --since "$1" app 2>&1 | grep -c FEISHU_LOGIN_OFF || true; }

on() {
  local since
  [ -t 0 ] || die '要在能输入的终端里运行，例如云控制台的网页终端。'
  PLAT_FEISHU_LOGIN=1 PLAT_PUBLIC_URL=https://$(need HRM_DOMAIN)
  export PLAT_FEISHU_LOGIN PLAT_PUBLIC_URL
  say "对外网址是 ${PLAT_PUBLIC_URL}，飞书后台登记的回调地址应为 ${PLAT_PUBLIC_URL}/feishu/callback"
  ask PLAT_FEISHU_APP_ID '应用编号，以 cli_ 开头' '^cli_[A-Za-z0-9]{8,40}$'
  ask PLAT_FEISHU_APP_SECRET '应用密钥，输入时不显示' '^[A-Za-z0-9]{16,64}$' secret
  ask PLAT_FEISHU_TENANT_KEY '飞书企业标识' '^[A-Za-z0-9_-]{6,64}$'
  ask PLAT_FEISHU_TENANT_ID '对应的 HR 企业编号，开通企业时显示过' '^[1-9][0-9]{0,8}$'
  acquire_lock
  write_app
  since=$(date -u +%FT%TZ)
  apply
  [ "$(logs_off "$since")" = 0 ] || die '后端启动了，但说飞书登录没有开启。查看：docker compose --env-file compose.env logs --tail 50 app'
  say '飞书登录已开启，后端已重启。现在从飞书打开应用试一次。'
}

off() {
  acquire_lock
  clear_app
  apply
  say '飞书登录已关闭，密钥已从 app.env 去掉。员工改用账号口令登录。'
}

need_cmd docker awk stat
load_settings
check_private "$APP_ENV"
WORK=$(mktemp -d "$HRM_DIR/.work.XXXXXX")
case "${1:-}/$#" in on/1 | off/1) "$1" ;; *) die '用法：feishu.sh on，或 feishu.sh off' ;; esac
