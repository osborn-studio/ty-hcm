#!/usr/bin/env bash
# feishu.sh：由用户本人在服务器的网页终端里填写飞书登录的几项，写进 app.env 并重启后端。
#
# 用法
#   ./feishu.sh on     逐项提问。应用密钥输入时不显示，也不会打印出来
#   ./feishu.sh off    关闭飞书登录，并从 app.env 里去掉这几项
#   ./feishu.sh check  只查看：开没开，最近半小时的飞书登录成没成功，失败是哪一项的问题
#
# 每一项到哪里找，照 runbook.md 第 10.2 节一步步点。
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

# ask_tenant：HR 企业编号从开通记录里读，按回车确认。没有记录，或确认时输入了别的，才提问。
ask_tenant() {
  local known reply=x
  known=$(jq -r '.tenantId // empty' "$HRM_DIR/trial/company.json" 2>/dev/null) || known=''
  if [[ $known =~ ^[1-9][0-9]{0,8}$ ]]; then
    printf 'HR 企业编号是 %s，开通公司时记下的，按回车确认：' "$known"
    IFS= read -r reply
  fi
  if [ -z "$reply" ]; then export PLAT_FEISHU_TENANT_ID=$known; return 0; fi
  ask PLAT_FEISHU_TENANT_ID 'HR 企业编号，开通企业时显示过，是一个数字' '^[1-9][0-9]{0,8}$'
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
  say '飞书后台「安全设置」的重定向 URL，这两条都要登记：'
  say "  ${PLAT_PUBLIC_URL}/feishu/entry"
  say "  ${PLAT_PUBLIC_URL}/feishu/callback"
  ask PLAT_FEISHU_APP_ID '应用编号 App ID，以 cli_ 开头' '^cli_[A-Za-z0-9]{8,40}$'
  ask PLAT_FEISHU_APP_SECRET '应用密钥 App Secret，输入时不显示' '^[A-Za-z0-9]{16,64}$' secret
  say '飞书企业标识是接口返回里的 tenant_key，不要用管理后台里的企业编号代替。用飞书的 API 调试台查，步骤见手册第 10.2 节。'
  ask PLAT_FEISHU_TENANT_KEY '飞书企业标识 tenant_key' '^[A-Za-z0-9_-]{6,64}$'
  ask_tenant
  acquire_lock
  write_app
  since=$(date -u +%FT%TZ)
  apply
  [ "$(logs_off "$since")" = 0 ] || die '后端启动了，但说飞书登录没有开启。查看：docker compose --env-file compose.env logs --tail 50 app'
  say '飞书登录已开启，后端已重启。这里查不出企业标识填得对不对，要从飞书打开应用试一次。'
  say '看到「这个应用只供本公司使用」，多半是企业标识填错。执行 ./feishu.sh check 可以确认。'
}

off() {
  acquire_lock
  clear_app
  apply
  say '飞书登录已关闭，密钥已从 app.env 去掉。员工改用账号口令登录。'
}

# meaning 结果：把后端日志里的登录结果换成能看懂的话。
meaning() {
  case "$1" in
    SIGNED_IN | KEPT) say '登录成功' ;;
    BIND_REQUIRED) say '身份核对通过，还没有绑定 HR 账号，按页面提示绑定' ;;
    tenant) say '飞书企业标识不符。多半是 tenant_key 填错了，重新执行 ./feishu.sh on。也可能是打开的人不在这个飞书企业' ;;
    *kind=unreachable*) say "服务器连不上飞书（$1）。查服务器能不能访问飞书开放平台" ;;
    *kind=access*) say "这个人不在应用的可用范围里（$1）" ;;
    *kind=suspended*) say "这个人的飞书账号已离职或冻结（$1）" ;;
    *kind=code*) say "登录码过期、用过，或不属于这个应用（$1）。重新打开一次，还不行就核对应用编号" ;;
    step=*) say "飞书没有接受请求（$1）。多半是应用编号或密钥填错了，重新执行 ./feishu.sh on" ;;
    *) say "没有登录成功，原因代号 $1" ;;
  esac
}

# check：只读。看开关，再把最近半小时的登录结果逐类列出来。
check() {
  local count result
  if [ "$(env_get PLAT_FEISHU_LOGIN "$APP_ENV")" != 1 ]; then say '飞书登录没有开启。'; return 0; fi
  say '飞书登录是开着的。'
  dc logs --no-color --since 30m app 2>&1 | sed -n 's/.*FEISHU action=login result=\(.*\) cost=.*/\1/p' | sort | uniq -c >"$WORK/results"
  [ -s "$WORK/results" ] || say '最近半小时没有人用飞书登录。'
  while read -r count result; do say "$count 次：$(meaning "$result")"; done <"$WORK/results"
}

need_cmd docker awk stat jq
load_settings
check_private "$APP_ENV"
WORK=$(mktemp -d "$HRM_DIR/.work.XXXXXX")
case "${1:-}/$#" in on/1 | off/1 | check/1) "$1" ;; *) die '用法：feishu.sh on、off 或 check' ;; esac
