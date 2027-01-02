#!/usr/bin/env bash
# restore.sh：把备份恢复到全新的库和全新的附件卷，核对后再由人决定是否启用。
# 任何情况下都不覆盖、不删除正在用的库和附件。
#
# 用法
#   ./restore.sh check    <备份目录>                     只核对文件摘要
#   ./restore.sh drill    <备份目录> [--identity 私钥]   恢复演练，核对后只清掉本次建的临时库和卷
#   ./restore.sh new      <备份目录> [--identity 私钥]   恢复到新库新卷并保留，不启用
#   ./restore.sh activate <恢复编号> --lose-data-after <备份时间> --purge-reviewed <复清核对记录号> [--live-damaged]
#                                                        停服务、切换库，导出待签清单后停下
#   ./restore.sh resume   <恢复编号> --signed <已签清单>  再次清除，核对后启动后端
#   ./restore.sh undo     <恢复编号>                     还没启动前反悔，换回原来的库
#
# activate 会让备份时间之后的业务数据不再生效，还会让已按期清除的资料重新出现，所以要再清除一遍。
# 只在现用库已经损坏、无法继续修复时使用。平时出错应修程序再往前走。
# 目前只允许试用站使用，原因见 runbook.md 第 8 节。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

MODE=${1:-}
TARGET=${2:-}
IDENTITY='' LOSE='' PURGE='' SIGNED='' DAMAGED=0
[ -n "$TARGET" ] || die '用法：restore.sh check|drill|new|activate|resume|undo <备份目录或恢复编号> [选项]'
shift 2
while [ $# -gt 0 ]; do
  case "$1" in
    --identity) [ $# -ge 2 ] || die '--identity 后面要写私钥文件。'; IDENTITY=$2; shift 2 ;;
    --lose-data-after) [ $# -ge 2 ] || die '--lose-data-after 后面要写备份时间。'; LOSE=$2; shift 2 ;;
    --purge-reviewed) [ $# -ge 2 ] || die '--purge-reviewed 后面要写核对记录号。'; PURGE=$2; shift 2 ;;
    --signed) [ $# -ge 2 ] || die '--signed 后面要写已签清单。'; SIGNED=$2; shift 2 ;;
    --live-damaged) DAMAGED=1; shift ;;
    *) die "不认识的参数：$1" ;;
  esac
done

# ---- 核对备份 ----

meta() { env_get "$1" "$TARGET/manifest.txt"; }

# check_backup：清单、摘要、站点类别全部对上才继续。
check_backup() {
  local line name sum n=0
  [ -d "$TARGET" ] && [ -f "$TARGET/manifest.txt" ] || die '这不是一份完整备份。'
  case "$TARGET" in *.partial | *.partial/) die '这份备份没有做完。' ;; esac
  [ "$(meta format)" = 1 ] || die '不认识这份备份的格式。'
  [ "$(meta stage)" = "$HRM_STAGE" ] || die '备份来自另一类站点，试用站和正式站不能混用。'
  while IFS= read -r line; do
    name=${line#file=}; sum=${name#*|}; name=${name%%|*}
    match 文件名 "$name" '^[a-z_]+\.[a-z.]+$'
    [ "$(sha256sum "$TARGET/$name" | cut -d' ' -f1)" = "$sum" ] || die "$name 的内容和清单不一致。"
    n=$((n + 1))
  done < <(grep '^file=' "$TARGET/manifest.txt")
  [ "$n" = 9 ] || die '备份缺少文件。'
  say "备份完整，共 $n 个文件，时间 $(meta created_at)。"
}

