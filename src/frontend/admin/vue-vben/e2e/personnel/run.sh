#!/bin/bash
# 卡 0018。默认跑一次全套，--interactive 可在同一实例逐条复查，输入 quit 收尾。
set -eo pipefail
# 未指定 PER_ENV_FILE 时沿用原开发机设置。
source "${PER_ENV_FILE:-$HOME/lina/.ty-hcm-dev/env.sh}"
set -u
umask 077
export TZ=UTC
frontend=$(cd "$(dirname "$0")/../.." && pwd)
backend=$(cd "$frontend/../../../backend" && pwd)
folder="$frontend/e2e/personnel"
# 不同工作树可用 PER_DB_PORT、PER_API_PORT、PER_WEB_PORT 分配独立三端口。
export PGPORT=${PER_DB_PORT:-55610} PLAT_DIRECTORY_PORT=${PER_API_PORT:-7810}
export PER_WEB_PORT=${PER_WEB_PORT:-5690}
for port in "$PGPORT" "$PLAT_DIRECTORY_PORT" "$PER_WEB_PORT"; do
  if [[ ! "$port" =~ ^[1-9][0-9]{3,4}$ || "$port" -gt 65535 ]]; then
    echo '验收端口无效' >&2
    exit 2
  fi
done
if [[ "$PGPORT" == "$PLAT_DIRECTORY_PORT" || "$PGPORT" == "$PER_WEB_PORT" || "$PER_WEB_PORT" == "$PLAT_DIRECTORY_PORT" ]]; then
  echo '验收端口不可重复' >&2
  exit 2
fi
# 只跟踪本脚本启动的进程和专用数据目录。
cleanup() {
  set +e
  if [[ -n ${web_pid:-} ]]; then
    kill "$web_pid" 2>/dev/null
    wait "$web_pid"
  fi
  if [[ -n ${api_pid:-} ]]; then
    touch "$root/stop"
    for ((i=0;i<80;i++)); do
      kill -0 "$api_pid" 2>/dev/null || break
      sleep .1
    done
    kill "$api_pid" 2>/dev/null
    wait "$api_pid"
  fi
  if [[ -f "$root/db/postmaster.pid" ]]; then
    pg_ctl -D "$root/db" -m fast -w stop >/dev/null || return
  fi
  # 仅保留主动遮挡后的截图和不带表单值的步骤记录。
  rm -rf "$root/db" "$TMPDIR" "$root/server" "$root/results" "$root/"*.log \
    "$root"/{activate,active,advanced,applicant,next-day,overlay.json,round.in,round.tmp,round.done,stop,vite}
}

# 并行测速时不启动新的编译和测试。
available() {
  if [[ -e /tmp/p227/speedtest.running ]]; then
    echo '测速进行中，暂缓启动' >&2
    return 1
  fi
}

# 仅此编译使用临时映射，仓库后端没有新增文件。
compile() {
  local path=app/admin/service/internal/server
  # 分组夹具按文件名隔离，默认环境只启用公共样本。
  node - "$backend/$path" "$folder" "${1:-browser}" >"$root/overlay.json" <<'JS'
const fs = require('node:fs');
const [target, source, mode] = process.argv.slice(2);
const Replace = {};
for (const name of fs.readdirSync(source).filter((file) => file.endsWith('_test.go'))) {
  Replace[`${target}/browser_0018_${name}`] = `${source}/${name}`;
}
// 登录模块按自己的时刻判断工作是否截止，推进业务日后要能跟上。
Replace[require('node:path').join(target, '../identity/browser_0018_clock.go')] = `${source}/login_clock.go`;
// 仅临时识别库为页面重试装配与后台相同的本机引擎，不修改后端目录和人工环境。
if (mode === 'browser' && process.env.PER_OCR_E2E === '1') {
  const file = target + '/books_test.go';
  const copy = process.env.TMPDIR + '/books_test.go';
  const marker = 'm := service.Management{';
  const parts = fs.readFileSync(file, 'utf8').split(marker);
  if (parts.length !== 2) throw new Error('请核对本机识别测试装配');
  const ready = parts[1].split('}')[0].includes('Recognition:');
  if (!ready) {
    fs.writeFileSync(copy, parts.join(marker + 'Recognition: service.InstalledRecognition(), '), {flag:'wx'});
    Replace[file] = copy;
  }
}
process.stdout.write(JSON.stringify({ Replace }));
JS
  # 人工环境在同一份映射上补充持久化和时钟，仅在显式调用时生效。
  if [[ ${1:-} == manual ]]; then
    node "$folder/manual/overlay.mjs" "$backend" "$root"
  fi
  (cd "$backend" && nice -n 15 go test -mod=readonly -p 3 -vet=off \
    -overlay="$root/overlay.json" -c -o "$root/server" "./$path")
}

