#!/bin/bash
# 跑一组组织平台或人工预览用例。参数：组名 结果目录。--list 列出组名。
# 每组自建空库、后端和页面，跑完全部删除。
set -eo pipefail

# 组名｜造数场景｜时区｜依次执行的步骤。步骤写成 环境变量=值,测试文件简称+测试文件简称。
groups() {
  cat <<'LIST'
plat-roles|legacy|UTC|plat-roles
holo|directory|UTC|holo-directory+holo-directory-failures
ws-mode|workspace|UTC|workspace-members+workspace-navigation
ws-books|books|UTC|workspace-books
ws-roles|roles|Asia/Shanghai|workspace-roles
ws-users|users|Asia/Shanghai|workspace-users
ws-org|org|Asia/Shanghai|HOLO_ORG_STEP=open,workspace-org HOLO_ORG_STEP=move,workspace-org HOLO_ORG_STEP=verify,workspace-org
ws-access|access|Asia/Shanghai|workspace-access
ws-workflow|workflow|Asia/Shanghai|workspace-workflow
ws-cutover|cutover|Asia/Shanghai|workspace-cutover
ux-read|demo|UTC|organization-ux-0004+organization-ux-0005+organization-ux-0007+organization-ux-0010+organization-ux-0011+organization-ux-0013+organization-ux-0014
ux-write|write|UTC|organization-ux-write organization-ux-position
ux-grant|grant|UTC|organization-ux-member organization-ux-revoke
ux-history|history|UTC|organization-ux-history
org01-read|demo|UTC|org01-grant-time+org01-grant-contract+org01-hr-boundary+org01-reselect
org01-legacy|demo|UTC|org01-legacy-0014
org01-switch|rename|UTC|org01-switch
org01-drawer|drawer|UTC|HR01_DIRECT_TEST=1,org01-drawer-keyboard
org01-access|paged|UTC|org01-accessibility
org01-member|member|UTC|org01-personal-state+org01-workbench org01-reselect-live
preview|preview|UTC|preview-smoke preview-my-profile preview-isolation PER_HOLD_WALK=1,preview-holds
LIST
}
if [[ ${1:-} == --list ]]; then groups | cut -d'|' -f1; exit; fi
source "$(dirname "$0")/lib.sh"
name=$1 out=$2
line=$(groups | grep "^$name|" || true)
[[ -n $line && -d $out ]] || { echo '用法：platform.sh 组名 结果目录。组名见 --list' >&2; exit 2; }
IFS='|' read -r name scene zone steps <<<"$line"
set -u
umask 077
export TZ=$zone PGPORT=$checkDb PLAT_DIRECTORY_PORT=$checkApi WEB=$checkWeb
# 人工预览的造数程序把端口写死了，整台机器只有它一组，直接用它的端口。
if [[ $scene == preview ]]; then export PGPORT=55620 PLAT_DIRECTORY_PORT=7820 WEB=5700; fi
root=$(mktemp -d /tmp/plat.XXXXXX)
mkdir "$root/tmp" "$root/out"
export TMPDIR=$root/tmp OTHER_RUN=$root OTHER_SCENE=$scene ORIGIN=http://127.0.0.1:$WEB

