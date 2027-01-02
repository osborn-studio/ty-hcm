#!/usr/bin/env bash
# backup.sh：同时备份数据库、附件和业务配置，并核对三者能互相对上。
#
# 用法：./backup.sh [--kind manual|scheduled|predeploy|final]
# 结果：backups/<类型>/<UTC 时间>/，先写到 .partial，全部核对通过才改成正式名称。
# 不包含：人员密钥文件、app.env、db.env。它们要由保管人另外存放，缺了密钥，备份无法读出证件等资料。
# 到期清除记录也不放进备份包，另存到 backups/purge-log/<UTC 时间>/，交给另一位保管人。
# 不做：不删除任何旧备份，不上传。空间不足会停下。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

KIND=manual
while [ $# -gt 0 ]; do
  case "$1" in
    --kind) [ $# -ge 2 ] || die '--kind 后面要写类型。'; KIND=$2; shift 2 ;;
    *) die "不认识的参数：$1" ;;
  esac
done
match --kind "$KIND" '^(manual|scheduled|predeploy|final)$'

# 没做完就中断时，半份备份里可能有还没加密的资料，退出前删掉。由 lib.sh 在退出时调用。
PART=''
before_exit() { if [ -n "$PART" ] && [ -d "$PART" ]; then rm -rf -- "$PART"; fi; }

# ---- 准备 ----

# load_backup_settings：正式站没有加密公钥就不备份，避免留下明文资料。
load_backup_settings() {
  load_settings
  APP_IMAGE=$(need APP_IMAGE); match APP_IMAGE "$APP_IMAGE" "$IMAGE_RE"
  RECIPIENT=$(need BACKUP_AGE_RECIPIENT)
  if [ "$RECIPIENT" = none ]; then
    [ "$HRM_STAGE" = trial ] || die '正式站必须填写备份加密公钥。'
    return 0
  fi
  match BACKUP_AGE_RECIPIENT "$RECIPIENT" '^age1[a-z0-9]{58}$'
  need_cmd age
}

# check_space：按数据库和附件的实际大小估算，外加 2 GB 余量。
check_space() {
  local db_mb files_mb free_mb
  db_mb=$(db_psql postgres <<<"SELECT pg_database_size('$HRM_DB_NAME') / 1048576;")
  files_mb=$(material_run "$HRM_MATERIAL_VOLUME" ro 'du -sm /data/material | cut -f1' </dev/null)
  free_mb=$(df -Pm "$HRM_DIR" | awk 'NR == 2 { print $4 }')
  [ "$free_mb" -gt $((db_mb + files_mb * 2 + 2048)) ] || die "磁盘只剩 ${free_mb} MB，不够完成这次备份。"
}

# ---- 数据库：在同一个只读快照里取转储、行数和附件登记 ----

# open_session：开一条保持不断的数据库会话，用来固定快照。
open_session() {
  mkfifo "$WORK/in" "$WORK/out"
  db_psql "$HRM_DB_NAME" <"$WORK/in" >"$WORK/out" 2>"$WORK/psql.err" &
  SESSION_PID=$!
  exec 3>"$WORK/in" 4<"$WORK/out"
}

# ask 语句：发一条语句，读到结束标记为止。超时或会话断开返回失败。
ask() {
  local line
  printf "%s\nSELECT '#END#';\n" "$1" >&3
  while IFS= read -r -t 900 line <&4; do
    [ "$line" != '#END#' ] || return 0
    printf '%s\n' "$line"
  done
  return 1
}

close_session() {
  printf 'COMMIT;\n' >&3
  exec 3>&- 4<&-
  wait "$SESSION_PID"
  rm -f -- "$WORK/in" "$WORK/out"
}

# dump_db 目录：三份结果描述同一时刻，备份期间有人写入也不影响核对。
dump_db() {
  local snap
  open_session
  snap=$(ask 'BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY; SELECT pg_export_snapshot();') || return 1
  match 快照编号 "$snap" '^[0-9A-F-]+$'
  dc exec -T db pg_dump -U postgres -d "$HRM_DB_NAME" -Fc --snapshot="$snap" </dev/null >"$1/db.dump" || return 1
  ask "$COUNT_SQL" >"$1/rows.txt" || return 1
  ask "$REFS_SQL" >"$1/refs.txt" || return 1
  # 试用站的虚构数据用了专门的模式名，恢复时要照原样设回。
  ask "SELECT coalesce((SELECT substr(c, 13) FROM pg_db_role_setting s JOIN pg_database d ON d.oid = s.setdatabase, unnest(s.setconfig) c WHERE d.datname = current_database() AND s.setrole = 0 AND c LIKE 'search_path=%'), '');" >"$1/search_path.txt" || return 1
  close_session || return 1
  # 能读出目录，才说明转储文件完整。
  dc exec -T db pg_restore --list <"$1/db.dump" >/dev/null || return 1
  [ -s "$1/rows.txt" ]
}

# ---- 附件和配置 ----