# 数据库和 Unix 套接字均为独占。口令不作为命令参数传递。
database() {
  initdb -D "$root/db" --encoding=UTF8 --locale=C -U "$PGUSER" \
    --auth=scram-sha-256 --pwfile=<(printf '%s\n' "$PGPASSWORD") >/dev/null
  startPostgres
  createdb plat_test
}

# 首次初始化和原库重启使用相同的监听限制。
startPostgres() {
  pg_ctl -D "$root/db" -l "$root/db.log" -w start \
    -o "-h $PGHOST -k $root -p $PGPORT" >/dev/null
}

# 只接收当前进程产生的随机密钥，启动失败时只显示测试位置。
serve() {
  mkfifo "$root/vite"
  exec 4<>"$root/vite"
  nice -n 15 "$root/server" -test.run '^TestPersonnelBrowser$' -test.v \
    3>"$root/vite" >"$root/api.log" 2>&1 &
  api_pid=$!
  for ((i=0;i<360;i++)); do
    if read -r -t 1 VITE_AES_KEY <&4; then
      exec 4>&-
      rm "$root/vite"
      return
    fi
    kill -0 "$api_pid" 2>/dev/null || break
  done
  grep -Eo '名单预检失败 [^ ]+ [A-Z]+|期望 [0-9]+ 实际 [0-9]+ 错误码 [A-Z_]+' "$root/api.log" | tail -2 >&2 || true
  grep -Eo '[a-zA-Z0-9_]+\.go:[0-9]+' "$root/api.log" | tail -12 >&2
  echo '隔离后端未就绪' >&2
  return 1
}

# 同源代理只访问专属后端，前端不接收数据库或浏览器凭据。
vite() {
  cd "$frontend/apps/admin"
  env -u PER_PASSWORD -u PGPASSWORD -u PLAT_TEST_DSN VITE_AES_KEY="$VITE_AES_KEY" \
    VITE_GLOB_API_URL="$PER_ORIGIN" VITE_GLOB_SSE_URL="$PER_ORIGIN/events" \
    VITE_NITRO_MOCK=false nice -n 15 node ../../node_modules/vite/bin/vite.js \
    --host 127.0.0.1 --port "$PER_WEB_PORT" --strictPort >"$root/web.log" 2>&1 &
  web_pid=$!
  unset VITE_AES_KEY
  cd "$frontend"
  for ((i=0;i<120;i++)); do
    kill -0 "$web_pid" && curl -fsS "$PER_ORIGIN" >/dev/null 2>&1 && return
    sleep .5
  done
  echo '前端未就绪' >&2
  return 1
}

# 禁用失败回放，避免把凭据、原件或页面快照保留到项目。
check_pages() {
  available || return 1
  local files=(e2e/personnel-*.spec.ts)
  if [[ -n ${round_spec:-} ]]; then files=("e2e/personnel-$round_spec.spec.ts"); fi
  nice -n 15 pnpm exec playwright test "${files[@]}" --workers=1 \
    --timeout=150000 --output="$root/results" --trace=off "$@"
}

# 同一组依次执行指定文件和标题，未命中直接失败，不扩展为全部测试。
stages() {
  local step round_spec pattern
  [[ -n ${PER_ROUND:-} && $# -gt 0 ]] || return 2
  for step in "$@"; do
    round_spec=${step%%:*}
    pattern='.'
    if [[ $step == *:* ]]; then pattern=${step#*:}; fi
    [[ $round_spec =~ ^[a-z-]+$ && -n "$pattern" ]] || return 2
    echo "本次阶段 $step"
    check_pages --grep "$pattern" --reporter=./e2e/personnel/round-reporter.ts
  done
}

# 在同一份数据上复查时以测试标题筛选，主线仅首轮发起。
main() {
  available
  compile
  database
  serve
  vite
  if [[ ${1:-} == --stages ]]; then
    shift
    stages "$@"
    return
  fi
  if [[ ${1:-} != --interactive ]]; then
    check_pages "$@"
    return
  fi
  echo '就绪，输入测试标题正则、空行跑全部，或 quit 停止'
  while IFS= read -r pattern && [[ $pattern != quit ]]; do
    check_pages --grep "${pattern:-.*}" || echo '有验收项未通过'
  done
}
# 人工常驻脚本只复用函数，不创建或清理一次性测试目录。
if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
  root=$(mktemp -d /tmp/per0018.XXXXXXXX)
  export PER_RUN="$root" PER_ORIGIN=http://127.0.0.1:$PER_WEB_PORT
  export PER_PASSWORD=$(openssl rand -hex 20)
  export PGHOST=127.0.0.1 PGUSER=per_browser
  export PGPASSWORD=$(openssl rand -hex 20)
  export PLAT_TEST_DSN="postgres://$PGUSER:$PGPASSWORD@$PGHOST:$PGPORT/plat_test?sslmode=disable"
  export TMPDIR="$root/tmp"
  mkdir "$TMPDIR" "$root/shots"
  echo "本次临时目录 $root"
  trap cleanup EXIT
  trap 'exit 130' INT TERM HUP
  main "$@"
fi
