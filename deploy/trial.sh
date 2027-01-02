#!/usr/bin/env bash
# trial.sh：试用站专用的安装脚本。每条命令都不用人输入，没有交互终端也能执行。只允许 HRM_STAGE=trial。
#
# 按下面的次序执行。中途断了，重新执行同一条就行，已经办完的会说明并跳过。
#   ./trial.sh check                               只读检查：命令、版本、磁盘、内存、网络，以及办到了哪一步
#   ./trial.sh fetch <https 目录地址> <校验值>     下载成品并导入镜像，导入后删掉压缩包。校验值是 release.txt 的 SHA-256
#   ./trial.sh config <名称=值> …                  写三份配置。口令在这台服务器上随机生成
#   ./trial.sh prepare                             建数据卷，只启动数据库
#   ./trial.sh inventory <1|2>                     清点数据库，输出交给签发人的清单
#   ./trial.sh install <1|2> <许可> <签发公钥>     装结构。许可写 - 时从标准输入读
#   ./trial.sh company [核准摘要]                  不带摘要时只列出申请和摘要，带摘要才开通虚构公司
#   ./trial.sh material                            放启动要用的权限目录和人员名单，生成资料加密密钥
#   ./trial-seed/data.sh prepare                   换成写全了的业务资料
#   ./trial.sh purge                               启用到期清除
#   ./trial.sh up                                  启动或更新后端和网页
#   ./trial-seed/data.sh seed                      建门店、员工和入职单。退出码 75 表示到时间了，再执行同一条
#   ./trial.sh password <RSA 公钥>                 用给定的公钥加密后输出首位管理员的口令
#   ./trial.sh accounts <RSA 公钥>                 用给定的公钥加密后输出全部虚构账号和口令
#   ./trial.sh stop | start                        停用和重新启动，数据保留
#
# 要用 root 执行。屏幕输出可能留在云控制台，所以口令和密钥只写进 600 的文件，任何一步都不显示明文。
# 动网关仍用 gateway.sh，要先得到网关负责人的答复。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

# 口令、成品和各步记录各放一处，都只有 root 能读。
SECRET=$HRM_DIR/secret RELEASE=$HRM_DIR/release STATE=$HRM_DIR/trial
# 首位管理员的登录名，虚构。
ADMIN=trial_admin
# 资料加密密钥按用途分开，少一把，那类资料就存不进去。
KEY_ITEMS='TEMP ASSET PHONE ID NAME CARD REASON READING PROFILE OFFER EXEMPT_REASON SALARY DECISION_REASON REPORT NOTE FIELD_REASON PAY'
# 由人给出的配置名称，其余各项由脚本写死或读取。
CONFIG_NAMES='HRM_DOMAIN FRONT_SUBNET FRONT_WEB_IP GATEWAY_CONTAINER GATEWAY_NETWORK GATEWAY_WEB_IP GATEWAY_SITES_DIR GATEWAY_CONFIG GATEWAY_PEER_URLS'

# ---- 共用检查 ----

# only_trial：配置里写的不是试用站就停。每个会改东西的步骤都先过这一关。
only_trial() {
  [ -e "$ENV_FILE" ] || die '还没有配置，先执行 trial.sh config。'
  [ "$(need HRM_STAGE)" = trial ] || die '这份脚本只用于试用站。'
  load_settings
}

# clear_lock：连接断开时可能来不及删锁。记录的进程已经不在了，才删掉这把锁。
clear_lock() {
  local pid
  [ -d "$LOCK_DIR" ] || return 0
  pid=$(cut -d' ' -f1 "$LOCK_DIR/owner" 2>/dev/null) || pid=''
  if [[ $pid =~ ^[0-9]+$ ]] && kill -0 "$pid" 2>/dev/null; then die '另一个操作正在进行，等它结束再执行。'; fi
  rm -f -- "$LOCK_DIR/owner"
  rmdir -- "$LOCK_DIR"
  # 上次的临时目录里可能有配置的副本，一起删。
  rm -rf -- "$HRM_DIR"/.work.*
  say '上次中断留下的锁已清掉。'
}

