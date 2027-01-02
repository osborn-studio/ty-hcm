#!/usr/bin/env bash
# deploy.sh：首次准备和日常更新。只动 HRM 自己的容器，不碰网关。
#
# 用法，整行命令由 load-images.sh 给出，照抄即可
#   ./deploy.sh prepare --revision <40位提交号> --app <镜像> --web <镜像> --db <镜像>   首次：检查、建卷、只启动数据库
#   ./deploy.sh up      --revision <40位提交号> --app <镜像> --web <镜像>               启动或更新后端和网页
# 镜像写成 仓库@sha256:摘要。从文件导入的镜像写 sha256:编号。
#
# 更新时：先备份，再换镜像。新版不健康就自动换回旧镜像，数据库不动。
# 数据库结构有变化时会拒绝，结构升级要按 runbook.md 单独办理。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

MODE=${1:-}
case "$MODE" in prepare | up) shift ;; *) die '用法：deploy.sh prepare --revision … --app … --web … --db …，或 deploy.sh up --revision … --app … --web …' ;; esac
REVISION='' NEW_APP='' NEW_WEB='' NEW_DB=''
while [ $# -gt 0 ]; do
  [ $# -ge 2 ] || die "$1 后面缺少内容。"
  case "$1" in
    --revision) REVISION=$2 ;;
    --app) NEW_APP=$2 ;;
    --web) NEW_WEB=$2 ;;
    --db) NEW_DB=$2 ;;
    *) die "不认识的参数：$1" ;;
  esac
  shift 2
done
match --revision "$REVISION" "$REVISION_RE"
match --app "$NEW_APP" "$IMAGE_RE"
match --web "$NEW_WEB" "$IMAGE_RE"
# 数据库镜像只在首次准备时定，平时更新不换。
if [ "$MODE" = prepare ]; then match --db "$NEW_DB" "$IMAGE_RE"; else [ -z "$NEW_DB" ] || die '更新时不换数据库镜像，去掉 --db。'; fi

# ---- 启动前检查 ----

# check_files：机密文件只检查权限和是否填完，不显示内容。
check_files() {
  local f
  for f in app.env db.env; do check_private "$HRM_DIR/$f"; check_filled "$HRM_DIR/$f"; done
  for f in config keys receipts; do [ -d "$HRM_DIR/$f" ] || die "缺少目录：$f"; done
}

# fetch 镜像：带仓库地址的从镜像仓库取，只有编号的必须已经导入。
fetch() {
  case "$1" in
    *@sha256:*) docker pull --quiet "$1" >/dev/null || die '取镜像失败。' ;;
    *) docker image inspect "$1" >/dev/null 2>&1 || die '本机没有这个镜像，请先导入。' ;;
  esac
}

# same_schema：两个镜像的结构指纹必须相同，且不能为空或未知。
same_schema() {
  local a b
  a=$(image_label "$1" hrm.schema-tree); b=$(image_label "$2" hrm.schema-tree)
  [ -n "$a" ] && [ "$a" != unknown ] && [ "$a" = "$b" ]
}

preflight() {
  # 已在运行时，更新只是替换容器，不需要再腾出整套内存。磁盘只需留出更新前那一份备份。
  local memory=1900 disk=6
  need_cmd docker python3 curl stat awk
  load_settings
  check_files
  check_web_ip
  check_proxy_ip
  check_front_net
  if [ -n "$(dc ps -q app 2>/dev/null)" ]; then memory=400; fi
  if [ "$HRM_STAGE" = production ]; then disk=8; fi
  if [ "$MODE" = prepare ]; then disk=$(first_disk); fi
  check_capacity "$disk" "$memory"
  fetch "$NEW_APP"; fetch "$NEW_WEB"
  check_image "$NEW_APP" app "$REVISION"
  check_image "$NEW_WEB" web "$REVISION"
  same_schema "$NEW_APP" "$NEW_WEB" || die '两个镜像不是同一次构建出来的。'
}

# ---- 首次准备 ----

# new_volume 名称：已存在就停，不接管来历不明的数据。
new_volume() {
  ! docker volume inspect "$1" >/dev/null 2>&1 || die "数据卷 $1 已存在。首次准备不能使用已有的卷。"
  docker volume create --label "hrm.project=$HRM_PROJECT" "$1" >/dev/null
}

prepare() {
  [ -z "$(dc ps -a -q 2>/dev/null)" ] || die '已经部署过，请用 up。'
  fetch "$NEW_DB"
  use_release "$REVISION" "$NEW_APP" "$NEW_WEB"
  set_env "DB_IMAGE=$NEW_DB"
  check_no_ports
  new_volume "$HRM_DB_VOLUME"
  new_volume "$HRM_MATERIAL_VOLUME"
  new_volume "$HRM_PURGE_VOLUME"
  # 用一次性容器挂一次空卷，让卷继承镜像内目录的属主。
  docker run --rm --label "hrm.project=$HRM_PROJECT" --network none -v "$HRM_MATERIAL_VOLUME:/data/material" \
    -v "$HRM_PURGE_VOLUME:$PURGE_IN" --entrypoint /bin/true "$NEW_APP"
  dc up -d db
  wait_healthy db 120 || die '数据库没有启动成功。查看：docker compose --env-file compose.env logs db'
  say '数据库已启动，里面还没有表。下一步按 runbook.md 装结构、开通企业，再执行 deploy.sh up。'
}

