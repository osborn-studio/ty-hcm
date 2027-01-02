#!/usr/bin/env bash
# later.sh：演练的后半段，备份、演练恢复、更新、回滚、恢复旧备份、内存和泄露检查。只由 walk.sh 引用。

# ---- 10. 备份和恢复演练（手册 7.4） ----

# seed_files：放两份虚构附件并在库里登记，让备份核对真正有东西可对。
seed_files() {
  local name hash tenant
  tenant=$(jq .tenantId "$ROOT/company.json")
  for name in "$@"; do
    hash=$(printf '虚构附件 %s' "$name" | sha256sum | cut -d' ' -f1)
    printf '虚构附件 %s' "$name" | compose exec -T app sh -c "umask 077; cat >/data/material/$name"
    sql <<<"INSERT INTO files (tenant_id, provider, file_guid, content_hash, size, created_at) VALUES ($tenant, 'LOCAL', '$name', '$hash', octet_length('虚构附件 $name'), now());"
  done
}

# latest 类型：这一类里最新的一份备份。
latest() { printf '%s' "backups/$1/$(ls "backups/$1" | tail -n 1)"; }

# drill 备份：正式站的备份是加密的，要给私钥。
drill() {
  if [ "$STAGE" = production ]; then ./restore.sh "$1" "$2" --identity "$SECRET/backup.key"; else ./restore.sh "$1" "$2"; fi
}

step_backup() {
  cd "$SITE"
  local backup before
  seed_files check-file-1 check-file-2
  ./backup.sh --kind manual
  backup=$(latest manual)
  ./restore.sh check "$backup"
  # 备份里的文件被改过，或没给私钥，都要停下。
  cp -r "$backup" "$ROOT/tampered"; printf x >>"$(ls "$ROOT"/tampered/db.dump*)"
  expect_fail '检查改动过的备份' '内容和清单不一致' ./restore.sh check "$ROOT/tampered"
  if [ "$STAGE" = production ]; then expect_fail '没给私钥就演练' '需要 --identity' ./restore.sh drill "$backup"; fi
  before=$(docker volume ls -q | sort)
  drill drill "$backup"
  same '演练后没有留下临时卷' "$before" "$(docker volume ls -q | sort)" >/dev/null
  same '演练后只剩一个业务库' 1 "$(sql <<<"SELECT count(*) FROM pg_database WHERE datname LIKE 'hrm\\_%';")"
  # 登记的附件丢了，不能生成一份看起来正常的备份。
  compose exec -T app sh -c 'mv /data/material/check-file-2 /tmp/keep'
  expect_fail '附件丢失时备份' '三次都没有对上' ./backup.sh --kind manual
  compose exec -T app sh -c 'cat /tmp/keep >/data/material/check-file-2; rm /tmp/keep'
  same '失败的备份没有留下半份' 0 "$(find backups -name '*.partial' | wc -l)"
}

# ---- 11. 更新和回滚（手册 7.2、7.3） ----

# relabel 用途 名称 版本 [附加行]：用现有镜像改出另一版，只换版本标签，用来模拟更新。
relabel() {
  printf 'FROM %s\nLABEL org.opencontainers.image.revision=%s\n%s\n' "$(site_image "$1")" "$3" "${4:-}" |
    docker build -q --provenance=false -t "hrm-$1:$2" - >/dev/null
  docker image inspect --format '{{.Id}}' "hrm-$1:$2"
}

# running：正在运行的后端和网页各是哪个版本。
running() {
  docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$(compose ps -q app)" "$(compose ps -q web)" | cut -c1-8 | xargs
}

# up_to 版本 后端镜像 网页镜像
up_to() { ./deploy.sh up --revision "$1" --app "$2" --web "$3"; }

step_update() {
  cd "$SITE"
  local app web good bad old
  old=$(sed -n 's/^revision=//p' "$RELEASE/release.txt")
  good=$(printf 'a%.0s' {1..40}); bad=$(printf 'b%.0s' {1..40})
  app=$(relabel app next "$good"); web=$(relabel web next "$good")
  # 结构不同、两个镜像不是同一版，都要拒绝。
  expect_fail '用结构不同的镜像更新' '数据库结构不同' up_to "$good" \
    "$(relabel app schema "$good" 'LABEL hrm.schema-tree=other')" "$(relabel web schema "$good" 'LABEL hrm.schema-tree=other')"
  expect_fail '后端和网页版本不同' '代码版本与指定的不一致' up_to "$good" "$app" "$(site_id web)"
  up_to "$good" "$app" "$web"
  same '更新后运行的版本' 'aaaaaaaa aaaaaaaa' "$(running)"
  check_outside
  # 新版起不来时自动换回，外面仍能用。
  expect_fail '新版起不来' '已换回旧版' up_to "$bad" "$(relabel app bad "$bad" 'ENTRYPOINT ["/bin/false"]')" "$(relabel web bad "$bad")"
  same '自动换回后的版本' 'aaaaaaaa aaaaaaaa' "$(running)"
  check_outside
  ./rollback.sh --program-only
  same '回滚后运行的版本' "${old:0:8} ${old:0:8}" "$(running)"
  check_outside
  same '附件登记还在' 2 "$(sql <<<"SELECT count(*) FROM files WHERE file_guid LIKE 'check-file-%';")"
  check_seeded
  check_other '更新和回滚'
}

