#!/usr/bin/env bash
# gateway.sh：在网关里放置或撤下 HRM 自己的一个站点文件。
#
# 用法
#   ./gateway.sh check                                                      只检查，不写文件，不重载
#   ./gateway.sh publish  --reload --peer-confirmed "<谁、什么时间答复>"     放置或替换站点文件
#   ./gateway.sh withdraw --reload --peer-confirmed "<谁、什么时间答复>"     撤下站点文件
#
# 网关的约定，脚本逐条执行：
#   1. 只动一个文件，文件名写死。不整目录复制、同步或清理，不改主配置，不重启网关，不改它的网络。
#   2. 同一时间只有一方改网关。必须先通知网关负责人，并得到“操作和验证已结束”的答复。
#   3. 先校验整份配置，通过才平滑重载。重载前后各记一次其他站点的状态码，不一致就撤下并再次重载。
#   4. 没有 --reload 就什么都不写。只放文件不重载也很危险：别人下次重载会把它带上线。
#   5. 网关会读站点目录里所有 .caddy 结尾的文件。临时文件不用这个结尾，留底放在 HRM 自己的目录。
#   6. 放站点前域名要先能解析，证书由网关自动申请。没签下来就看日志，不反复重载，次数多了会被限制。
#
# 站点目录通常归 root，要用 root 或 sudo 执行 publish 和 withdraw。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

MODE=${1:-check}
[ $# = 0 ] || shift
RELOAD=0 CONFIRMED=''
while [ $# -gt 0 ]; do
  case "$1" in
    --reload) RELOAD=1; shift ;;
    --peer-confirmed) [ $# -ge 2 ] || die '--peer-confirmed 后面要写谁在什么时间答复的。'; CONFIRMED=$2; shift 2 ;;
    *) die "不认识的参数：$1" ;;
  esac
done
MARK='# managed-by: os-hrm-gateway'
# 1 表示站点文件已改、网关还没重载。此时中断必须还原，否则别人下次重载会把它带上线。
PENDING=0

# ---- 读取配置 ----

load_gateway() {
  load_settings
  GW=$(need GATEWAY_CONTAINER); match GATEWAY_CONTAINER "$GW" '^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$'
  CONFIG=$(need GATEWAY_CONFIG); match GATEWAY_CONFIG "$CONFIG" '^/[A-Za-z0-9/._-]+$'
  SITES=$(need GATEWAY_SITES_DIR); match GATEWAY_SITES_DIR "$SITES" '^/[A-Za-z0-9/._-]+$'
  DOMAIN=$(need HRM_DOMAIN); match HRM_DOMAIN "$DOMAIN" '^[a-z0-9-]+(\.[a-z0-9-]+)+$'
  PEERS=$(need GATEWAY_PEER_URLS)
  # 文件名只有两个可能，不从参数或配置读取。
  case "$HRM_STAGE" in production) SITE=$SITES/hrm.caddy ;; trial) SITE=$SITES/hrm-trial.caddy ;; esac
  [ -d "$SITES" ] && [ ! -L "$SITES" ] || die '站点目录不存在或是链接。'
  if [ "$MODE" != check ]; then [ -w "$SITES" ] || die '没有权限写站点目录，请用 root 或 sudo 执行。'; fi
  [ "$(docker inspect --format '{{.State.Running}}' "$GW" 2>/dev/null)" = true ] || die '网关容器没有运行。'
}

# check_owner：同名文件如果不是本脚本放的，绝不覆盖或删除。
check_owner() {
  [ ! -L "$SITE" ] || die '站点文件是链接，拒绝处理。'
  [ -e "$SITE" ] || return 0
  [ "$(head -n 1 "$SITE")" = "$MARK" ] || die '同名站点文件不是 HRM 放的，拒绝处理。'
}

# ---- 网关状态，全部只读 ----

# canonical：把 JSON 整理成固定顺序，便于比较。
canonical() { python3 -I -c 'import json, sys; print(json.dumps(json.load(sys.stdin), sort_keys=True))'; }

