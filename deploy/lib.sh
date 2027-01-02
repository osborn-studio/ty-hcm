#!/usr/bin/env bash
# lib.sh：各脚本共用的检查和工具。只被其他脚本引用，单独运行没有作用。
# 服务器要求 Linux、Docker Compose、python3、curl。正式站还要有 age。

set -Eeuo pipefail
umask 077

HRM_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
ENV_FILE=$HRM_DIR/compose.env
LOCK_DIR=$HRM_DIR/.lock
LOCK_MINE=0
WORK=''

# 镜像必须锁定内容：仓库@摘要，或本机导入后的镜像编号。
IMAGE_RE='^([a-z0-9][a-z0-9._/-]*(:[A-Za-z0-9._-]+)?@)?sha256:[0-9a-f]{64}$'
REVISION_RE='^[0-9a-f]{40}$'
NAME_RE='^[a-z][a-z0-9_.-]{1,60}$'
DB_NAME_RE='^[a-z][a-z0-9_]{1,40}$'
STAMP_RE='^[0-9]{8}T[0-9]{6}Z$'
# 到期清除记录在容器里的固定位置。
PURGE_IN=/data/purge

say() { printf '%s\n' "$*"; }
warn() { printf '注意：%s\n' "$*" >&2; }
die() { printf '停止：%s\n' "$*" >&2; exit 1; }
stamp() { date -u +%Y%m%dT%H%M%SZ; }

# 退出时只清理本次自己建的锁和临时目录。脚本定义了 before_exit 的，先执行它。
on_exit() {
  local rc=$?
  if declare -F before_exit >/dev/null; then before_exit || true; fi
  if [ -n "$WORK" ] && [ -d "$WORK" ]; then rm -rf -- "$WORK"; fi
  if [ "$LOCK_MINE" = 1 ]; then rm -f -- "$LOCK_DIR/owner"; rmdir -- "$LOCK_DIR" 2>/dev/null || true; fi
  exit "$rc"
}
trap on_exit EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

need_cmd() {
  local c
  for c in "$@"; do command -v "$c" >/dev/null 2>&1 || die "服务器缺少命令：$c"; done
}

# ---- 配置读取：按文本读取，从不把配置文件当脚本执行 ----

# env_get 名称 文件：同名出现多次视为错误，避免取到意料之外的值。
env_get() {
  awk -v k="$1" 'index($0, k "=") == 1 { n++; v = substr($0, length(k) + 2) } END { if (n != 1) exit 1; print v }' "$2"
}

# need 名称：从 compose.env 取必填项，占位符和空值都拒绝。
need() {
  local v
  v=$(env_get "$1" "$ENV_FILE") || die "compose.env 里 $1 缺失或重复。"
  case "$v" in
    '') die "compose.env 里 $1 是空的。" ;;
    *'<'* | *'>'* | *REPLACE_WITH* | *example.com*) die "compose.env 里 $1 还是占位符。" ;;
    *' '* | *'$'* | *'"'* | *"'"* | *'`'* | *'\'*) die "compose.env 里 $1 含有不允许的字符。" ;;
  esac
  printf '%s' "$v"
}

# match 名称 值 规则：格式不符就停，不猜测用户本意。
match() { [[ $2 =~ $3 ]] || die "$1 格式不对。"; }

# check_private 文件：必须是普通文件，且只有属主能读写。
check_private() {
  local mode
  [ -f "$1" ] && [ ! -L "$1" ] || die "缺少文件或它是链接：${1##*/}"
  mode=$(stat -c %a "$1") || die "读不到权限：${1##*/}"
  case "$mode" in 600 | 400) ;; *) die "${1##*/} 的权限是 $mode，应为 600。" ;; esac
}

# check_filled 文件：只报告没填的名称，不显示任何值。
check_filled() {
  local bad
  bad=$(awk -F= '/^[[:space:]]*(#|$)/ { next } { v = substr($0, length($1) + 2); if (v == "" || v ~ /[<>]|REPLACE_WITH|example\.com/) print $1 }' "$1")
  [ -z "$bad" ] || die "${1##*/} 里这些项还没填：$(printf '%s' "$bad" | tr '\n' ' ')"
}