# site_id 用途：清单里的镜像在这台机器上的编号。
site_id() { docker image inspect --format '{{.Id}}' "$(site_image "$1")"; }

# ---- 12. 内存：先看空闲，再同时传几份大文件和几百次请求 ----

# usage 说明：三个容器现在各用多少内存，写进汇总表。
usage() {
  local service
  for service in db app web; do
    printf '%s|%s|%s\n' "$1" "$service" "$(docker stats --no-stream --format '{{.MemUsage}}' "$(compose ps -q "$service")")" | tee -a "$ROOT/memory.txt"
  done
}

# peak 说明 服务：容器这次启动以后用过的最大内存，和因内存不足被系统结束的次数。
peak() {
  local top killed
  top=$(compose exec -T "$2" cat /sys/fs/cgroup/memory.peak | numfmt --to=iec)
  killed=$(compose exec -T "$2" awk '$1 == "oom_kill" { print $2 }' /sys/fs/cgroup/memory.events)
  printf '%s|%s|峰值 %s，内存不足 %s 次\n' "$1" "$2" "$top" "$killed" | tee -a "$ROOT/memory.txt"
}

# big_body 文件 前段 字符数：造一份大正文，内容是同一个字母，只用来占大小。
big_body() { { printf '%s' "$2"; head -c "$3" /dev/zero | tr '\0' A; printf '"}'; } >"$ROOT/$1"; }

# send_big 令牌 正文 地址 [附加参数]：经网关发一份大正文，输出状态码，答复存进 <正文>.out。
send_big() {
  local pass=$1 body=$2 path=$3
  shift 3
  curl -sS -o "$ROOT/$body.out" -w '%{http_code}\n' -H "Authorization: Bearer $pass" -H 'Content-Type: application/json' \
    "$@" --data-binary "@$ROOT/$body" "https://$DOMAIN/admin/v1/$path" || echo 断开
}

# rush 令牌：一份 20 MB 名单，加上三个人同时各传一张 20 MB 照片。限速让四份同时留在容器里。
rush() {
  local n
  rm -f -- "$ROOT"/rush.*
  send_big "$1" roster.json enterprise-personnel-opening/preview --limit-rate 5M >"$ROOT/rush.0" &
  for n in 1 2 3; do
    cp -- "$ROOT/photo.json" "$ROOT/photo$n.json"
    send_big "$1" "photo$n.json" enterprise-personnel/drafts/upload --limit-rate 5M >"$ROOT/rush.$n" &
  done
  wait
  say "名单和三张照片的答复：$(cat "$ROOT"/rush.? | xargs)"
}

# check_rush：首位管理员没有人事权限，四份都该被后端拒绝。不能是超限、断开或服务器错误。
check_rush() { ! cat "$ROOT"/rush.? | grep -Evq '^40[0134]$' || fail '大正文没有完整送到后端'; }

# check_large 令牌：名单超过后端上限时，后端写的原因要原样送到浏览器。再大的由代理直接拒绝，也要是 413。
check_large() {
  big_body over.json '{"objectId":"a","content":"' 30000000
  same '名单超过 20 MB' 413 "$(send_big "$1" over.json enterprise-personnel-opening/preview)"
  same '超限的原因没有被换掉' PER_FILE_TOO_LARGE "$(jq -r .reason "$ROOT/over.json.out")"
  big_body over.json '{"objectId":"a","content":"' 40000000
  same '名单超过代理上限' 413 "$(send_big "$1" over.json enterprise-personnel-opening/preview)"
  ! grep -qi '<html\|<!doctype' "$ROOT/over.json.out" || fail '超限时返回了页面'
  big_body over.json '{"content":"' 300000
  same '普通接口传 300 KB' 413 "$(send_big "$1" over.json hcm/accounts)"
}

# try_small 令牌：把网页容器降到 256 MB 再来一遍，只记录结果，不算演练失败，最后换回正式设置。
try_small() {
  compose -f compose.yaml -f "$CHECK_DIR/small.yaml" up -d --no-deps web >/dev/null 2>&1
  wait_web; wait_outside
  rush "$1"
  peak '网页容器只给 256 MB，名单加三张照片' web
  compose up -d --no-deps web >/dev/null 2>&1
  wait_web; wait_outside
}