# unseal：解密到只有本人可读的临时目录，脚本退出时自动清掉。
unseal() {
  local f out
  WORK=$(mktemp -d "$HRM_DIR/.work.XXXXXX")
  for f in "$TARGET"/*; do
    out=$WORK/$(basename "$f" .age)
    case "$f" in
      *.age)
        [ -n "$IDENTITY" ] || die '备份已加密，需要 --identity 指定私钥文件。'
        need_cmd age
        check_private "$IDENTITY"
        age -d -i "$IDENTITY" -o "$out" "$f" ;;
      *) cp -- "$f" "$out" ;;
    esac
  done
}

# ---- 恢复到新库新卷 ----

# create_targets：名称带时间。已存在就停，绝不重用。
create_targets() {
  local suffix
  suffix=$(printf '%s' "$RID" | tr -d 'TZ')
  NEW_DB=${HRM_DB_NAME}_r${suffix}
  NEW_VOLUME=${HRM_PROJECT}-material-r${suffix}
  match 新库名 "$NEW_DB" '^[a-z][a-z0-9_]{1,62}$'
  ! db_exists "$NEW_DB" || die '新库名已存在。'
  ! docker volume inspect "$NEW_VOLUME" >/dev/null 2>&1 || die '新附件卷已存在。'
  db_psql postgres <<<"CREATE DATABASE \"$NEW_DB\" OWNER \"$HRM_DB_USER\" TEMPLATE template0;"
  db_psql postgres <<<"REVOKE ALL ON DATABASE \"$NEW_DB\" FROM PUBLIC;"
  warn "如果中途失败，临时库 ${NEW_DB} 和卷 ${NEW_VOLUME} 会留下，由人核对后再删。"
  docker volume create --label "hrm.project=$HRM_PROJECT" --label "hrm.restore=$RID" "$NEW_VOLUME" >/dev/null
}

# restore_settings：库标记和模式名是数据库级设置，不在转储里，要单独设回。
# 缺了标记，后端会拒绝连接；缺了模式名，会找不到表。
restore_settings() {
  local path
  db_psql postgres <<<"ALTER DATABASE \"$NEW_DB\" SET plat.mark = '$HRM_STAGE';"
  path=$(cat "$WORK/search_path.txt")
  [ -n "$path" ] || return 0
  match 模式名 "$path" '^[a-z][a-z0-9_]*(, ?[a-z][a-z0-9_]*)*$'
  db_psql postgres <<<"ALTER DATABASE \"$NEW_DB\" SET search_path TO $path;"
}

load_data() {
  dc exec -T db pg_restore -U postgres -d "$NEW_DB" --no-owner --role="$HRM_DB_USER" --exit-on-error <"$WORK/db.dump"
  restore_settings
  material_run "$NEW_VOLUME" rw 'tar -xf - -C /data/material' <"$WORK/material.tar"
}

# verify_data：逐表行数一致，且新库登记的每个附件都能在新卷里找到相同内容。
verify_data() {
  local bad mark
  mark=$(db_psql "$NEW_DB" <<<"SELECT current_setting('plat.mark', true);")
  [ "$mark" = "$HRM_STAGE" ] || die '恢复后的库标记不对。'
  row_counts "$NEW_DB" >"$WORK/rows.new"
  cmp -s "$WORK/rows.txt" "$WORK/rows.new" || die '恢复后的行数和备份记录不一致。'
  db_psql "$NEW_DB" <<<"$REFS_SQL" >"$WORK/refs.new"
  cmp -s "$WORK/refs.txt" "$WORK/refs.new" || die '恢复后的附件登记和备份记录不一致。'
  material_hashes "$NEW_VOLUME" >"$WORK/files.new"
  bad=$(unmatched_refs "$WORK/files.new" "$WORK/refs.new")
  [ "$bad" = 0 ] || die "有 $bad 个附件恢复后对不上。"
  say "核对通过：$(wc -l <"$WORK/rows.txt" | tr -d ' ') 张表，$(wc -l <"$WORK/refs.txt" | tr -d ' ') 个附件。"
}

# drop_drill：只删本次演练建的库和卷，名称和标签都要对得上。
drop_drill() {
  case "$NEW_DB" in "${HRM_DB_NAME}_r"[0-9]*) ;; *) die '临时库名不对，拒绝清理。' ;; esac
  [ "$NEW_DB" != "$HRM_DB_NAME" ] && [ "$NEW_VOLUME" != "$HRM_MATERIAL_VOLUME" ] || die '指向了现用数据，拒绝清理。'
  [ "$(docker volume inspect --format '{{index .Labels "hrm.restore"}}' "$NEW_VOLUME")" = "$RID" ] || die '临时卷标签不对，拒绝清理。'
  db_psql postgres <<<"DROP DATABASE \"$NEW_DB\";"
  docker volume rm "$NEW_VOLUME" >/dev/null
}

# run_restore：演练和正式恢复走同一条路，区别只在最后是否保留。
run_restore() {
  local started
  check_backup
  unseal
  check_capacity 6 512
  started=$(date +%s)
  RID=$(stamp)
  create_targets
  load_data
  verify_data
  mkdir -p -- "$HRM_DIR/restores"
  printf 'id=%s\nmode=%s\nsource=%s\nsource_time=%s\ndatabase=%s\nvolume=%s\nschema_tree=%s\nseconds=%s\n' \
    "$RID" "$MODE" "$TARGET" "$(meta created_at)" "$NEW_DB" "$NEW_VOLUME" "$(meta schema_tree)" \
    "$(($(date +%s) - started))" >"$HRM_DIR/restores/$RID.txt"
  cp -- "$WORK/rows.txt" "$HRM_DIR/restores/$RID.rows"
}

# ---- 启用恢复出来的数据 ----

# load_receipt：只接受 new 方式留下的、核对过的恢复结果。
load_receipt() {
  match 恢复编号 "$TARGET" "$STAMP_RE"
  RECEIPT=$HRM_DIR/restores/$TARGET.txt
  [ -f "$RECEIPT" ] || die '没有这次恢复的记录。'
  [ "$(env_get mode "$RECEIPT")" = new ] || die '演练结果不能启用。'
  NEW_DB=$(env_get database "$RECEIPT"); NEW_VOLUME=$(env_get volume "$RECEIPT")
  db_exists "$NEW_DB" || die '恢复出来的库已不存在。'
  [ "$LOSE" = "$(env_get source_time "$RECEIPT")" ] || die "必须写明 --lose-data-after $(env_get source_time "$RECEIPT")，表示知道这之后的数据不再生效。"
  [ -n "$PURGE" ] || die '必须先核对已清除资料会不会重新出现，并用 --purge-reviewed 写明记录号。'
  [ "$(env_get schema_tree "$RECEIPT")" = "$(image_label "$APP_IMAGE" hrm.schema-tree)" ] || die '备份的数据库结构和当前程序不一致。'
}

# final_backup：停写后先留一份现状。库已损坏时才允许跳过，旧库本身仍会保留。
final_backup() {
  if "$HRM_DIR/backup.sh" --kind final; then return 0; fi
  [ "$DAMAGED" = 1 ] || return 1
  warn '现用库无法备份，按 --live-damaged 继续。旧库和旧附件卷会原样保留。'
}

# show_lost：列出行数不同的表。行数相同也可能改过内容，所以不能据此认为没有损失。
show_lost() {
  local lost
  row_counts "$HRM_DB_NAME" >"$WORK/rows.live" || { warn '现用库读不出行数。'; return 0; }
  say '现用库与备份行数不同的表：'
  # 有差别时 diff 也算失败，所以先收下结果再判断。
  lost=$(diff "$HRM_DIR/restores/$TARGET.rows" "$WORK/rows.live" | grep '^[<>]') || true
  say "${lost:-没有。内容仍可能改过。}"
}

# swap_db 现用库改成的名字 要启用的库：两次改名放在一个事务里，要么都成，要么都不变。
# 启用后库名仍是原来的名字，所以登记的连接目标 PLAT_DB_TARGET 不用改。
swap_db() {
  db_psql postgres <<<"BEGIN; ALTER DATABASE \"$HRM_DB_NAME\" RENAME TO \"$1\"; ALTER DATABASE \"$2\" RENAME TO \"$HRM_DB_NAME\"; COMMIT;"
}

# ---- 换库后的再次清除：旧备份里会重新出现已经清除的资料 ----

PENDING=$HRM_DIR/restores/pending.env

# load_pending：取出换库时记下的名称，编号必须对得上。
load_pending() {
  match 恢复编号 "$TARGET" "$STAMP_RE"
  check_private "$PENDING"
  [ "$(env_get id "$PENDING")" = "$TARGET" ] || die '恢复编号和正在办理的不一致。'
  KEEP=$(env_get old_db "$PENDING"); NEW_DB=$(env_get new_db "$PENDING")
  OLD_VOLUME=$(env_get old_volume "$PENDING"); OLD_PURGE=$(env_get old_purge "$PENDING")
  RECORDS=$(env_get records "$PENDING")
}

# go_back：换回原来的库和附件卷。导出清单和再次清除都会写记录，所以记录也要一起换回。
go_back() {
  dc stop web app || true
  swap_db "$NEW_DB" "$KEEP" || die "换回失败。现用库名是 ${HRM_DB_NAME}，原来的库名是 ${KEEP}，请保持停用并由人处理。"
  set_env "HRM_MATERIAL_VOLUME=$OLD_VOLUME" "HRM_PURGE_DIR=$OLD_PURGE"
  if [ -n "$RECORDS" ]; then
    purge_unpack "$RECORDS" || die "库已换回，但清除记录没有换回。请保持停用，由人从 $RECORDS 恢复。"
  fi
  mv -- "$PENDING" "$HRM_DIR/restores/$TARGET.undone"
  dc up -d app web
}

# start_restored：只启动后端做核对，先不让 web 对外服务。到期清除这时是关着的。
start_restored() {
  dc up -d app && wait_healthy app 180 || return 1
  mv -- "$PENDING" "$HRM_DIR/restores/$TARGET.done"
  say "已切到恢复的数据，旧库保留为 ${KEEP}，旧附件卷保留为 ${OLD_VOLUME}。"
  if [ -n "$RECORDS" ]; then say '到期清除现在是关着的。先由人补登备份之后新增的暂缓，核对后执行 ./purge.sh on。'; fi
  say '网页还没有恢复。人工核对通过后再执行：docker compose --env-file compose.env up -d web'
}

# retry_ops：数据库自己的健康检查偶尔会占一个连接，让隔离检查没通过，所以最多试三次。
retry_ops() {
  local n
  for n in 1 2 3; do
    if purge_ops "$@"; then return 0; fi
    warn "第 $n 次没有成功。"
    sleep 4
  done
  return 1
}

# export_reclean：列出需要再次清除的资料，只有编号和版本。
export_reclean() {
  local name=reclean-$TARGET-$(stamp).json
  retry_ops per-purge-export -e PLAT_PER_RECOVERY_ISOLATED=1 -e "PLAT_PER_RECOVERY_DRAFT=/receipts/$name" || return 1
  say "待签清单：receipts/$name。服务保持停用。"
  say '把清单带到离线机器，对照保管人手里的行号和校验值，核对后签名。'
  say "签好后执行：./restore.sh resume $TARGET --signed <已签文件>。放弃则执行：./restore.sh undo $TARGET"
}

# activate：停服务，留底，改名切换。换库后先停下，等人签好再次清除的清单。
activate() {
  # 试用站的做法已在临时机器上走通。正式站放的是真实资料，要由人审查后再去掉这一行。
  [ "$HRM_STAGE" = trial ] || die '正式站暂时不能启用旧备份，要先由人审查，见 runbook.md 第 8 节。'
  KEEP=${HRM_DB_NAME}_old$(stamp | tr -d 'TZ')
  OLD_VOLUME=$HRM_MATERIAL_VOLUME OLD_PURGE=$HRM_PURGE_DIR RECORDS=''
  load_receipt
  [ ! -e "$PENDING" ] || die '上一次恢复还没有办完，先执行 resume 或 undo。'
  check_web_ip
  WORK=$(mktemp -d "$HRM_DIR/.work.XXXXXX")
  dc stop web app
  final_backup || { dc up -d app web; die '最后一次备份没有成功，已重新启动原来的服务。'; }
  show_lost
  if purge_started; then
    RECORDS=$HRM_DIR/restores/$TARGET.records-$(stamp).tar
    purge_pack "$RECORDS" || { dc up -d app web; die '清除记录没有另存，库没有切换，已重新启动原来的服务。'; }
  fi
  printf 'id=%s\nold_db=%s\nnew_db=%s\nold_volume=%s\nold_purge=%s\nrecords=%s\n' \
    "$TARGET" "$KEEP" "$NEW_DB" "$OLD_VOLUME" "$OLD_PURGE" "$RECORDS" >"$PENDING"
  swap_db "$KEEP" "$NEW_DB" || { rm -f -- "$PENDING"; dc up -d app web; die '库没有切换，已重新启动原来的服务。'; }
  set_env "HRM_MATERIAL_VOLUME=$NEW_VOLUME" "HRM_PURGE_DIR="
  printf '%s activate old_db=%s old_volume=%s purge=%s\n' "$(stamp)" "$KEEP" "$OLD_VOLUME" "$PURGE" >>"$HRM_DIR/restores/activated.log"
  # 从没启用过到期清除，就没有清除过资料，不需要再清一遍。
  if [ -z "$RECORDS" ]; then
    start_restored || { go_back; die '恢复的数据启动失败，已换回原来的库和附件。'; }
    return 0
  fi
  export_reclean || { go_back; die '待签清单没有导出，已换回原来的库和附件。'; }
}

# resume：按已签清单再次清除，核对通过才启动后端。中断后可以用同一份清单重来。
resume() {
  local name=reclean-signed-$TARGET-$(stamp).json
  load_pending
  check_private "$SIGNED"
  [ -n "${PLAT_PER_SIGN_KEY:-}" ] || die '先用 export PLAT_PER_SIGN_KEY 给出核对签名的公钥。'
  dc run --rm --no-deps -T --entrypoint /bin/sh ops -ec "umask 077; set -C; cat >/receipts/$name" <"$SIGNED"
  retry_ops recover-personnel-purge -e PLAT_PER_RECOVERY_ISOLATED=1 -e "PLAT_PER_RECOVERY_FILE=/receipts/$name" -e PLAT_PER_SIGN_KEY ||
    die '再次清除没有做完，服务保持停用。看上面最后一行，处理后再执行 resume，或执行 undo。'
  purge_ops per-purge-check || die '再次清除后核对没有通过，服务保持停用。'
  start_restored || die '后端没有启动成功，服务保持停用。看日志处理后再执行 resume，或执行 undo。'
}

# undo：换库后、启动前反悔。启动以后可能已有新数据，就不能再用。
undo() {
  load_pending
  go_back
  say '已换回原来的库、附件和清除记录。'
}

need_cmd docker python3 sha256sum
load_settings
APP_IMAGE=$(need APP_IMAGE); match APP_IMAGE "$APP_IMAGE" "$IMAGE_RE"
case "$MODE" in
  check) check_backup ;;
  drill)
    acquire_lock; run_restore; drop_drill
    say "演练完成，用时见 restores/$RID.txt。临时库和卷已清掉。" ;;
  new)
    acquire_lock; run_restore
    say "已恢复到新库 ${NEW_DB} 和新卷 ${NEW_VOLUME}，没有启用。恢复编号：$RID" ;;
  activate | resume | undo) acquire_lock; "$MODE" ;;
  *) die '只支持 check、drill、new、activate、resume、undo。' ;;
esac