# 停掉本组的进程和数据库，收走失败截图，再删除临时目录。
cleanup() {
  set +e
  if [[ -n ${web_pid:-} ]]; then kill "$web_pid" 2>/dev/null; wait "$web_pid" 2>/dev/null; fi
  if [[ -n ${api_pid:-} ]]; then
    touch "$root/stop"
    if [[ -d $root/ty-hcm-preview ]]; then touch "$root/ty-hcm-preview/stop"; fi
    for ((i=0;i<300;i++)); do kill -0 "$api_pid" 2>/dev/null || break; sleep .1; done
    kill "$api_pid" 2>/dev/null; wait "$api_pid" 2>/dev/null
  fi
  for data in "$root/db" "$root/ty-hcm-preview/db"; do
    [[ -f $data/postmaster.pid ]] && pg_ctl -D "$data" -m fast -w stop >/dev/null
  done
  if [[ -n $(find "$root/out" -name '*.png' 2>/dev/null | head -1) ]]; then
    mv "$root/out" "$out/fail-$name"
    grep '^请求 ' "$root/web.log" >"$out/fail-$name/requests.txt" 2>/dev/null || true
  fi
  rm -rf "$root"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP

# 独占数据库，口令不作为命令参数传递。
database() {
  export PGHOST=127.0.0.1 PGUSER=other PGPASSWORD
  PGPASSWORD=$(openssl rand -hex 20)
  initdb -D "$root/db" --encoding=UTF8 --locale=C -U "$PGUSER" --auth=scram-sha-256 \
    --pwfile=<(printf '%s\n' "$PGPASSWORD") >/dev/null
  pg_ctl -D "$root/db" -l "$root/db.log" -w start -o "-h $PGHOST -k $root -p $PGPORT -c fsync=off" >/dev/null
  createdb plat_test
  export PLAT_TEST_DSN="postgres://$PGUSER:$PGPASSWORD@$PGHOST:$PGPORT/plat_test?sslmode=disable"
}

# 造数和服务在同一进程，就绪后写标记文件。失败只显示源码位置和原因行。
serve() {
  (cd "$backend/app/admin/service/internal/localdb" && exec "$checkTools/bin/platform" -test.run '^TestOtherDemo$' -test.timeout=3h -test.v) >"$root/api.log" 2>&1 &
  api_pid=$!
  for ((i=0;i<600;i++)); do
    if [[ -f $root/ready ]]; then return; fi
    kill -0 "$api_pid" 2>/dev/null || break
    sleep .5
  done
  grep -vE 'postgres://' "$root/api.log" | tail -20 >&2
  echo '隔离后端未就绪' >&2
  return 1
}

# 本组用到的测试文件，每行一个。
specFiles() {
  local step f
  for step in $steps; do step=${step##*,}; for f in ${step//+/ }; do echo "$root/e2e/$f.spec.ts"; done; done
}

# 页面用正式构建的产物。只有账套切换那一组要在浏览器里直接引用源文件，必须用开发服务，由工作流另外装好依赖。
page() {
  if ! grep -qsE "'/src/" $(specFiles); then
    pageServe "$WEB" "$PLAT_DIRECTORY_PORT" "$VITE_AES_KEY" "$root/page" "$root/web.log"
    return
  fi
  [[ -f $frontend/node_modules/vite/bin/vite.js ]] || { echo '这一组要用开发服务，但没有装前端依赖' >&2; return 1; }
  (cd "$frontend/apps/admin" && exec env -u PGPASSWORD -u PLAT_TEST_DSN -u PLAT_PASSWORD -u UX_SAMPLE_PASSWORD \
    -u HR01_EMPTY_MEMBER_PASSWORD -u HR01_SCOPED_MEMBER_PASSWORD -u HR01_RESELECT_MEMBER_PASSWORD -u HR01_OPERATOR_PASSWORD \
    VITE_GLOB_API_URL="$ORIGIN" VITE_NITRO_MOCK=false \
    node ../../node_modules/vite/bin/vite.js --host 127.0.0.1 --port "$WEB" --strictPort) >"$root/web.log" 2>&1 &
  web_pid=$!
  for ((i=0;i<240;i++)); do
    kill -0 "$web_pid" && curl -fsS "$ORIGIN" >/dev/null 2>&1 && { node "$checkHome/warm.mjs" "$ORIGIN"; return; }
    sleep .5
  done
  echo '前端未就绪' >&2
  return 1
}

# 测试文件用副本，只做三处替换：写死的端口、只认五万号段以下端口的正则、只在 Windows 和 Linux 表示全选的写法。
specs() {
  cp -R "$frontend/e2e" "$root/e2e"
  ln -s "$frontend/node_modules" "$root/node_modules"
  cp "$frontend/package.json" "$root/package.json"
  find "$root/e2e" -maxdepth 1 -name '*.ts' ! -name 'personnel*' -exec \
    sed -i -E -e "s#http://127\.0\.0\.1:56[6-8][0-9]#$ORIGIN#g" -e 's#127\\\.0\\\.0\\\.1:\[1-5\]\\d\{4\}#127\\.0\\.0\\.1:[1-6]\\d{4}#' -e "s#'Control\+a'#'ControlOrMeta+a'#" {} +
}

# 人工预览自己造数、建库和起服务。副本里只换三样：Mac 的目录规则、日期写法，以及改用编译好的程序和页面。
preview() {
  local own=$root/ty-hcm-preview tools=$root/e2e/personnel
  sed -i -e 's#^source .*env\.sh.*#:#' -e "s#^frontend=.*#frontend=$frontend#" -e "s#^backend=.*#backend=$backend#" -e "s#^folder=.*#folder=$tools#" "$tools/run.sh"
  sed -i -e 's#\^/Volumes/\[A-Za-z0-9_./-\]+/ty-hcm-preview\$#^/tmp/plat[.][A-Za-z0-9]+/ty-hcm-preview$#' -e 's#"/Users/$(id -un)"#"$HOME"#' \
    -e 's#date -v+$(cat "$root/days")d#date -d "+$(cat "$root/days") days"#' "$tools/manual.sh"
  awk -v f="$checkHome/manual-patch.sh" '/^case "\$\{1:-\}" in/ { while ((getline line < f) > 0) print line } { print }' "$tools/manual.sh" >"$tools/manual.new"
  mv "$tools/manual.new" "$tools/manual.sh"
  # 都换到了才允许启动，仓库脚本改了写法时在这里停下。
  if grep -qE '/Volumes/|/Users/|date -v' "$tools/manual.sh" || ! grep -q CHECK_HOME "$tools/manual.sh" || ! grep -q "^folder=$tools" "$tools/run.sh"; then
    echo '预览脚本和预期不符，未启动' >&2; return 1
  fi
  CHECK_HOME=$checkHome PER_REPAIR=1 PER_MANUAL_ROOT=$own bash "$tools/manual.sh" start >"$root/api.log" 2>&1 &
  api_pid=$!
  for ((i=0;i<2400;i++)); do
    if [[ -f $own/ready ]]; then break; fi
    kill -0 "$api_pid" 2>/dev/null || break
    sleep .5
  done
  if [[ ! -f $own/ready ]]; then tail -15 "$root/api.log" >&2; echo '预览环境未就绪' >&2; return 1; fi
  ln -s "$own" "$root/g02walk"
  mkdir -p "$own/shots"
  export PER_PREVIEW_ORIGIN=$ORIGIN PER_PREVIEW_ROOT=$own
}

# 依次执行各步，前一步失败不影响后一步。没有写死截图开关的用例失败后留一张图。
run() {
  local step vars files list n=0 code=0
  echo "export default { use: { screenshot: 'only-on-failure' } };" >"$root/playwright.config.mjs"
  for step in $steps; do
    n=$((n+1)) vars='' files=$step
    if [[ $step == *,* ]]; then vars=${step%,*}; files=${step##*,}; fi
    # 待核授权走查只认名为 g02walk 的目录，这里是指向本次预览目录的链接。
    if [[ $files == preview-holds ]]; then vars+=,PER_PREVIEW_ROOT=$root/g02walk; fi
    list=(); for f in ${files//+/ }; do list+=("e2e/$f.spec.ts"); done
    # 第二步起先让造数程序换好本步的核准资料，没有要换的场景不等。
    if [[ $n -eq 2 && $scene == org ]]; then
      touch "$root/go-$n"
      for ((i=0;i<100;i++)); do [[ -f $root/done-$n ]] && break; sleep .1; done
    fi
    (cd "$root" && env -u PGPASSWORD -u PLAT_TEST_DSN ${vars//,/ } PLAYWRIGHT_JSON_OUTPUT_NAME="$root/step-$n.json" \
      node node_modules/@playwright/test/cli.js test "${list[@]}" --workers=1 --trace=off \
      --reporter=list,json --output="$root/out/$n") || code=1
  done
  node "$checkHome/merge.mjs" "$out/other-$name.json" "$root"/step-*.json || code=$?
  return $code
}

# 登录口令全组共用一个随机值，经环境传入，不打印。
export VITE_AES_KEY UX_SAMPLE_PASSWORD PLAT_ADMIN=operator
VITE_AES_KEY=$(openssl rand -hex 8) UX_SAMPLE_PASSWORD=$(openssl rand -hex 16)
export PLAT_PASSWORD=$UX_SAMPLE_PASSWORD
for who in EMPTY_MEMBER SCOPED_MEMBER RESELECT_MEMBER OPERATOR; do export "HR01_${who}_PASSWORD=$UX_SAMPLE_PASSWORD"; done
export UX_WRITE_API=http://127.0.0.1:$PLAT_DIRECTORY_PORT HR01_ORIGIN=$ORIGIN HR01_API=http://127.0.0.1:$PLAT_DIRECTORY_PORT HR01_RECORD=$root/record.json
printf '{"web":"%s","api":"%s","run":"%s"}' "$HR01_ORIGIN" "$HR01_API" "$(basename "$root")" >"$HR01_RECORD"
specs
# 人工预览自带库、后端和页面，其余场景由这里逐个启动。
if [[ $scene == preview ]]; then
  preview
else
  database
  serve
  # 造数程序给出的编号等非敏感变量。
  if [[ -f $root/vars ]]; then set -a; source "$root/vars"; set +a; fi
  page
fi
echo "计时 就绪 $SECONDS 秒"
run