# dump_files 目录：先打包，再核对数据库登记的每个附件都在包里且内容一致。
dump_files() {
  local missing absent
  material_run "$HRM_MATERIAL_VOLUME" ro 'cd /data/material && tar -cf - .' </dev/null >"$1/material.tar" || return 1
  material_hashes "$HRM_MATERIAL_VOLUME" >"$1/files.txt" || return 1
  missing=$(unmatched_refs "$1/files.txt" "$1/refs.txt")
  # 再确认登记的文件名确实进了压缩包。
  tar -tf "$1/material.tar" | sed 's#^\./##' | sort >"$WORK/names.txt" || return 1
  cut -d'|' -f1 "$1/refs.txt" | sort >"$WORK/wanted.txt"
  absent=$(comm -23 "$WORK/wanted.txt" "$WORK/names.txt" | wc -l | tr -d ' ')
  [ "$missing" = 0 ] && [ "$absent" = 0 ] && return 0
  warn "有 ${missing} 个附件对不上、${absent} 个不在包里。"
  return 1
}

# dump_config 目录：打包业务配置和证据。发现密钥内容就停，密钥不能和备份放在一起。
dump_config() {
  docker run --rm --label "hrm.project=$HRM_PROJECT" --network none --read-only --cap-drop ALL --user 10001:10001 \
    -v "$HRM_DIR/config:/c:ro" --entrypoint /bin/sh "$APP_IMAGE" -ec \
    'if grep -rlq SealKey /c; then echo "config 目录里混入了密钥文件" >&2; exit 1; fi; cd /c && tar -cf - .' >"$1/config.tar"
  cp -- "$ENV_FILE" "$1/compose.env"
  cp -- "$HRM_DIR/compose.yaml" "$1/compose.yaml"
}

# ---- 收尾 ----

# seal 目录：加密后才删除本次产生的明文。行数和附件清单也加密。
seal() {
  local f
  [ "$RECIPIENT" != none ] || return 0
  for f in "$1"/*; do
    age -r "$RECIPIENT" -o "$f.age" "$f"
    rm -f -- "$f"
  done
}

# write_manifest 目录：记录时间、版本和每个文件的摘要。
write_manifest() {
  local f
  {
    printf 'format=1\ncreated_at=%s\nkind=%s\nstage=%s\n' "$ID" "$KIND" "$HRM_STAGE"
    printf 'project=%s\ndatabase=%s\n' "$HRM_PROJECT" "$HRM_DB_NAME"
    printf 'revision=%s\n' "$(env_get HRM_REVISION "$ENV_FILE")"
    printf 'schema_tree=%s\n' "$(image_label "$APP_IMAGE" hrm.schema-tree)"
    printf 'excluded=personnel-keys app.env db.env\n'
    for f in "$1"/*; do
      case "$f" in */manifest.txt) continue ;; esac
      printf 'file=%s|%s\n' "${f##*/}" "$(sha256sum "$f" | cut -d' ' -f1)"
    done
  } >"$1/manifest.txt"
}

# attempt：后台每分钟会清理到期文件，可能刚好撞上。对不上就整份重做，最多三次。
attempt() {
  local n
  for n in 1 2 3; do
    rm -rf -- "$PART"; mkdir -p -- "$PART"
    WORK=$(mktemp -d "$HRM_DIR/.work.XXXXXX")
    if dump_db "$PART" && dump_files "$PART"; then return 0; fi
    warn "第 $n 次没有对上，重新备份。"
    exec 3>&- 4<&- || true
    rm -rf -- "$WORK"
    sleep 20
  done
  return 1
}

# export_purge_log：记录和核对结果另存一份。先核对再打包，所以核对的那一行一定在包里。
export_purge_log() {
  local part=$HRM_DIR/backups/purge-log/$ID.partial
  purge_started || return 0
  mkdir -p -- "$part"
  purge_ops per-purge-check >"$part/check.txt" && purge_pack "$part/records.tar" || { rm -rf -- "$part"; return 1; }
  # 核对结果只有企业编号、行号和校验值，不加密，方便保管人直接对照。
  if [ "$RECIPIENT" != none ]; then
    age -r "$RECIPIENT" -o "$part/records.tar.age" "$part/records.tar" && rm -f -- "$part/records.tar" || { rm -rf -- "$part"; return 1; }
  fi
  mv -- "$part" "${part%.partial}"
  say "清除记录另存在：${part%.partial}。交给另一位保管人，不要和数据库备份放在一起。"
}

need_cmd docker python3 sha256sum tar comm
load_backup_settings
acquire_lock
check_space
ID=$(stamp)
FINAL=$HRM_DIR/backups/$KIND/$ID
PART=$FINAL.partial
[ ! -e "$FINAL" ] || die '同一时间的备份已存在，稍后再试。'
attempt || { rm -rf -- "$PART"; die '三次都没有对上，没有生成备份。请检查附件目录，不要继续更新。'; }
dump_config "$PART"
seal "$PART"
write_manifest "$PART"
mv -- "$PART" "$FINAL"
say "备份完成：$FINAL"
say "大小：$(du -sh "$FINAL" | cut -f1)。请按约定拷到另一台设备，密钥另外保管。"
# 数据库备份已经完成，这一步失败不影响更新，但定时和人工备份要报失败，让人去查。
if ! (export_purge_log); then
  warn '数据库备份已完成，但清除记录没有另存。请执行 ./purge.sh check 查原因。'
  case "$KIND" in manual | scheduled) exit 4 ;; esac
fi