# load_settings：读取名称类配置并核对格式。
load_settings() {
  check_private "$ENV_FILE"
  HRM_STAGE=$(need HRM_STAGE); match HRM_STAGE "$HRM_STAGE" '^(production|trial)$'
  HRM_PROJECT=$(need HRM_PROJECT); match HRM_PROJECT "$HRM_PROJECT" '^hrm-[a-z0-9-]{1,30}$'
  HRM_DB_NAME=$(need HRM_DB_NAME); match HRM_DB_NAME "$HRM_DB_NAME" "$DB_NAME_RE"
  HRM_DB_USER=$(need HRM_DB_USER); match HRM_DB_USER "$HRM_DB_USER" "$DB_NAME_RE"
  HRM_DB_VOLUME=$(need HRM_DB_VOLUME); match HRM_DB_VOLUME "$HRM_DB_VOLUME" "$NAME_RE"
  HRM_MATERIAL_VOLUME=$(need HRM_MATERIAL_VOLUME); match HRM_MATERIAL_VOLUME "$HRM_MATERIAL_VOLUME" "$NAME_RE"
  HRM_PURGE_VOLUME=$(need HRM_PURGE_VOLUME); match HRM_PURGE_VOLUME "$HRM_PURGE_VOLUME" "$NAME_RE"
  # 这一项允许空着，空着就是不做到期清除。
  HRM_PURGE_DIR=$(env_get HRM_PURGE_DIR "$ENV_FILE") || die 'compose.env 里 HRM_PURGE_DIR 缺失或重复。'
  case "$HRM_PURGE_DIR" in '' | "$PURGE_IN") ;; *) die "HRM_PURGE_DIR 只能空着或写 ${PURGE_IN}。" ;; esac
  check_stage_names
}

# check_stage_names：名称里必须带环境类别，防止试用站的命令指到正式站的数据。
check_stage_names() {
  local v
  for v in "$HRM_PROJECT" "$HRM_DB_NAME" "$HRM_DB_VOLUME" "$HRM_MATERIAL_VOLUME" "$HRM_PURGE_VOLUME"; do
    case "$v" in
      *"$HRM_STAGE"*) ;;
      *) die "名称 $v 里没有 ${HRM_STAGE}，为避免弄混试用站和正式站，已停止。" ;;
    esac
  done
}

# set_env 名称=值 ...：改写 compose.env。先写临时文件再改名，中断时原文件仍完整。
set_env() {
  local tmp=$ENV_FILE.new pair k
  cp -p -- "$ENV_FILE" "$tmp"
  for pair in "$@"; do
    k=${pair%%=*}
    grep -q "^$k=" "$tmp" || die "compose.env 里没有 $k 这一行。"
    awk -v k="$k" -v v="${pair#*=}" 'index($0, k "=") == 1 { print k "=" v; next } { print }' "$tmp" >"$tmp.2"
    mv -- "$tmp.2" "$tmp"
  done
  chmod 600 "$tmp"
  mv -- "$tmp" "$ENV_FILE"
}

# ---- 锁：同一站点同一时间只允许一个操作 ----

acquire_lock() {
  # 由 deploy.sh 等脚本调用备份时，沿用外层的锁。
  if [ "${HRM_LOCK_HELD:-0}" = 1 ]; then return 0; fi
  mkdir -- "$LOCK_DIR" 2>/dev/null ||
    die "另一个操作正在进行，或上次异常中断。查看 $LOCK_DIR/owner，确认没有操作在跑后由人删除该目录。"
  LOCK_MINE=1
  printf '%s %s\n' "$$" "$(stamp)" >"$LOCK_DIR/owner"
  export HRM_LOCK_HELD=1
}

# ---- Docker 和数据库 ----

dc() { docker compose --project-directory "$HRM_DIR" --env-file "$ENV_FILE" -f "$HRM_DIR/compose.yaml" "$@"; }

# db_psql 库名：SQL 从标准输入读，以容器内超级用户执行，不经过网络口令。
db_psql() { dc exec -T db psql -X -qAt -F '|' -v ON_ERROR_STOP=1 -U postgres -d "$1"; }