# strays -q|-aq：本站的一次性容器，-q 只列还在跑的，-aq 全部列出。网页、后端、数据库这三个不算。
strays() {
  docker ps "$1" --filter "label=com.docker.compose.project=$HRM_PROJECT" --filter label=com.docker.compose.oneoff=True &&
    docker ps "$1" --filter "label=hrm.project=$HRM_PROJECT"
}

# settle：命令被强行结束时，它启动的一次性容器可能还在跑，还连着数据库。等它自己跑完再接着办，不和它同时改。
# 启动的请求可能刚发出去，容器看着还没启动，所以没启动的要连续看到三次，才当作不会再启动。
settle() {
  local left=180 quiet=0 ids id
  while :; do
    ids=$(strays -aq) || die '查不到容器状态。'
    [ -n "$ids" ] || return 0
    if [ -n "$(strays -q)" ]; then quiet=0; else quiet=$((quiet + 1)); fi
    [ "$quiet" -lt 3 ] || break
    [ "$left" -gt 0 ] || die "上次的操作还在容器里运行，过几分钟再执行同一条命令。容器：$(xargs <<<"$ids")"
    sleep 2; left=$((left - 2))
  done
  # 不加强制，正在跑的删不掉。
  for id in $ids; do docker rm "$id" >/dev/null 2>&1 || true; done
}

# begin：会改东西的步骤开始前，核对环境并上锁，再等上次留下的容器结束。之后调用的脚本沿用这把锁。
begin() { only_trial; clear_lock; acquire_lock; settle; }

digest() { sha256sum "$1" 2>/dev/null | cut -d' ' -f1; }
disk_free() { df -Pk "$(docker info --format '{{.DockerRootDir}}')" | awk 'NR == 2 { print int($4 / 1024) }'; }

# is_done 步骤 / set_done 步骤：记下办完的步骤。
is_done() { [ -e "$STATE/$1.done" ]; }
set_done() { stamp >"$STATE/$1.done"; }

# seeded 步骤：放虚构资料的两步由 data.sh 自己记录，这里只读它的记录。
seeded() {
  local want
  case "$1" in data-prepare) want='.done["init-key"] == true' ;; data-seed) want='.finished == true' ;; *) return 1 ;; esac
  jq -e "$want" "$STATE/seed/state.json" >/dev/null 2>&1
}

# run_release prepare|up：照抄导入镜像时给出的整行命令。
run_release() {
  local -a words
  read -r -a words < <(grep -o "\./deploy\.sh $1 .*" "$RELEASE/commands.txt" 2>/dev/null) || die '还没有导入镜像，先执行 trial.sh fetch。'
  "${words[@]}"
}

# ---- 1. 只读检查 ----

