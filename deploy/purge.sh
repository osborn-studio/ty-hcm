#!/usr/bin/env bash
# purge.sh：到期清除的首次启用、核对和开关。只动 HRM 自己的后端和清除记录。
#
# 用法
#   ./purge.sh init    首次启用：新建清除记录，登记到数据库，并打开到期清除。只做一次
#   ./purge.sh check   核对记录和数据库，显示行号和校验值
#   ./purge.sh off     停止到期清除。到期资料会保持待处理，不会丢
#   ./purge.sh on      重新打开。恢复旧备份后，必须先由人补登暂缓，再打开
#
# on 和 off 会重启后端，所有人要重新登录。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

[ $# = 1 ] || die '用法：purge.sh init|check|on|off'
MODE=$1

# switch 开关值：改配置后重启后端。首次部署时后端还没启动，只改配置。
switch() {
  set_env "HRM_PURGE_DIR=$1"
  if [ -z "$(dc ps -q app)" ]; then
    say '后端还没有运行，启动后按新设置执行。'
    return 0
  fi
  dc up -d --no-deps app
  wait_healthy app 180 || die '后端没有启动成功。查看：docker compose --env-file compose.env logs --tail 50 app'
  say '后端已重启，所有人需要重新登录。'
}

# init：已经有记录就停。记录丢失时程序也会拒绝重建，不能当成首次。
init() {
  ! purge_started || die '已经启用过。查看用 check，打开用 on。'
  purge_ops per-purge-init -e PLAT_PER_PURGE_JOURNAL_FIRST=1 || die '启用没有成功，看上面最后一行。'
  switch "$PURGE_IN"
  say '到期清除已启用。请把上面的行号和校验值交给保管人留底。'
}

# check：记录被改动、缺号、丢失，或数据库比记录旧，都会失败。
check() {
  purge_started || die '还没有启用到期清除。'
  purge_ops per-purge-check || die '核对没有通过。先不要清除，也不要修改或删除记录文件。'
  if [ -n "$HRM_PURGE_DIR" ]; then say '到期清除现在是打开的。'; else say '到期清除现在是关着的。'; fi
}

# on：核对通过才打开。上一次恢复还没办完时不能打开。
on() {
  [ ! -e "$HRM_DIR/restores/pending.env" ] || die '恢复旧备份还没有办完，不能打开。'
  check
  switch "$PURGE_IN"
  say '到期清除已打开。'
}

off() {
  switch ''
  say '到期清除已停止。记录没有改动。'
}

need_cmd docker awk stat
load_settings
APP_IMAGE=$(need APP_IMAGE); match APP_IMAGE "$APP_IMAGE" "$IMAGE_RE"
case "$MODE" in
  check) check ;;
  init | on | off) acquire_lock; "$MODE" ;;
  *) die '只支持 init、check、on、off。' ;;
esac