# ---- 启动和更新 ----

# start_release：先后端后网页，都健康才算成功。在 if 里调用，所以每步都要显式判断。
start_release() {
  dc up -d --no-deps app || return 1
  wait_healthy app 180 || return 1
  dc up -d --no-deps web || return 1
  wait_healthy web 60 || return 1
  smoke
}

# smoke：从网页容器内部走一遍。首页应能打开，没登录访问接口应被拒绝。
smoke() {
  dc exec -T web wget -q -O /dev/null http://127.0.0.1:8080/ || return 1
  dc exec -T web sh -c 'wget -S -q -O /dev/null http://127.0.0.1:8080/admin/v1/me 2>&1 | grep -q " 401"'
}

# go_back：换回旧镜像。没有旧版本时停掉新容器，数据库保持运行。
go_back() {
  if [ -z "$OLD_APP" ]; then
    dc stop web app || true
    die '首次启动失败，后端和网页已停止，数据没有删除。'
  fi
  use_release "$OLD_REVISION" "$OLD_APP" "$OLD_WEB"
  start_release || die '新版启动失败，换回旧版也没有成功。请保持现状并联系维护人员。'
  die "新版启动失败，已换回旧版 ${OLD_REVISION}。数据库没有改动。"
}

# check_material：app.env 里写了的业务资料必须真的放好，并且后端能读。缺了会让对应业务一直办不了。
check_material() {
  local bad
  bad=$(awk -F= '/^PLAT_[A-Z_]+=\/etc\/hrm\// { print substr($0, length($1) + 2) }' "$HRM_DIR/app.env" |
    docker run --rm -i --label "hrm.project=$HRM_PROJECT" --network none --read-only --cap-drop ALL --user 10001:10001 -v "$HRM_DIR/config:/etc/hrm:ro" \
      --entrypoint /bin/sh "$NEW_APP" -ec 'while IFS= read -r f; do [ -r "$f" ] || echo "$f"; done') || die '检查不了 config 目录。'
  [ -z "$bad" ] || die "app.env 里写了、但没放好或后端读不了的文件：$(printf '%s' "$bad" | tr '\n' ' ')"
}

# load_running：记下正在运行的版本。结构不同就拒绝。从没启动成功过的版本不算，免得以后退回到坏的版本。
load_running() {
  OLD_APP='' OLD_WEB='' OLD_REVISION=$(need HRM_REVISION)
  if ! grep -q " up $OLD_REVISION\$" "$HRM_DIR/releases.log" 2>/dev/null; then OLD_REVISION=''; return 0; fi
  OLD_APP=$(need APP_IMAGE); OLD_WEB=$(need WEB_IMAGE)
  same_schema "$OLD_APP" "$NEW_APP" || die '新旧版本的数据库结构不同，不能直接更新。请按 runbook.md 办理结构升级。'
}

up() {
  # 换库后、再次清除前不能启动，否则已清除的资料会重新能看到。
  [ ! -e "$HRM_DIR/restores/pending.env" ] || die '恢复旧备份还没有办完，先执行 restore.sh resume 或 undo。'
  [ -n "$(dc ps -q db)" ] || die '数据库没有运行。首次部署先执行 prepare。'
  # 表在第一步建，保护规则的函数在第二步才有。只查表会放行装了一半的库。
  [ "$(db_psql "$HRM_DB_NAME" <<<"SELECT to_regclass('files') IS NOT NULL AND to_regproc('per_policy_continuity') IS NOT NULL AND to_regclass('hcm_agent_token') IS NOT NULL;")" = t ] || die '数据库结构还没有装完，两份许可都要执行。'
  [ "$(db_psql "$HRM_DB_NAME" <<<"SELECT current_setting('plat.mark', true);")" = "$HRM_STAGE" ] || die '库标记与本站环境类别不一致，可能连错了库。'
  check_material
  load_running
  check_no_ports
  "$HRM_DIR/backup.sh" --kind predeploy || die '更新前备份失败，没有改动任何容器。'
  use_release "$REVISION" "$NEW_APP" "$NEW_WEB"
  start_release || go_back
  # 新版启动成功才改写“上一版”。没成功时原来的记录还能用来回滚。同一版重新执行也不改写。
  if [ -n "$OLD_APP" ] && [ "$OLD_APP$OLD_WEB" != "$NEW_APP$NEW_WEB" ]; then
    printf 'HRM_REVISION=%s\nAPP_IMAGE=%s\nWEB_IMAGE=%s\n' "$OLD_REVISION" "$OLD_APP" "$OLD_WEB" >"$HRM_DIR/previous-release.env"
  fi
  printf '%s up %s\n' "$(stamp)" "$REVISION" >>"$HRM_DIR/releases.log"
  say "版本 $REVISION 已启动。所有人需要重新登录。网关没有改动。"
}

preflight
acquire_lock
"$MODE"