# check_versions：配置文件的 raw 写法要 Compose 2.30 以上，版本低会把口令里的 $ 当成变量。
check_versions() {
  local now
  now=$(docker compose version --short); now=${now#v}
  say "Docker $(docker version --format '{{.Server.Version}}')，Compose ${now}，镜像存储 $(docker info --format '{{.Driver}}')，$(uname -m)"
  [ "$(printf '2.30.0\n%s\n' "$now" | sort -V | head -n 1)" = 2.30.0 ] || die 'Docker Compose 版本太低，至少要 2.30。'
}

check() {
  local step
  check_versions
  say "磁盘剩 $(disk_free) MB，可用内存 $(awk '/^MemAvailable:/ { print int($2 / 1024) }' /proc/meminfo) MB"
  say '已有的 Docker 网络和网段，给本站选网段时要避开：'
  docker network ls -q | xargs docker network inspect --format '  {{.Name}} {{range .IPAM.Config}}{{.Subnet}} {{end}}'
  # 网关网络里已经用掉的地址，要先配置好网关才查得到。
  if [ -e "$ENV_FILE" ]; then
    only_trial
    say '网关网络里已登记的地址：'
    used_addresses "$(need GATEWAY_NETWORK)" | awk -F'|' 'NF > 1 { print "  " ($2 != "" ? $2 : $1) " " $5 }'
  fi
  for step in prepare install-1 install-2 company material data-prepare data-seed; do
    if is_done "$step" || seeded "$step"; then say "已办完：$step"; else say "还没办：$step"; fi
  done
  say '只做了检查，没有改动。'
}

# ---- 2. 下载成品并导入 ----

# check_room：压缩包、Docker 里的压缩内容和解开后的镜像会同时占空间，另留 5 GB。
check_room() {
  local packed unpacked want
  packed=$(env_get archive_bytes "$RELEASE/release.txt") && unpacked=$(env_get unpacked_bytes "$RELEASE/release.txt") || die 'release.txt 里没有大小。'
  match 压缩包大小 "$packed" '^[0-9]{1,12}$'; match 镜像大小 "$unpacked" '^[0-9]{1,12}$'
  want=$(((packed + unpacked * 2) / 1048576 + 5120))
  [ "$(disk_free)" -ge "$want" ] || die "磁盘只剩 $(disk_free) MB，导入镜像至少需要 ${want} MB。不要自行清理别的镜像。"
}

# broken 文件名 出错代号：33 表示对方不支持接着下，删掉断点文件，下次从头来。
broken() {
  [ "$2" != 33 ] || rm -f -- "$RELEASE/$1.part"
  die "$1 没有下载完，重新执行这一条会接着下。"
}

# grab 目录地址 文件名 校验值 [大小]：已有且内容对就不再下载。断了从断点接着下。
grab() {
  local to=$RELEASE/$2
  [ "$(digest "$to")" != "$3" ] || return 0
  # 断点文件已经够大、内容却不对，接着下没有意义，重新来。
  if [ "$(stat -c %s "$to.part" 2>/dev/null || echo 0)" -ge "${4:-1}" ] && [ "$(digest "$to.part")" != "$3" ]; then rm -f -- "$to.part"; fi
  if [ "$(digest "$to.part")" != "$3" ]; then
    curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 20 --speed-limit 1024 --speed-time 60 \
      --retry 5 --retry-all-errors -C - -o "$to.part" "$1/$2" || broken "$2" $?
  fi
  [ "$(digest "$to.part")" = "$3" ] || { rm -f -- "$to.part"; die "$2 的内容和校验值不一致，已经删掉。"; }
  mv -- "$to.part" "$to"
}

fetch() {
  local base=${1%/} want=$2
  match 下载地址 "$base" '^https://[A-Za-z0-9.-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~+-]+)*$'
  match 校验值 "$want" '^[0-9a-f]{64}$'
  install -d -m 700 "$RELEASE" "$STATE"
  clear_lock; acquire_lock
  if [ -s "$RELEASE/commands.txt" ] && [ "$(digest "$RELEASE/release.txt")" = "$want" ]; then say '这一版已经导入，跳过。'; return 0; fi
  rm -f -- "$RELEASE/commands.txt"
  grab "$base" release.txt "$want"
  # 现在用的脚本必须和镜像是同一次构建出来的。
  [ "$(digest "$RELEASE/hrm-deploy.tar.gz")" = "$(env_get deploy_sha256 "$RELEASE/release.txt")" ] ||
    die '部署文件和这份清单不是同一版。先下载同一版的 hrm-deploy.tar.gz，放进 release 目录并解开。'
  check_room
  grab "$base" hrm-images.tar.zst "$(env_get images_sha256 "$RELEASE/release.txt")" "$(env_get archive_bytes "$RELEASE/release.txt")"
  say "已下载，磁盘剩 $(disk_free) MB。"
  ./load-images.sh "$RELEASE" >"$RELEASE/commands.new"
  mv -- "$RELEASE/commands.new" "$RELEASE/commands.txt"
  rm -f -- "$RELEASE/hrm-images.tar.zst"
  say "三个镜像已导入，压缩包已删掉，磁盘剩 $(disk_free) MB。"
}

# ---- 3. 三份配置 ----

# new_secret 名称 字节数：只在还没有时生成。重新执行不会换掉已经在用的口令。
new_secret() {
  [ ! -s "$SECRET/$1" ] || return 0
  openssl rand -hex "$2" >"$SECRET/$1.new"
  mv -- "$SECRET/$1.new" "$SECRET/$1"
}

# make_dirs：业务资料、密钥和回执归容器里的运行账号，其余只有 root 能读。
make_dirs() {
  install -d -m 700 backups "$SECRET" "$STATE"
  install -d -o 10001 -g 10001 -m 700 config config/source keys receipts
  chmod 755 db-init.sh
  new_secret db-super 24; new_secret db-app 24; new_secret admin 16
}

# write_secrets：数据库口令写进两份配置。值不经过命令行参数，别的账号看不到。业务资料的几项全部打开。
write_secrets() {
  local app
  app=$(cat "$SECRET/db-app")
  if [ ! -e db.env ]; then
    printf 'POSTGRES_PASSWORD=%s\nHRM_DB_PASSWORD=%s\n' "$(cat "$SECRET/db-super")" "$app" >db.env.new
    mv -- db.env.new db.env
  fi
  if [ ! -e app.env ]; then
    DSN="postgres://hrm_app:$app@db:5432/hrm_trial?sslmode=disable" \
      awk 'index($0, "PLAT_DSN=") == 1 { print "PLAT_DSN=" ENVIRON["DSN"]; next }
        /^# PLAT_[A-Z_]+_(FILE|DIR)=\/etc\/hrm\// { sub(/^# /, "") } { print }' app.env.example >app.env.new
    mv -- app.env.new app.env
  fi
  chmod 600 db.env app.env
}

# write_names 名称=值 …：名称都带 trial，和正式站分开。网关地址直接从网关容器读。
write_names() {
  local pair proxy
  for pair in "$@"; do
    case " $CONFIG_NAMES " in *" ${pair%%=*} "*) ;; *) die "不认识的名称：${pair%%=*}" ;; esac
    match "${pair%%=*}" "${pair#*=}" '^[A-Za-z0-9._:/,-]+$'
  done
  set_env HRM_STAGE=trial HRM_PROJECT=hrm-trial HRM_DB_NAME=hrm_trial HRM_DB_USER=hrm_app HRM_DB_VOLUME=hrm-trial-db \
    HRM_MATERIAL_VOLUME=hrm-trial-material HRM_PURGE_VOLUME=hrm-trial-purge BACKUP_AGE_RECIPIENT=none "$@"
  proxy=$(docker inspect --format "{{range \$k, \$v := .NetworkSettings.Networks}}{{if eq \$k \"$(need GATEWAY_NETWORK)\"}}{{\$v.IPAddress}}{{end}}{{end}}" \
    "$(need GATEWAY_CONTAINER)") || die '找不到网关容器。'
  match 网关地址 "$proxy" '^[0-9.]{7,15}$'
  set_env "GATEWAY_PROXY_IP=$proxy"
}