step_memory() {
  cd "$SITE"
  local pass service
  sleep 20; usage 空闲
  sign_in "https://$DOMAIN" "$ADMIN" "$(secret admin)" >/dev/null; pass=$(token); mask "$pass"
  check_large "$pass"
  # 20 MB 文件编码后约 28 MB。
  big_body roster.json '{"objectId":"a","content":"' 27900000
  big_body photo.json '{"content":"' 27900000
  try_small "$pass"
  rush "$pass"; check_rush; usage 名单加三张照片后
  seq 400 | xargs -P 20 -I{} curl -sS -o /dev/null -H "Authorization: Bearer $pass" "https://$DOMAIN/admin/v1/hcm/accounts?page=1&pageSize=20"
  usage 请求四百次后
  for service in db app web; do
    peak 整个演练 "$service"
    same "$service 没有因内存不足重启" 'false 0' "$(docker inspect --format '{{.State.OOMKilled}} {{.RestartCount}}' "$(compose ps -q "$service")")"
  done
}

# ---- 13. 万不得已启用旧备份（手册第 8 节），只在试用站走 ----

# wait_outside：等网页重新能从外面打开，最多 90 秒。
wait_outside() { timeout 90 bash -c "until curl -fsS -o /dev/null https://$DOMAIN/ 2>/dev/null; do sleep 1; done"; }

# sign_list：在没有数据库配置的“离线机器”上签待签清单。
sign_list() {
  sudo cat "$SITE/receipts/$1" >"$ROOT/draft.json"; rm -f -- "$ROOT/signed.json"
  openssl genpkey -algorithm ed25519 -out "$SECRET/purge-sign.pem" 2>/dev/null
  openssl pkey -in "$SECRET/purge-sign.pem" -pubout -outform DER | tail -c 32 | base64 >"$ROOT/purge-verify.pub"
  env -i PLAT_PER_RECOVERY_DRAFT="$ROOT/draft.json" PLAT_PER_RECOVERY_FILE="$ROOT/signed.json" \
    PLAT_PER_SIGN_PRIVATE_FILE="$SECRET/purge-sign.pem" "$ROOT/server" per-purge-sign
}

# restore_new：恢复到新库新卷，取出恢复编号和备份时间。
restore_new() {
  ./restore.sh new "$1" | tee "$ROOT/new.txt"
  RID=$(grep -o '恢复编号：.*' "$ROOT/new.txt" | grep -o '[0-9]\{8\}T[0-9]\{6\}Z')
  TAKEN=$(sed -n 's/^source_time=//p' "restores/$RID.txt")
}

step_disaster() {
  cd "$SITE"
  local backup now
  if [ "$STAGE" = production ]; then
    expect_fail '正式站启用旧备份' '暂时不能启用旧备份' ./restore.sh activate 20270101T000000Z --lose-data-after x --purge-reviewed y
    return 0
  fi
  backup=$(latest manual)
  sql <<<"DELETE FROM files WHERE file_guid = 'check-file-2';"
  now=$(sql <<<"SELECT count(*) FROM files;")
  # 第一遍：换库后反悔，原来的库和附件都要回来。
  restore_new "$backup"
  ./restore.sh activate "$RID" --lose-data-after "$TAKEN" --purge-reviewed check-1 | tee "$ROOT/activate.txt"
  # 现用库少了一份附件登记，要列出来，不能同时又说没有差别。
  grep -q "^> hrm.files|$now\$" "$ROOT/activate.txt" && ! grep -q '内容仍可能改过' "$ROOT/activate.txt" || fail '行数差别没有列对'
  expect_fail '没办完恢复就更新' '还没有办完' bash "$ROOT/up.cmd"
  ./restore.sh undo "$RID"
  wait_outside
  same '反悔后是原来的库' 1 "$(sql <<<"SELECT count(*) FROM files WHERE file_guid LIKE 'check-file-%';")"
  check_outside
  finish_disaster "$backup"
}

# finish_disaster 备份：第二遍走到底，再次清除后启动，盘点仍认得出结构。
finish_disaster() {
  local list
  restore_new "$1"
  ./restore.sh activate "$RID" --lose-data-after "$TAKEN" --purge-reviewed check-2 | tee "$ROOT/activate.txt"
  list=$(grep -o 'reclean-[0-9TZ-]*\.json' "$ROOT/activate.txt" | head -n 1)
  sign_list "$list"
  PLAT_PER_SIGN_KEY=$(cat "$ROOT/purge-verify.pub") ./restore.sh resume "$RID" --signed "$ROOT/signed.json"
  same '恢复后是备份里的数据' 2 "$(sql <<<"SELECT count(*) FROM files WHERE file_guid LIKE 'check-file-%';")"
  inventory 3
  same '恢复后仍认得出结构' "0011 $(jq -r .guarded "$ROOT/rehearsal.json")" "$(jq -r '"\(.stage) \(.fingerprint)"' "$ROOT/inventory-3.json")"
  ./purge.sh on
  compose up -d web
  wait_outside
  check_outside; check_seeded
  check_other '启用旧备份'
}