db_exists() { [ "$(db_psql postgres <<<"SELECT count(*) FROM pg_database WHERE datname = '$1';")" = 1 ]; }

# row_counts 库名：逐表精确行数，用于备份和恢复之间核对。
COUNT_SQL="SELECT format('SELECT %L, count(*) FROM %I.%I', schemaname || '.' || tablename, schemaname, tablename) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema') ORDER BY schemaname, tablename \\gexec"
row_counts() { db_psql "$1" <<<"$COUNT_SQL"; }

# file_refs：数据库登记的本机附件，含内部文件名、内容摘要和大小，不含人员信息。
REFS_SQL="SELECT file_guid, content_hash, size FROM files WHERE provider = 'LOCAL' AND deleted_at IS NULL AND coalesce(file_guid,'') <> '' ORDER BY file_guid;"

# material_run 卷名 读写方式 命令：用应用镜像开一次性容器读写附件卷，断网、非 root。
material_run() {
  local volume=$1 mode=$2 script=$3
  docker run --rm -i --label "hrm.project=$HRM_PROJECT" --network none --read-only --cap-drop ALL \
    --security-opt no-new-privileges --user 10001:10001 \
    -v "$volume:/data/material:$mode" --entrypoint /bin/sh "$APP_IMAGE" -ec "$script"
}

# material_hashes 卷名：输出“文件名|摘要”。
material_hashes() {
  material_run "$1" ro 'cd /data/material && find . -type f -exec sha256sum {} +' </dev/null |
    awk '{ h = $1; sub(/^[0-9a-f]+ [ *]\.\//, ""); print $0 "|" h }'
}

# unmatched_refs 摘要清单 引用清单：登记了但文件缺失或内容不符的数量。
unmatched_refs() {
  awk -F'|' -v list="$1" 'BEGIN { while ((getline l < list) > 0) { split(l, a, "|"); h[a[1]] = a[2] } } h[$1] != $2 { n++ } END { print n + 0 }' "$2"
}

# ---- 到期清除记录：单独一个卷，不进备份包，不跟着旧备份退回 ----

# purge_volume 读写方式 命令：在断网的一次性容器里读写记录卷。
purge_volume() {
  docker run --rm -i --label "hrm.project=$HRM_PROJECT" --network none --read-only --cap-drop ALL \
    --security-opt no-new-privileges --user 10001:10001 \
    -v "$HRM_PURGE_VOLUME:$PURGE_IN:$1" --entrypoint /bin/sh "$APP_IMAGE" -ec "cd $PURGE_IN && $2"
}

# purge_started：有记录文件就算启用过，与现在开没开无关。读不了卷时停下，不当作没启用。
purge_started() {
  local n
  n=$(purge_volume ro 'ls | grep -c "^tenant-[0-9]*[.]journal$" || true' </dev/null) || die '读不了清除记录卷。'
  match 清除记录数量 "$n" '^[0-9]+$'
  [ "$n" -gt 0 ]
}

# purge_pack 文件：打包记录。先放尾标再放正文，打包时刚好有新记录也能对得上。
purge_pack() { purge_volume ro 'tar -cf - tenant-*.head tenant-*.journal' </dev/null >"$1" && [ -s "$1" ]; }

# purge_unpack 文件：只在换回原来的库时用，把记录也换回换库前另存的那一份。
purge_unpack() { purge_volume rw 'tar -xf -' <"$1"; }

# purge_ops 命令 [-e 名称=值 ...]：执行一个清除维护命令。只连数据库，不启动服务。
purge_ops() {
  local name=$1
  shift
  dc run --rm --no-deps -T -e "PLAT_PER_PURGE_JOURNAL_DIR=$PURGE_IN" "$@" --entrypoint /app/server ops "$name" </dev/null
}

