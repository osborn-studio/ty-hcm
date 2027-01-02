#!/bin/bash
# 飞书登录本机联调：真实后端、真实页面、真实 PostgreSQL，只有飞书是模拟的。
# 用法 run.sh                 从头准备，跑完全部用例，最后清理干净
#      run.sh up|down         只准备并留着环境，或只清理
#      run.sh test [参数]     环境已经准备好时再跑用例，参数交给 Playwright
#      run.sh server|web      只重新编译后端，或只重新构建并启动页面
# 运行前先设好这些变量：
#   FEISHU_TEST_HOME   本机测试数据库实例的目录
#   FEISHU_LIVE_ROOT   本次产物的目录，跑完会整个删除
#   PER_CACHE_ROOT     本项目专用的下载缓存目录
#   PER_NODE_BIN       Node 22 的 bin 目录，Homebrew 的能用时可以不设
#   FEISHU_LIVE_SPECS  只跑哪几组，例如 e2e/feishu-mobile，可以不设
set -eo pipefail
here=$(cd "$(dirname "$0")" && pwd -P)
frontend=$(cd "$here/../.." && pwd -P)
backend=$(cd "$frontend/../../../backend" && pwd -P)
tree=$(cd "$backend/../.." && pwd -P)

# 本机测试数据库实例的目录，里面有编译脚本 gotest.sh 和管理口令文件。只在实例里新建自己的库。
home=${FEISHU_TEST_HOME:?请先设置 FEISHU_TEST_HOME，指向本机测试数据库实例的目录}
instance=${FEISHU_TEST_DB:-127.0.0.1:55631}
# 本次的口令、材料、日志和构建产物都放在这里，清理时整个删除。
root=${FEISHU_LIVE_ROOT:?请先设置 FEISHU_LIVE_ROOT，指向外置盘上还不存在的目录}
owner=local.ty-hcm.feishu-live

# 三个端口都只听本机，可以另外指定。
export FEISHU_WEB_PORT=${FEISHU_WEB_PORT:-57941} FEISHU_API_PORT=${FEISHU_API_PORT:-57942}
export FEISHU_MOCK_PORT=${FEISHU_MOCK_PORT:-57943}
# 造数库用完就删；底库装好虚构企业；每条用例从底库复制一份自己的。
seed=hrm_feishu_seed base=hrm_feishu_base live=hrm_feishu_live app=hrm_feishu_app
# 预览脚本要求写明预览目录。这里不用预览，填本次产物的目录即可。
export PER_MANUAL_ROOT=$root NO_COLOR=1
# shellcheck source=/dev/null
source "$here/../personnel/manual/preview-env.sh"
export TZ=UTC
umask 077

# 以测试实例的管理账号执行标准输入里的语句，口令不进参数。
admin() {
  PGPASSWORD=$(cat "$home/db-password") psql -X -q -v ON_ERROR_STOP=1 \
    -h "${instance%:*}" -p "${instance#*:}" -U per_test -d "${1:-postgres}"
}

# 外置盘没挂上、上次没清理、空间不足或端口被占用时不开始。
preflight() {
  local free port
  [[ -d $home && -f $home/db-password ]] || { echo '找不到本机测试数据库实例' >&2; return 1; }
  [[ ! -e $root ]] || { echo '已有一套环境，可能还在用。不用了请先运行 run.sh down' >&2; return 1; }
  mkdir -p "$(dirname "$root")"
  free=$(df -g "$(dirname "$root")" | awk 'NR==2{print $4}')
  [[ $free -ge 20 ]] || { echo "外置盘只剩 ${free}GB，少于 20GB，没有开始" >&2; return 1; }
  for port in "$FEISHU_WEB_PORT" "$FEISHU_API_PORT" "$FEISHU_MOCK_PORT"; do
    if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null; then
      echo "端口 $port 已被占用，没有开始" >&2
      return 1
    fi
  done
}

# 只有带标记的目录才是自己的。
owned() { [[ -f $root/.owner && "$(cat "$root/.owner")" == "$owner" ]]; }

# 随机口令和密钥只写进权限 600 的文件。
prepareRoot() {
  mkdir -p "$root"/{tmp,upload,log,bin}
  echo "$owner" >"$root/.owner"
  openssl rand -hex 20 >"$root/password"
  openssl rand -hex 20 >"$root/app-password"
  openssl rand -hex 24 >"$root/feishu-secret"
  openssl rand -hex 8 >"$root/transport"
}

# 编译造数程序和联调用的后端，正式代码不变，替换只在映射里。
compile() {
  node "$here/overlay.mjs" "$backend" "$root" "$FEISHU_MOCK_PORT" "$seed"
  "$home/gotest.sh" "$tree" build -overlay="$root/server-overlay.json" \
    -o "$root/bin/server" ./app/admin/service/cmd/server
  [[ ${1:-} != server ]] || return 0
  "$home/gotest.sh" "$tree" test -vet=off -overlay="$root/seed-overlay.json" \
    -c -o "$root/bin/seed" ./app/admin/service/internal/server
}

