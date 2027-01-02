#!/bin/bash
# 本机常驻环境。只允许这三个端口和当前用户家目录下的专属目录。
set -eo pipefail
export PATH="$HOME/node22/bin:$PATH"
export PER_DB_PORT=55620 PER_API_PORT=7820 PER_WEB_PORT=5700
source "$(dirname "$0")/run.sh"
root="${PER_MANUAL_ROOT:-$HOME/.ty-hcm-per-747285}"
label=local.ty-hcm.per-747285
domain="gui/$(id -u)"
# 指定 PER_MANUAL_ROOT 就是本机预览，全程前台运行，不使用 launchd。
preview() {
  [[ -n ${PER_MANUAL_ROOT:-} ]]
}

# 预览目录只接受外置盘上固定名称的真实路径，并给数据库套接字留出长度。
if preview; then
  parent=$(cd "$(dirname "$root")" && pwd -P)
  if [[ ! "$root" =~ ^/Volumes/[A-Za-z0-9_./-]+/ty-hcm-preview$ ||
    "$parent/ty-hcm-preview" != "$root" || ${#root} -gt 85 ]]; then
    echo '预览目录无效，未启动' >&2
    exit 2
  fi
fi
export PER_RUN="$root" PER_ORIGIN="http://127.0.0.1:$PER_WEB_PORT"
export PGHOST=127.0.0.1 PGUSER=per_browser TMPDIR="$root/tmp"
# 固定人工样本，不沿用调用终端的独立试走开关。
unset PER_MOVE_MATRIX PER_BRANCH_FIXTURE PER_EXIT_DELAY
export PER_LIFECYCLE=1 PER_INTAKE_FIXTURE=1 PER_EXIT=1
unset PGDATABASE PGSERVICE PGOPTIONS PGPASSWORD PLAT_DSN PLAT_TEST_DSN PER_PASSWORD

# 拒绝链接、外来目录或残留的非本环境数据。
owned() {
  [[ "$HOME" == "/Users/$(id -un)" && -d "$root" && ! -L "$root" && -O "$root" &&
    ! -L "$root/.owner" && -f "$root/.owner" && "$(cat "$root/.owner")" == "$label" &&
    ! -L "$root/db" && ! -L "$root/tmp" ]]
}

# 不向占用端口发送任何停止信号。
freePorts() {
  local port
  for port in "$PGPORT" "$PLAT_DIRECTORY_PORT" "$PER_WEB_PORT"; do
    if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null; then
      echo "端口 $port 已占用，未启动" >&2
      return 1
    fi
  done
}

# 只有首次创建成功后才能写入凭据。
initRoot() {
  mkdir -m 700 "$root"
  echo "$label" >"$root/.owner"
  mkdir "$root/tmp" "$root/upload"
  openssl rand -hex 20 >"$root/password"
  openssl rand -hex 20 >"$root/db-password"
  openssl rand -hex 8 >"$root/transport"
  chmod 600 "$root"/{password,db-password,transport}
  printf 0 >"$root/days"
}

# 复用原隔离模式。只在全新数据库里恢复一次，保留随机模式名与约束。
restoreSeed() {
  local schema
  createdb plat_dev
  pg_restore -w --exit-on-error --single-transaction --no-owner --no-acl -d plat_dev "$root/seed.dump"
  schema=$(psql -XAtw -d plat_dev -c "SELECT nspname FROM pg_namespace WHERE nspname ~ '^plat_[a-z0-9]+$'")
  [[ "$schema" =~ ^plat_[a-z0-9]+$ ]]
  psql -Xw -v ON_ERROR_STOP=1 -v schema="$schema" -d plat_dev <<< 'ALTER DATABASE plat_dev SET search_path TO :"schema", public'
  mv "$TMPDIR"/{hire,opening}.xlsx "$root/upload/"
  rm "$root/seed.dump" "$root/server"
  touch "$root/initialized"
}

# 口令只从私有文件读取。测试结束后由普通 Go 服务接手持久库。
seed() (
  PGPASSWORD=$(cat "$root/db-password")
  export PGPASSWORD
  database
  trap 'pg_ctl -D "$root/db" -m fast -w stop >/dev/null' EXIT
  # 前台造数时按 Ctrl-C 或关窗口，也先停库再退出。
  if preview; then trap 'exit 130' INT TERM HUP; fi
  PER_PASSWORD=$(cat "$root/password")
  export PER_PASSWORD
  export PLAT_TEST_DSN="postgres://$PGUSER:$PGPASSWORD@$PGHOST:$PGPORT/plat_test?sslmode=disable"
  # 失败只显示源码位置，不向终端回显表单或凭据。
  if ! "$root/server" -test.run '^TestManualSeed$' -test.timeout=0 >"$root/seed.log" 2>&1; then
    grep -Eo '[A-Za-z0-9_]+\.go:[0-9]+' "$root/seed.log" | tail -10 >&2 || true
    echo '合成数据初始化失败' >&2
    exit 1
  fi
  unset PER_PASSWORD PLAT_TEST_DSN
  restoreSeed
  rm "$root/seed.log"
)

# 新工作树使用本机离线缓存，不改锁文件，也不运行提交钩子安装脚本。
prepareWeb() (
  cd "$frontend"
  if [[ ! -f node_modules/vite/bin/vite.js ]]; then
    # 预览的依赖安装是单独一步，启动时不联网补装。
    if preview; then
      echo '还没有安装前端依赖，请先做手册里的安装步骤' >&2
      exit 1
    fi
    pnpm install --offline --frozen-lockfile --ignore-scripts
  fi
  if [[ ! -f internal/vite-config/dist/index.mjs ]]; then
    pnpm --filter './internal/**' --filter './packages/@core/base/shared' -r run stub --if-present
  fi
)

# 每次启动以当前工作树编译正式服务，测试二进制只在首次造数时执行。
build() {
  available
  prepareWeb
  if [[ ! -f "$root/initialized" ]]; then
    echo '首次造数需几分钟，请等待显示运行中后再关闭终端。'
    compile manual
    seed
  else
    node "$folder/manual/overlay.mjs" "$backend" "$root"
  fi
  (cd "$backend" && go build -mod=readonly -p 3 -overlay="$root/overlay.json" -o "$root/admin" ./app/admin/service/cmd/server)
}

# 只在后台服务进程装入数据库连接与人事材料目录。
api() {
  export PLAT_WORKSPACE=1 PLAT_BOOKS=1 PLAT_DIRECTORY_ONLY=0 PLAT_PER_LEGACY_DISABLED=1
  export PLAT_SCOPE_CATALOG_FILE="$root/PLAT_SCOPE_CATALOG_FILE"
  export PLAT_PER_KEYS_FILE="$root/PLAT_PER_KEYS_FILE"
  # 已核实人员名单只在需要增设系统管理员时才有，没有这份文件时不影响其他功能。
  if [[ -f "$root/PLAT_VERIFIED_PEOPLE_FILE" ]]; then
    export PLAT_VERIFIED_PEOPLE_FILE="$root/PLAT_VERIFIED_PEOPLE_FILE"
  fi
  export PLAT_PER_MATERIAL_DIR="$root/PLAT_PER_MATERIAL_DIR"
  export PLAT_PER_SOURCE_DIR="$root/PLAT_PER_SOURCE_DIR"
  export PLAT_DSN="postgres://$PGUSER:$(cat "$root/db-password")@$PGHOST:$PGPORT/plat_dev?sslmode=disable"
  export VITE_AES_KEY
  exec "$root/admin"
}

# 启停只控制本服务刚创建的两个子进程与专属数据目录。
shutdown() {
  set +e
  # 清理期间不理会重复的 Ctrl-C，避免留下数据库。
  if preview; then
    trap '' INT TERM HUP
    echo '正在停止，请稍等'
  fi
  rm -f "$root/ready"
  local child
  for child in "${web_pid:-}" "${api_pid:-}"; do
    if [[ -n "$child" ]]; then
      kill "$child" 2>/dev/null
      # 前台最多等 20 秒，仍不退出才强制结束，保证接着能停库。
      if preview; then
        for ((i=0;i<40;i++)); do
          kill -0 "$child" 2>/dev/null || break
          sleep .5
        done
        kill -9 "$child" 2>/dev/null
      fi
      wait "$child"
    fi
  done
  if [[ -f "$root/db/postmaster.pid" ]]; then
    pg_ctl -D "$root/db" -m fast -w stop >/dev/null
  fi
  # 只有数据库确实停了才报告已停止。
  if preview; then
    rm -f "$root/pid"
    if [[ -e "$root/db/postmaster.pid" ]]; then
      echo '数据库尚未停止，请按手册处理'
    else
      echo '预览已停止'
    fi
  fi
}

# 确认后台实际监听的是本进程，避免把其他服务误判成启动成功。
listens() {
  lsof -nP -a -p "$1" -iTCP:"$2" -sTCP:LISTEN | grep -Fq "127.0.0.1:$2 "
}

# launchd 与发起命令的终端分离。异常退出会清理同组子进程后再重新拉起。
supervise() {
  owned && [[ -f "$root/initialized" ]] || exit 1
  [[ ! -e "$root/stop" ]] || exit 0
  freePorts
  trap shutdown EXIT
  trap 'exit 0' TERM INT
  # 关掉预览窗口等同按 Ctrl-C。
  if preview; then trap 'exit 0' HUP; fi
  startPostgres
  VITE_AES_KEY=$(cat "$root/transport")
  api >"$root/api.log" 2>&1 &
  api_pid=$!
  vite
  for ((i=0;i<120;i++)); do
    kill -0 "$api_pid" "$web_pid"
    if listens "$api_pid" "$PLAT_DIRECTORY_PORT" && listens "$web_pid" "$PER_WEB_PORT"; then
      touch "$root/ready"
      break
    fi
    sleep .5
  done
  [[ -f "$root/ready" ]] || return 1
  if preview; then
    status || true
    echo '看完按 Ctrl-C 停止，关掉这个窗口也会停止。'
  fi
  while [[ ! -e "$root/stop" ]]; do
    kill -0 "$api_pid" "$web_pid"
    [[ -f "$root/db/postmaster.pid" ]] || return 1
    sleep 1
  done
}

# 配置文件仅包含工作树和日志路径，不存口令。登录会话结束后不会自动注册。
register() {
  python3 - "$root" "$label" "$folder/manual.sh" <<'PY'
# 由系统读取标准属性表，路径无需手工转义。
import plistlib, sys
root, label, script = sys.argv[1:]
with open(root + '/agent.plist', 'wb') as out:
    plistlib.dump(dict(Label=label, ProgramArguments=['/bin/bash',script,'_serve'],
        WorkingDirectory=root, RunAtLoad=True, KeepAlive=dict(SuccessfulExit=False),
        Nice=15, ExitTimeOut=60, StandardOutPath=root+'/service.log',
        StandardErrorPath=root+'/service.log'),out)
PY
  launchctl bootstrap "$domain" "$root/agent.plist"
}

# 以 launchd 的固定名称核对归属，不按端口或进程名批量停止。
loaded() {
  # 预览没有后台任务，以本目录记录的脚本进程为准。
  if preview; then
    [[ -f "$root/pid" ]] && ps -p "$(cat "$root/pid")" -o command= 2>/dev/null | grep -Fq manual.sh
    return
  fi
  launchctl print "$domain/$label" >/dev/null 2>&1
}

# 每次尝试连接前先检查固定端口，不向外部地址发请求。
status() {
  if ! loaded; then echo '人工环境已停止'; return 1; fi
  if ! owned || [[ ! -f "$root/ready" ]]; then
    echo '人工环境启动中或尚未就绪'
    return 1
  fi
  pg_ctl -D "$root/db" status >/dev/null || return 1
  curl --noproxy '*' -fsS --max-time 4 "$PER_ORIGIN/" >/dev/null || return 1
  local http
  http=$(curl --noproxy '*' -sS --max-time 4 -o /dev/null -w '%{http_code}' "$PER_ORIGIN/admin/v1/me")
  [[ "$http" == 401 ]] || { echo "后端未就绪 ($http)"; return 1; }
  echo "运行中 $PER_ORIGIN · 后端 7820 · 数据库 55620 · 业务日 $(TZ=Asia/Shanghai date -v+$(cat "$root/days")d +%F)"
  echo "密码文件 $root/password"
}

# 已有数据绝不重新造数，异常中断的首次初始化要求明确重置。
startManual() {
  if loaded; then status; return; fi
  freePorts
  if [[ -e "$root" || -L "$root" ]]; then
    owned || { echo '不是人工环境目录'; return 1; }
    [[ -f "$root/initialized" ]] || { echo '上次未完成初始化，请核对后 reset'; return 1; }
  else
    initRoot
  fi
  # 先登记进程，防止另一个窗口重复启动或在启动中清空。
  if preview; then echo $$ >"$root/pid"; fi
  build
  rm -f "$root/stop" "$root/ready"
  # 预览占用当前窗口直到停止。
  if preview; then
    supervise
    return
  fi
  touch "$root/service.log"
  chmod 600 "$root/service.log"
  register
  for ((i=0;i<180;i++)); do
    if [[ -f "$root/ready" ]] && status; then return; fi
    sleep .5
  done
  echo "启动未完成，请看 $root/service.log"
  stopManual
  return 1
}

# 等待后台清理完毕，若库仍有进程则保留数据并拒绝删除。
stopManual() {
  if loaded; then
    owned || return 1
    touch "$root/stop"
    for ((i=0;i<90;i++)); do
      [[ -e "$root/ready" || -e "$root/db/postmaster.pid" ]] || break
      sleep .5
    done
    # 预览由启动窗口自行收尾，这里只等它结束。
    if preview; then
      for ((i=0;i<90;i++)); do
        loaded || break
        sleep .5
      done
      if loaded; then
        echo '还在启动或停止中，请到启动窗口按 Ctrl-C'
        return 1
      fi
    else
      launchctl bootout "$domain/$label"
    fi
  fi
  [[ ! -e "$root/db/postmaster.pid" ]] || { echo '数据库尚未停止'; return 1; }
  echo '人工环境已停止'
}

# 只删除有本环境标识的固定目录；停机失败、路径异常时拒绝重置。
resetManual() {
  owned || { echo '未找到本用户的人工环境，拒绝清空'; return 1; }
  stopManual
  owned && ! loaded || return 1
  rm -rf -- "$root"
  startManual
}

# 原子替换天数，只有这一套服务读取，不修改 Mac 时钟。
advance() {
  status >/dev/null || { echo '请先启动人工环境'; return 1; }
  local days
  days=$(cat "$root/days")
  [[ "$days" =~ ^[0-9]{1,5}$ && "$days" -lt 99999 ]] || return 1
  printf '%d' "$((days+1))" >"$root/days.new"
  mv "$root/days.new" "$root/days"
  status
}

case "${1:-}" in
  start) startManual ;;
  stop) stopManual ;;
  status) status ;;
  reset) resetManual ;;
  next-day) advance ;;
  _serve) supervise ;;
  *) echo '用法 manual.sh start|stop|status|next-day|reset' >&2; exit 2 ;;
esac