# disk_config / live_config：磁盘上的配置，和网关正在运行的配置。
disk_config() { docker exec "$GW" caddy adapt --config "$CONFIG" --adapter caddyfile 2>/dev/null | canonical; }
live_config() { docker exec "$GW" wget -q -O - http://127.0.0.1:2019/config/ | canonical; }

# check_drift：两者不同，说明别人改了文件还没重载。此时重载会替别人上线。
check_drift() {
  local disk live
  disk=$(disk_config) || die '读不出磁盘上的网关配置。'
  live=$(live_config) || die '读不出正在运行的网关配置。'
  [ "$disk" = "$live" ] || die '网关文件和正在运行的配置不一致，可能有人改了还没重载。先和网关负责人核对。'
}

# peer_codes：逐个记录其他站点的状态码，不跟随跳转，不保存内容。
peer_codes() {
  local url code
  printf '%s\n' "$PEERS" | tr ',' '\n' | while IFS= read -r url; do
    [[ $url =~ ^https://[A-Za-z0-9.-]+(/[A-Za-z0-9/._-]*)?$ ]] || die '检查网址的格式不对。'
    code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 15 "$url" 2>/dev/null) || code=000
    printf '%s %s\n' "$code" "$url"
  done
}

# check_baseline：改动前其他站点就不正常，改动后便无法判断，所以不动。
check_baseline() {
  if grep -Eq '^(000|5[0-9][0-9]) ' "$1"; then
    cat "$1" >&2
    die '其他站点现在就有异常，先不动网关。'
  fi
}

validate() { docker exec "$GW" caddy validate --config "$CONFIG" --adapter caddyfile >"$WORK/validate.log" 2>&1; }
reload() { docker exec "$GW" caddy reload --config "$CONFIG" --adapter caddyfile >"$WORK/reload.log" 2>&1; }

# ---- 只动自己的文件 ----

# render：把域名和地址填进模板。填完后还有占位符就停。
render() {
  local ip
  ip=$(need GATEWAY_WEB_IP)
  sed -e "s#__HRM_DOMAIN__#$DOMAIN#g" -e "s#__GATEWAY_WEB_IP__#$ip#g" \
    "$HRM_DIR/hrm.caddy.template" >"$WORK/site"
  ! grep -q '__[A-Z_]*__' "$WORK/site" || die '站点模板没有填完整。'
  [ "$(head -n 1 "$WORK/site")" = "$MARK" ] || die '站点模板缺少归属标记。'
}

# put_site 来源文件：先写隐藏的临时文件再改名，网关不会读到写了一半的内容。
put_site() {
  cp -- "$1" "$SITES/.hrm-site.new"
  chmod 644 "$SITES/.hrm-site.new"
  mv -- "$SITES/.hrm-site.new" "$SITE"
}

# keep_copy：动手前把自己原来的文件留一份在 HRM 目录。
keep_copy() {
  HAD=0
  [ -e "$SITE" ] || return 0
  HAD=1
  mkdir -p -- "$HRM_DIR/gateway-history"
  cp -- "$SITE" "$HRM_DIR/gateway-history/$(stamp).caddy"
  cp -- "$SITE" "$WORK/old-site"
}

# undo_file：还没重载时出错，把自己的文件恢复成改动前的样子。
undo_file() {
  if [ "$HAD" = 1 ]; then put_site "$WORK/old-site"; else rm -f -- "$SITE"; fi
}

# before_exit：文件已改但没走完重载就中断（例如断线），把文件还原。由 lib.sh 在退出时调用。
before_exit() {
  [ "$PENDING" = 1 ] || return 0
  undo_file
  rm -f -- "$SITES/.hrm-site.new"
  PENDING=0
  warn '操作中断，HRM 站点文件已还原。重载可能已经生效，请立即运行 ./gateway.sh check 核对。'
}

# pull_back：重载后其他站点有变化，撤下自己的文件并再次重载，然后第三次核对。
pull_back() {
  rm -f -- "$SITE"
  if validate && reload; then
    sleep 3
    peer_codes >"$WORK/after2" || true
    diff "$WORK/before" "$WORK/after2" && die '其他站点的状态有变化，已撤下 HRM 站点并重载，其他站点已恢复原状。'
  fi
  die '已撤下 HRM 站点，但其他站点没有恢复原状。立即联系网关负责人，不要继续操作网关。'
}

# ---- 三种操作 ----

# require_consent：人工确认必须写清楚。脚本只能记录，不能替人核实。
require_consent() {
  [ "$RELOAD" = 1 ] || die '没有写 --reload，没有做任何改动。'
  [ "${#CONFIRMED}" -ge 8 ] || die '先通知网关负责人，得到“操作和验证已结束”的答复后，用 --peer-confirmed 写明谁在什么时间答复。'
  case "$CONFIRMED" in *'<'* | *'>'*) die '--peer-confirmed 还是占位符。' ;; esac
}

# apply：校验、重载、核对。任何一步不对都退回。
apply() {
  validate || { undo_file; PENDING=0; die "整份网关配置没有通过校验，文件已还原，没有重载。$(tail -n 3 "$WORK/validate.log")"; }
  reload || { undo_file; PENDING=0; die '重载没有成功，文件已还原。网关仍在用原来的配置，请用 check 再核对一次。'; }
  PENDING=0
  sleep 3
  peer_codes >"$WORK/after"
  diff "$WORK/before" "$WORK/after" >&2 || pull_back
  printf '%s %s site=%s confirmed=%s\n' "$(stamp)" "$MODE" "${SITE##*/}" "$CONFIRMED" >>"$HRM_DIR/gateway-history.log"
}

# start_change：动手前的共同检查，顺序不能变。
start_change() {
  acquire_lock
  check_drift
  peer_codes >"$WORK/before"
  check_baseline "$WORK/before"
  keep_copy
}

# check_domain：域名没有解析时不放站点，否则网关会一直申请证书失败。
check_domain() { getent hosts "$DOMAIN" >/dev/null || die "域名 $DOMAIN 还没有解析。先做好解析，等它生效再执行。"; }

# wait_site：等证书签好、登录页能打开，最多 2 分钟。只读，不重载。
wait_site() {
  local n
  for n in $(seq 1 24); do
    if curl -fsS -o /dev/null --max-time 10 "https://$DOMAIN/" 2>/dev/null; then say "https://$DOMAIN 已经能打开。"; return 0; fi
    sleep 5
  done
  warn "站点已经放好，但 https://$DOMAIN 还打不开。多半是证书没签下来。看网关日志：docker logs --since 10m $GW。不要反复重载。"
}

check() {
  check_proxy_ip
  check_drift
  validate || die '现有网关配置没有通过校验。'
  peer_codes
  if [ -e "$SITE" ]; then say "HRM 站点文件：已放置（${SITE##*/}）。"; else say 'HRM 站点文件：没有放置。'; fi
  say '只做了检查，没有改动。'
}

publish() {
  require_consent
  check_web_ip
  check_proxy_ip
  check_domain
  render
  [ "$(docker inspect --format '{{.State.Health.Status}}' "$(dc ps -q web)" 2>/dev/null)" = healthy ] || die 'HRM 网页容器还不健康，先不放站点。'
  start_change
  PENDING=1
  put_site "$WORK/site"
  apply
  say '已放置并重载。其他站点状态码前后一致。'
  wait_site
}

withdraw() {
  require_consent
  [ -e "$SITE" ] || die 'HRM 站点文件本来就不在。'
  start_change
  PENDING=1
  rm -f -- "$SITE"
  apply
  say 'HRM 站点已撤下，外面已打不开。容器和数据没有改动。'
}

need_cmd docker python3 curl diff sed getent
case "$MODE" in check | publish | withdraw) ;; *) die '只支持 check、publish、withdraw。' ;; esac
load_gateway
check_owner
WORK=$(mktemp -d "$HRM_DIR/.work.XXXXXX")
"$MODE"