# wait_healthy 服务 秒数：健康返回 0，退出、反复重启或超时返回 1。
wait_healthy() {
  local id state left=$2
  while [ "$left" -gt 0 ]; do
    id=$(dc ps -a -q "$1") || return 1
    state=$(docker inspect --format '{{.State.Status}}:{{.RestartCount}}:{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$id" 2>/dev/null) || state=missing
    # 起不来的程序会被反复重启，重启满三次就不再等，尽快换回旧版。
    case "$state" in
      running:*:healthy) return 0 ;;
      exited:* | dead:* | *:[3-9]:* | *:[1-9][0-9]*:*) return 1 ;;
    esac
    sleep 3
    left=$((left - 3))
  done
  return 1
}

# ---- 网关地址：只读核对，从不修改网关网络 ----

# used_addresses 网络名：列出该网络上所有容器登记过的地址，停止的容器也算。
used_addresses() {
  docker ps -aq | while IFS= read -r id; do
    docker inspect --format "{{\$n := .Name}}{{\$p := index .Config.Labels \"com.docker.compose.project\"}}{{\$s := index .Config.Labels \"com.docker.compose.service\"}}{{range \$k, \$v := .NetworkSettings.Networks}}{{if eq \$k \"$1\"}}{{\$v.IPAddress}}|{{if \$v.IPAMConfig}}{{\$v.IPAMConfig.IPv4Address}}{{end}}|{{\$p}}|{{\$s}}|{{\$n}}{{println}}{{end}}{{end}}" "$id"
  done
}

# check_web_ip：地址为空、不在网段内、或被别的容器占用时拒绝启动。
check_web_ip() {
  local ip net subnets proxy holder
  ip=$(need GATEWAY_WEB_IP)
  net=$(need GATEWAY_NETWORK); match GATEWAY_NETWORK "$net" "$NAME_RE"
  proxy=$(need GATEWAY_PROXY_IP)
  [ "$ip" != "$proxy" ] || die 'GATEWAY_WEB_IP 不能与网关自己的地址相同。'
  subnets=$(docker network inspect --format '{{range .IPAM.Config}}{{.Subnet}} {{.Gateway}} {{end}}' "$net") || die "找不到网关网络 ${net}。"
  # 网段内、且不是网段首尾地址和网桥地址，才可以用。
  python3 -I -c '
import ipaddress, sys
ip = ipaddress.IPv4Address(sys.argv[1]); parts = sys.argv[2].split()
nets = [ipaddress.ip_network(p) for p in parts if "/" in p and ":" not in p]
ok = any(ip in n and ip not in (n.network_address, n.broadcast_address) for n in nets)
sys.exit(0 if ok and str(ip) not in parts else 1)' "$ip" "$subnets" 2>/dev/null || die 'GATEWAY_WEB_IP 不是该网络里可用的地址。'
  holder=$(used_addresses "$net" | awk -F'|' -v ip="$ip" -v p="$HRM_PROJECT" '($1 == ip || $2 == ip) && !($3 == p && $4 == "web") { print $5 }') || die '读不出网关网络上的地址占用情况。'
  [ -z "$holder" ] || die "GATEWAY_WEB_IP 已被其他容器登记：$(printf '%s' "$holder" | tr '\n' ' ')"
}

# check_proxy_ip：网关容器的地址是自动分的，重建后可能变。配置没跟着改，登录限速会把所有人当成同一个来源。
check_proxy_ip() {
  local box net want now
  box=$(need GATEWAY_CONTAINER); net=$(need GATEWAY_NETWORK); want=$(need GATEWAY_PROXY_IP)
  now=$(docker inspect --format "{{range \$k, \$v := .NetworkSettings.Networks}}{{if eq \$k \"$net\"}}{{\$v.IPAddress}}{{end}}{{end}}" "$box" 2>/dev/null) || die "找不到网关容器 ${box}。"
  [ -n "$now" ] || die "网关容器 ${box} 没有运行，或不在网络 ${net} 里。"
  [ "$now" = "$want" ] ||
    die "网关容器现在的地址是 ${now}，compose.env 里 GATEWAY_PROXY_IP 写的是 ${want}。网关可能重建过。改成现在的地址，再用同一版本执行一次 deploy.sh up。"
}