config() {
  local name
  if [ -e "$ENV_FILE" ]; then
    # 样例刚复制、还没写完就断了，这一项是占位符，可以接着写。
    case "$(env_get HRM_STAGE "$ENV_FILE")" in trial | '<'*) ;; *) die '这个目录已经配置成别的站点。' ;; esac
  fi
  clear_lock; acquire_lock
  make_dirs
  [ -e "$ENV_FILE" ] || { cp -- compose.env.example "$ENV_FILE.first"; mv -- "$ENV_FILE.first" "$ENV_FILE"; }
  chmod 600 "$ENV_FILE"
  write_names "$@"
  write_secrets
  for name in $CONFIG_NAMES; do need "$name" >/dev/null; done
  # 地址冲突在这里就能查出来，不用等到启动。
  load_settings; check_front_net; check_web_ip
  say '三份配置已写好。口令在 secret 目录里，没有显示。'
}

# ---- 4. 建卷，只启动数据库 ----

volumes() { printf '%s\n' "$HRM_DB_VOLUME" "$HRM_MATERIAL_VOLUME" "$HRM_PURGE_VOLUME"; }

# ours 容器：带本站标签，或者挂的卷全是本站这三个，才算本站的。
ours() {
  local mark names name
  for mark in com.docker.compose.project hrm.project; do
    [ "$(docker container inspect --format "{{index .Config.Labels \"$mark\"}}" "$1" 2>/dev/null)" != "$HRM_PROJECT" ] || return 0
  done
  names=$(docker container inspect --format '{{range .Mounts}}{{.Type}}:{{.Name}} {{end}}' "$1" 2>/dev/null) || return 1
  [ -n "${names// /}" ] || return 1
  for name in $names; do volumes | sed 's/^/volume:/' | grep -Fx -- "$name" >/dev/null || return 1; done
}

# free_volumes：找出占着这三个卷的容器。有一个不是本站的就停，一个也不删；全是本站的才删。
free_volumes() {
  local v id held=''
  for v in $(volumes); do
    for id in $(docker ps -aq --no-trunc --filter "volume=$v"); do
      # 刚好自己删掉了的不算。
      docker container inspect "$id" >/dev/null 2>&1 || continue
      ours "$id" || die "容器 $id 占着本站的卷，但认不出是本站的，没有动它。请先查清楚是谁的。"
      held="$held $id"
    done
  done
  for id in $held; do docker rm -f "$id" >/dev/null 2>&1 || true; done
}

# drop_unused：上次建到一半就断了，数据库从没启动过，卷是空的，删掉重来。不是本站建的绝不删。
drop_unused() {
  local v mine=''
  for v in $(volumes); do
    docker volume inspect "$v" >/dev/null 2>&1 || continue
    [ "$(docker volume inspect --format '{{index .Labels "hrm.project"}}' "$v")" = "$HRM_PROJECT" ] || die "数据卷 $v 不是本站建的。"
    mine="$mine $v"
  done
  free_volumes
  # 容器刚删，卷可能要等一会儿才放开。
  for v in $mine; do docker volume rm "$v" >/dev/null 2>&1 || { sleep 5; docker volume rm "$v" >/dev/null; }; done
}

# start_db：容器已经有了，或者已经准备过，只要启动就行。
start_db() {
  dc up -d db
  wait_healthy db 120 || die '数据库没有启动成功。查看：docker compose --env-file compose.env logs --tail 50 db'
  set_done prepare
  say '数据库已在运行。'
}

prepare() {
  local v
  begin
  if is_done prepare || [ -n "$(dc ps -a -q db 2>/dev/null)" ]; then start_db; return 0; fi
  if [ -e "$STATE/prepare.begun" ]; then
    drop_unused
  else
    # 动手前就有同名的卷，来历不明，不接管也不删。
    for v in $(volumes); do ! docker volume inspect "$v" >/dev/null 2>&1 || die "数据卷 $v 已经存在，可能是以前的试用站留下的。"; done
    stamp >"$STATE/prepare.begun"
  fi
  run_release prepare
  set_done prepare
}

# ---- 5. 清点和装结构，做两轮 ----

# verified 第几次：有通过核对的回执就是装好了。
verified() {
  local f
  for f in receipts/trial-"$1"-*.json; do
    if [ -s "$f" ] && jq -e '(.Verified // .verified) == true' "$f" >/dev/null 2>&1; then set_done "install-$1"; return 0; fi
  done
  return 1
}

# turn 第几次：核对次序，第二轮要等第一轮装完。
turn() {
  match 第几次 "$1" '^[12]$'
  is_done prepare || die '数据库还没有准备好，先执行 trial.sh prepare。'
  [ "$1" = 1 ] || verified 1 || die '第一轮还没有装完。'
}

inventory() {
  begin; turn "$1"
  if verified "$1"; then say "第 $1 轮已经装好，不用再清点。"; return 0; fi
  dc run --rm --no-deps -T --entrypoint /app/permit ops inventory -retired hrm_retired </dev/null >"$STATE/inventory-$1.json"
  say "把两行横线之间的内容存成 inventory-$1.json，交给签发人。"
  say '-----'
  cat "$STATE/inventory-$1.json"
  say '-----'
}

install_step() {
  local permit=$2 receipt
  begin; turn "$1"
  if verified "$1"; then say "第 $1 轮已经装好，跳过。"; return 0; fi
  if [ "$permit" = - ]; then IFS= read -r permit || [ -n "$permit" ] || die '标准输入里没有许可。'; fi
  match 许可 "$permit" '^[A-Za-z0-9+/=]+[.][A-Za-z0-9+/=]+$'
  match 签发公钥 "$3" '^[A-Za-z0-9+/]{43}=$'
  # 失败也会占用回执文件名，所以每次都用新名字。
  receipt=trial-$1-$(stamp).json
  PLAT_PER_PERMIT=$permit PLAT_PER_VERIFY_KEY=$3 dc run --rm --no-deps -T -e PLAT_PER_PERMIT -e PLAT_PER_VERIFY_KEY \
    -e "PLAT_PER_RECEIPT=/receipts/$receipt" ops prepare </dev/null || { settle; verified "$1" || die '没有装成。先查许可有没有过期、是不是这一轮的。'; }
  verified "$1" || die "没有通过核对，看回执 receipts/${receipt}。"
  say "第 $1 轮已装好。"
}

# ---- 6. 开通虚构公司 ----

# day_start：中国时间今天零时。账套从这一刻起算，写晚了当天录不了规则。
day_start() { date -u -d "$(TZ=Asia/Shanghai date +%F) 00:00 +0800" +%FT%TZ; }

# make_request：申请只生成一次。重新执行时用同一份，不会开出第二家公司，过了零点接着办也用它。
make_request() {
  [ ! -s "$STATE/request.json" ] || return 0
  jq -n --arg user "$ADMIN" --arg key "trial-$(openssl rand -hex 6)" --arg from "$(day_start)" \
    --arg until "$(date -u -d '+300 days' +%FT%TZ)" '{customerKey: "trial-corp", name: "示例企业", kind: "SINGLE",
    timeZone: "Asia/Shanghai", bookCode: "main", bookName: "示例账套", username: $user, adminName: "示例管理员",
    personKey: "trial-admin", from: $from, until: $until, operator: "trial-operator", evidence: "trial-approval", requestKey: $key}' \
    >"$STATE/request.new"
  mv -- "$STATE/request.new" "$STATE/request.json"
}

company() {
  local seen
  begin
  verified 2 || die '数据库结构还没有装完。'
  make_request
  seen=$(dc run --rm --no-deps -T ops review <"$STATE/request.json")
  if [ $# = 0 ]; then
    say '请另一位同事核对下面的申请，同意后再用摘要执行一次：'
    cat "$STATE/request.json"
    say "核准摘要：$seen"
    return 0
  fi
  match 核准摘要 "$1" '^[A-Za-z0-9+/=_-]{16,128}$'
  PLAT_PROVISION_APPROVED_DIGEST=$1 PLAT_PASSWORD=$(cat "$SECRET/admin") dc run --rm --no-deps -T \
    -e PLAT_PROVISION_APPROVED_DIGEST -e PLAT_PASSWORD ops apply <"$STATE/request.json" >"$STATE/company.new" || die '没有开通成功，看上面的原因。'
  [ "$(jq -r .state "$STATE/company.new")" = ACTIVE ] || die '公司没有启用。'
  mv -- "$STATE/company.new" "$STATE/company.json"
  set_done company
  say "已开通：企业 $(jq .tenantId "$STATE/company.json")，账套 $(jq .initialBookId "$STATE/company.json")。登录名 $ADMIN。"
}

# ---- 7. 虚构资料和加密密钥 ----

# put_config 名称：把做好的一份资料交给容器里的运行账号。
put_config() { install -o 10001 -g 10001 -m 600 "$STATE/$1" "config/$1.new" && mv -- "config/$1.new" "config/$1"; }

# make_people：权限目录用随成品带来的示例改出来，已核实人员里放一位虚构的第二管理员。
make_people() {
  local tenant book user
  tenant=$(jq .tenantId "$STATE/company.json"); book=$(jq -r '.initialBookId | tostring' "$STATE/company.json")
  user=$(jq .adminUserId "$STATE/company.json")
  jq --argjson t "$tenant" --arg b "$book" --argjson u "$user" \
    'map(.tenantId = $t | .bookId = $b | .managers = [{userId: $u, personKey: "trial-admin"}])' trial-catalog.json >"$STATE/scope-catalog.json"
  jq -n --argjson t "$tenant" --arg b "$book" '[{tenantId: $t, bookId: $b, personKey: "trial-second", name: "示例第二位", evidenceRef: "trial-proof"}]' \
    >"$STATE/verified-people.json"
  jq -n --arg u "$ADMIN" --arg b "$book" '{operation: "init-key", username: $u, bookId: $b}' >"$STATE/init-key.json"
}

# blank_files：app.env 里登记了、暂时没有内容的业务资料先放空清单。已经有的不动。
blank_files() {
  local f
  awk -F= '/^PLAT_[A-Z_]+_FILE=\/etc\/hrm\// { sub(/.*\//, "", $2); print $2 }' app.env | while IFS= read -r f; do
    [ ! -e "config/$f" ] || continue
    printf '[]\n' >"$STATE/$f"
    put_config "$f"
  done
}

# make_keys：每种用途一把加密密钥，共用一把查重密钥。直接写进文件，不经过命令行。校验值先空着，由下一步补。
make_keys() {
  [ ! -s keys/personnel-keys.json ] || return 0
  python3 -I -c '
import base64, json, secrets, sys
new = lambda: base64.b64encode(secrets.token_bytes(32)).decode()
match, empty = new(), base64.b64encode(bytes(32)).decode()
# 每个用途一行，用途清单由脚本给。
rows = [{"Item": item, "Tenant": int(sys.argv[1]), "Version": 1, "SealKey": new(), "MatchKey": match, "SealCheck": empty, "MatchCheck": empty}
        for item in sys.argv[3].split()]
json.dump(rows, open(sys.argv[2], "w", encoding="utf-8"))' "$(jq .tenantId "$STATE/company.json")" "$SECRET/personnel-keys.new" "$KEY_ITEMS"
  install -o 10001 -g 10001 -m 600 "$SECRET/personnel-keys.new" keys/personnel-keys.new
  mv -- keys/personnel-keys.new keys/personnel-keys.json
  rm -f -- "$SECRET/personnel-keys.new"
}

material() {
  begin
  is_done company || die '还没有开通公司。'
  if is_done material; then say '资料和密钥已经放好，跳过。'; return 0; fi
  make_people; make_keys
  put_config scope-catalog.json; put_config verified-people.json; put_config init-key.json
  blank_files
  # 登记密钥校验值。口令从管道给，不进参数和环境变量。
  dc run --rm --no-deps -T -e PLAT_PER_CONFIG_FILE=/etc/hrm/init-key.json --entrypoint /app/server ops personnel-config \
    <"$SECRET/admin" >"$STATE/init-key.out" || die '密钥没有登记成功，看上面的原因。'
  # 上次登记完就断了的，这次会算在“没有变”里，两个数加起来才是总数。
  [ "$(jq '.initialized + .unchanged' "$STATE/init-key.out")" = "$(wc -w <<<"$KEY_ITEMS")" ] || die '登记的密钥数量不对。'
  rm -f -- config/init-key.json
  set_done material
  say '虚构资料已放好，加密密钥已登记。'
}

# ---- 8. 到期清除、启动、停用 ----

purge() {
  begin
  is_done material || die '还没有放资料。'
  APP_IMAGE=$(need APP_IMAGE); match APP_IMAGE "$APP_IMAGE" "$IMAGE_RE"
  # 记录建好了、开关还没打开就断了，接着打开。
  if ! purge_started; then ./purge.sh init; elif [ -z "$HRM_PURGE_DIR" ]; then ./purge.sh on; else ./purge.sh check; fi
}

up() {
  begin
  is_done material || die '还没有放资料。'
  seeded data-prepare || warn '业务资料还没有换成写全的一份，启动后设不了各角色的权限。应先执行 ./trial-seed/data.sh prepare。'
  run_release up
}

stop() {
  begin
  # 站点文件还在时，外面会看到网关的出错页。
  if [ -e "$(need GATEWAY_SITES_DIR)/hrm-trial.caddy" ]; then warn '网关里的试用站点还在，应先用 gateway.sh withdraw 撤下。'; fi
  dc stop
  say '试用站已停用，数据保留。'
}

start() {
  begin
  dc start
  wait_healthy app 180 && wait_healthy web 60 || die '没有启动成功。查看：docker compose --env-file compose.env ps'
  say '试用站已重新启动，所有人需要重新登录。'
}

# ---- 9. 安全取回口令 ----

# take_key 公钥：公钥是 DER 格式再做 base64，写成一行。核对后存成 pub.der。私钥不在服务器上。
take_key() {
  only_trial
  WORK=$(mktemp -d "$HRM_DIR/.work.XXXXXX")
  base64 -d <<<"$1" >"$WORK/pub.der" 2>/dev/null || die '公钥格式不对。'
  # 太短的密钥不安全，也装不下内容。
  openssl rsa -pubin -inform DER -in "$WORK/pub.der" -noout -text 2>/dev/null | grep -Eq 'Public-Key: \((3072|4096) bit\)' ||
    die '只接受 3072 或 4096 位的 RSA 公钥。'
}

# password 公钥：只输出密文。
password() {
  take_key "$1"
  printf '{"username":"%s","password":"%s"}' "$ADMIN" "$(cat "$SECRET/admin")" |
    openssl pkeyutl -encrypt -pubin -keyform DER -inkey "$WORK/pub.der" -pkeyopt rsa_padding_mode:oaep \
      -pkeyopt rsa_oaep_md:sha256 -pkeyopt rsa_mgf1_md:sha256 | base64 -w 0 >"$WORK/cipher" || die '加密没有成功。'
  say "密文：$(cat "$WORK/cipher")"
}

# accounts 公钥：账号清单比 RSA 一次能装的长，所以用随机密钥做 AES-256 加密，再用公钥加密这把随机密钥，合成一份 CMS。
accounts() {
  local list=$STATE/seed/accounts.txt
  take_key "$1"
  seeded data-seed && [ -s "$list" ] || die '虚构资料还没有放完，先执行 ./trial-seed/data.sh seed，直到退出码是 0。'
  # CMS 只认证书，所以给这把公钥现做一张一天有效的。签名用的临时密钥随临时目录删掉，解密用不到它。
  openssl genrsa -out "$WORK/once.pem" 2048 2>/dev/null
  openssl rsa -pubin -inform DER -in "$WORK/pub.der" -out "$WORK/pub.pem" 2>/dev/null
  openssl x509 -new -force_pubkey "$WORK/pub.pem" -key "$WORK/once.pem" -subj /CN=trial-accounts -days 1 -out "$WORK/pick.crt" 2>/dev/null &&
    openssl cms -encrypt -binary -aes-256-cbc -in "$list" -recip "$WORK/pick.crt" -keyopt rsa_padding_mode:oaep \
      -keyopt rsa_oaep_md:sha256 -keyopt rsa_mgf1_md:sha256 -outform DER -out "$WORK/accounts.cms" || die '加密没有成功。'
  say "共 $(($(wc -l <"$list") - 1)) 个账号。"
  say "密文：$(base64 -w 0 "$WORK/accounts.cms")"
}

need_cmd docker curl python3 jq openssl awk stat sha256sum tar base64
[ "$(id -u)" = 0 ] || die '要用 root 执行。'
cd "$HRM_DIR"
MODE=${1:-}; [ $# = 0 ] || shift
case "$MODE/$#" in
  check/0 | prepare/0 | material/0 | purge/0 | up/0 | stop/0 | start/0 | company/[01] | inventory/1 | password/1 | accounts/1 | fetch/2) "$MODE" "$@" ;;
  config/*) config "$@" ;;
  install/3) install_step "$@" ;;
  *) die '命令或参数不对，用法写在 trial.sh 开头。' ;;
esac