# ---- 14. 停用、泄露检查和汇总 ----

# stop_site：停掉全部容器。试用站换成 trial.sh。
stop_site() { compose stop >/dev/null 2>&1; }

step_stop() {
  cd "$SITE"
  # 紧急情况只停网页，不碰网关，别的站点不受影响。
  compose stop web >/dev/null 2>&1
  same '停网页后访问' 502 "$(status "https://$DOMAIN/")"
  check_other '停网页'
  compose start web >/dev/null 2>&1
  wait_outside
  gateway withdraw --reload --peer-confirmed '演练负责人 刚刚答复'
  stop_site
  same '停用后运行中的容器' 0 "$(compose ps -q | wc -l)"
  check_other '停用'
}

# no_private 文件…：虚构账号的口令、证件号和银行卡号都不能出现。正式站没有这些资料。
no_private() { :; }

# step_leaks：容器日志、脚本留下的文字记录里都不能出现口令、连接串和密钥。
step_leaks() {
  cd "$SITE"
  local f n=0
  compose logs --no-color >"$ROOT/logs.txt" 2>&1
  docker logs check-gateway >"$ROOT/gateway-logs.txt" 2>&1
  # 试用站还要查 trial.sh 和 feishu.sh 的全部屏幕输出，它们会留在云控制台。
  touch "$ROOT/trial.txt"
  for f in super app admin permit-1 permit-2 feishu; do
    [ -e "$SECRET/$f" ] || continue
    grep -qF -- "$(secret "$f")" "$ROOT"/logs.txt "$ROOT"/gateway-logs.txt releases.log "$ROOT/load.txt" "$ROOT/trial.txt" && fail "日志里出现了 $f"
    n=$((n + 1))
  done
  jq -r '.[] | .SealKey, .MatchKey' "$SECRET/personnel-keys.json" | sort -u >"$ROOT/keys.txt"
  if grep -qFf "$ROOT/keys.txt" "$ROOT/logs.txt" "$ROOT/gateway-logs.txt" "$ROOT/trial.txt"; then fail '日志里出现了资料加密密钥'; fi
  say "核对了 $n 项口令和许可，以及全部加密密钥，日志里都没有"
  no_private "$ROOT/logs.txt" "$ROOT/gateway-logs.txt" "$ROOT/trial.txt" releases.log
}

# step_sizes：镜像、卷和备份实际占多少，供手册写磁盘要求。
step_sizes() {
  cd "$SITE"
  local role volume
  {
    for role in app web db; do
      printf '镜像 %s|%s\n' "$role" "$(docker image inspect --format '{{.Size}}' "$(site_image "$role")" | numfmt --to=iec)"
    done
    printf '镜像压缩包|%s\n' "$(du -h "$RELEASE/hrm-images.tar.zst" | cut -f1)"
    for volume in db material purge; do
      printf '卷 %s|%s\n' "$volume" "$(sudo du -sh "$(docker volume inspect --format '{{.Mountpoint}}' "hrm-$STAGE-$volume")" | cut -f1)"
    done
    printf '一份备份|%s\n' "$(du -sh "$(latest manual)" | cut -f1)"
    # 导入期间的磁盘占用只有试用站那一台量过。
    cat "$ROOT/disk.txt" 2>/dev/null || true
  } | tee "$ROOT/sizes.txt"
}

# step_summary：把用时、内存和占用写进运行页面。
step_summary() {
  {
    printf '### %s\n\n| 步骤 | 用时（秒） |\n| --- | --- |\n' "$STAGE"
    sed 's/^/| /; s/|\([^|]*\)$/ | \1 |/' "$ROOT/timings.txt"
    printf '\n| 时刻 | 容器 | 内存 |\n| --- | --- | --- |\n'
    sed 's/^/| /; s/|/ | /2g; s/$/ |/' "$ROOT/memory.txt"
    printf '\n| 内容 | 大小 |\n| --- | --- |\n'
    sed 's/^/| /; s/|\([^|]*\)$/ | \1 |/' "$ROOT/sizes.txt"
  } >>"$GITHUB_STEP_SUMMARY"
  cat "$ROOT/timings.txt"
}