# check_front_net：本站内部网段必须是私有网段，不与已有网络重叠，网页容器地址在网段内。
check_front_net() {
  local subnet ip taken
  subnet=$(need FRONT_SUBNET); ip=$(need FRONT_WEB_IP)
  # 本站自己的网络在更新时已经存在，按编排标签排除。
  taken=$(docker network ls -q | while IFS= read -r id; do
    docker network inspect --format '{{index .Labels "com.docker.compose.project"}}|{{range .IPAM.Config}}{{.Subnet}} {{end}}' "$id"
  done | awk -F'|' -v p="$HRM_PROJECT" '$1 != p { print $2 }' | tr '\n' ' ') || die '读不出服务器上已有的网络。'
  python3 -I -c '
import ipaddress, sys
net = ipaddress.IPv4Network(sys.argv[1]); ip = ipaddress.IPv4Address(sys.argv[2])
used = [ipaddress.ip_network(s) for s in sys.argv[3].split() if ":" not in s]
# 网段最前面几个地址会被 Docker 自动分给网桥和后端，固定地址要避开。
low = net.network_address + 3
ok = net.is_private and net.num_addresses >= 8 and ip in net and ip > low and ip != net.broadcast_address
sys.exit(0 if ok and not any(net.overlaps(u) for u in used) else 1)' "$subnet" "$ip" "$taken" 2>/dev/null ||
    die 'FRONT_SUBNET 与已有网络重叠，或 FRONT_WEB_IP 不在网段内、太靠前。'
}

# ---- 容量和镜像 ----

# first_disk：首次准备要多少 GB 磁盘。试用站只有虚构数据，按镜像、数据库和两份备份约 2 GB 加 5 GB 余量。
# 正式站要放附件和多份备份，要求更高。
first_disk() { if [ "$HRM_STAGE" = trial ]; then echo 7; else echo 20; fi; }

# check_capacity 磁盘GB 内存MB：不足就停，不替用户清理服务器。
check_capacity() {
  local root disk mem
  root=$(docker info --format '{{.DockerRootDir}}')
  disk=$(df -Pk "$root" | awk 'NR == 2 { print int($4 / 1048576) }')
  [ "$disk" -ge "$1" ] || die "磁盘只剩 ${disk} GB，至少需要 $1 GB。不要自行清理别的镜像。"
  mem=$(awk '/^MemAvailable:/ { print int($2 / 1024) }' /proc/meminfo)
  [ "$mem" -ge "$2" ] || die "可用内存只有 ${mem} MB，至少需要 $2 MB。"
}

# use_release 版本 后端镜像 网页镜像：一次写全这一版要用的四项。
# 登录传输密钥写在网页镜像的标签里，换版和回滚时跟着镜像走，前后端不会对不上。
use_release() {
  local key
  key=$(image_label "$3" hrm.login-key) || die '读不出网页镜像的标签。'
  match 登录传输密钥 "$key" '^([A-Za-z0-9]{16}|[A-Za-z0-9]{24}|[A-Za-z0-9]{32})$'
  set_env "HRM_REVISION=$1" "APP_IMAGE=$2" "WEB_IMAGE=$3" "HRM_LOGIN_KEY=$key"
}

image_label() { docker image inspect --format "{{index .Config.Labels \"$2\"}}" "$1" 2>/dev/null; }

# check_image 镜像 用途 版本：核对来源标签和芯片架构，防止拿错镜像。
check_image() {
  local arch host
  match 镜像 "$1" "$IMAGE_RE"
  [ "$(image_label "$1" hrm.role)" = "$2" ] || die "镜像用途不是 $2，或镜像还没取到本机。"
  [ "$(image_label "$1" org.opencontainers.image.revision)" = "$3" ] || die "$2 镜像的代码版本与指定的不一致。"
  arch=$(docker image inspect --format '{{.Architecture}}' "$1")
  host=$(docker version --format '{{.Server.Arch}}')
  [ "$arch" = "$host" ] || die "镜像架构是 ${arch}，服务器是 ${host}。"
}

# check_no_ports：展开后的编排里不允许出现宿主机端口。
check_no_ports() {
  dc config --quiet || die 'compose.yaml 或配置没有通过检查。'
  if dc --profile ops config | grep -Eq '^[[:space:]]+(published:|network_mode: "?host)'; then
    die '编排里出现了宿主机端口，已停止。'
  fi
}