# 造数沿用人事页面夹具的开关，与本机预览相同。失败时只显示源码位置，不显示表单内容。
plant() (
  echo "CREATE DATABASE $seed TEMPLATE template0 ENCODING 'UTF8'" | admin
  export PER_RUN="$root" PER_PASSWORD FEISHU_SEED_DB=$seed TMPDIR="$root/tmp"
  PER_PASSWORD=$(cat "$root/password")
  export PER_LIFECYCLE=1 PER_INTAKE_FIXTURE=1 PER_EXIT=1 PER_REPAIR=1
  export PGHOST=${instance%:*} PGPORT=${instance#*:} PGUSER=per_test PGPASSWORD
  PGPASSWORD=$(cat "$home/db-password")
  export PLAT_TEST_DSN="postgres://$PGUSER:$PGPASSWORD@$instance/$seed?sslmode=disable"
  # 夹具按相对路径读取安装语句，要在测试包目录里运行。
  cd "$backend/app/admin/service/internal/server"
  if ! nice -n 10 "$root/bin/seed" -test.run '^TestFeishuSeed$' -test.timeout=20m >"$root/log/seed.log" 2>&1; then
    grep -Eo '[A-Za-z0-9_]+\.go:[0-9]+|期望 [0-9]+ 实际 [0-9]+ 错误码 [A-Z_]+' "$root/log/seed.log" | tail -12 >&2
    return 1
  fi
)

# 与部署相同：后端账号没有超级权限，只拥有自己的库。
restoreBase() {
  { echo "CREATE ROLE $app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD '$(cat "$root/app-password")';"
    echo "CREATE DATABASE $base OWNER $app TEMPLATE template0 ENCODING 'UTF8';"; } | admin
  PGPASSWORD=$(cat "$root/app-password") pg_restore -w --exit-on-error --single-transaction --no-owner --no-acl \
    -h "${instance%:*}" -p "${instance#*:}" -U "$app" -d "$base" "$root/seed.dump"
  echo "SELECT nspname FROM pg_namespace WHERE nspname ~ '^plat_[a-z0-9]+\$'" | admin "$base" | grep -Eo 'plat_[a-z0-9]+' >"$root/schema"
  echo "DROP DATABASE $seed" | admin
  rm "$root/seed.dump"
}

# 页面按部署时的变量构建。飞书脚本是虚构地址，由浏览器拦截提供。
buildWeb() (
  # 先构建内部依赖包，少了会找不到样式入口。产物在各包的 dist 里，不进仓库。
  cd "$frontend"
  nice -n 10 pnpm -F '@vben/web-antd^...' run build >"$root/log/web-deps.log" 2>&1 ||
    { tail -20 "$root/log/web-deps.log" >&2; return 1; }
  cd "$frontend/apps/admin"
  VITE_AES_KEY=$(cat "$root/transport")
  export VITE_AES_KEY VITE_GLOB_API_URL=/ VITE_FEISHU_SDK_URL=https://sdk.example.test/h5-js-sdk-1.0.0.js
  # 与部署一样经 pnpm 启动，直接运行 vite.js 会找不到样式插件。
  PLAT_PREVIEW_DIR="$root/web" nice -n 10 pnpm exec vite build >"$root/log/web-build.log" 2>&1 ||
    { tail -20 "$root/log/web-build.log" >&2; return 1; }
)

# 页面服务把接口转给后端，与部署时同源。
startWeb() {
  (cd "$frontend/apps/admin" && PLAT_DIRECTORY_PORT=$FEISHU_API_PORT PLAT_PREVIEW_DIR="$root/web" \
    exec node ../../node_modules/vite/bin/vite.js preview --host 127.0.0.1 --port "$FEISHU_WEB_PORT" --strictPort) \
    >"$root/log/web.log" 2>&1 &
  echo $! >"$root/web.pid"
  for ((i=0;i<60;i++)); do
    curl --noproxy '*' -fsS -o /dev/null "http://127.0.0.1:$FEISHU_WEB_PORT/" 2>/dev/null && return
    sleep .5
  done
  echo '页面服务没有启动' >&2
  return 1
}

# 依次准备，每一步报告用时。
up() {
  prepareRoot
  local step
  for step in compile plant restoreBase buildWeb startWeb; do
    SECONDS=0
    "$step"
    echo "$step 完成，用时 ${SECONDS} 秒"
  done
}

# 后端和模拟飞书由用例自己启停，这里只给出位置。不指定时登录和手机两组都跑。
runTests() {
  local specs
  owned || { echo '环境没有准备好，请先运行 run.sh up' >&2; return 1; }
  read -ra specs <<<"${FEISHU_LIVE_SPECS:-e2e/feishu-live e2e/feishu-mobile}"
  cd "$frontend"
  FEISHU_LIVE_ROOT="$root" FEISHU_TEST_HOME="$home" FEISHU_TEST_DB="$instance" \
    PER_PREVIEW_ROOT="$root" PER_PREVIEW_ORIGIN="http://127.0.0.1:$FEISHU_WEB_PORT" \
    pnpm exec playwright test "${specs[@]}" --workers=1 --trace=off \
    --output="$root/results" --reporter=list "$@"
}

# 只停自己启动的进程，只删自己建的库和账号。
down() {
  local name
  if owned; then
    for name in web server; do
      [[ -f $root/$name.pid ]] && kill "$(cat "$root/$name.pid")" 2>/dev/null || true
    done
  fi
  # 库先断开再删，账号最后删。
  for name in $live $seed $base; do echo "DROP DATABASE IF EXISTS $name WITH (FORCE)" | admin 2>/dev/null; done
  echo "DROP ROLE IF EXISTS $app" | admin 2>/dev/null
  ! owned || rm -rf -- "$root"
  echo '服务已停止，库、账号、口令和构建产物已删除'
}

# 不带参数时跑完整流程，无论成败都清理。检查没过时还没有建任何东西，不能去清理别人正在用的环境。
case "${1:-all}" in
  all) preflight; trap down EXIT; trap 'exit 130' INT TERM HUP; up; runTests ;;
  up) preflight; up ;;
  test) shift; runTests "$@" ;;
  server) compile server ;;
  web) buildWeb; startWeb ;;
  down) down ;;
  *) echo '用法 run.sh [up|down|test|server|web]' >&2; exit 2 ;;
esac
