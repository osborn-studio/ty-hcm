#!/usr/bin/env bash
# unattended.sh：试用站的安装演练，全部用 trial.sh 走，和真正上线时用的是同一份脚本。
# 只由 walk.sh 在试用站设置下引用，替换它的同名步骤。以 root 执行，没有终端，也没有输入。

# 首位管理员的登录名由 trial.sh 定，后面的登录核对跟着用。
ADMIN=trial_admin
# 成品放在模拟网关后面，用 https 下载。先跳转一次，和公开下载地址的行为一样。
FILES=https://files.example.net/download

# trial 参数…：模拟云控制台下发命令。没有终端、没有输入、环境变量只剩最基本的，输出全部留底。
trial() {
  env -i PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin HOME=/root \
    setsid -w ./trial.sh "$@" </dev/null 2>&1 | tee -a "$ROOT/trial.txt"
}

# again 说明 提示文字 参数…：同一条再执行一次，必须成功，并说明已经办过。
again() {
  local title=$1 want=$2 out
  shift 2
  out=$(trial "$@") || fail "$title：重新执行失败"
  grep -qF -- "$want" <<<"$out" || fail "$title：重新执行时没有说「$want」"
  say "$title：重新执行没有重复办理"
}

# cut_off 秒数 参数…：执行到一半强行结束，连同它启动的程序一起，模拟连接断开。
cut_off() {
  local seconds=$1
  shift
  timeout -s KILL "$seconds" ./trial.sh "$@" </dev/null >/dev/null 2>&1 || true
  say "执行 $1 到第 $seconds 秒时强行结束"
}

# ---- 2. 下载、导入和配置 ----

# bootstrap：云控制台下发的第一段，只取部署文件，核对后解开。
bootstrap() {
  local sum
  sum=$(sed -n 's/^deploy_sha256=//p' "$RELEASE/release.txt")
  install -d -m 700 "$SITE/release"
  cd "$SITE"
  curl -fsSL --proto '=https' --proto-redir '=https' -o release/hrm-deploy.tar.gz "$FILES/hrm-deploy.tar.gz"
  echo "$sum  release/hrm-deploy.tar.gz" | sha256sum -c -
  tar -xzf release/hrm-deploy.tar.gz
}

# watch_disk：记下导入期间磁盘最少剩多少，用来核对磁盘要求。
watch_disk() {
  while [ ! -e "$ROOT/disk.stop" ]; do
    df -Pk /var/lib | awk 'NR == 2 { print int($4 / 1024) }' >>"$ROOT/disk.low"
    sleep 0.5
  done
}

# fetch_all：校验值不对要停，断在半路要能接着下，导入过就跳过。
fetch_all() {
  local sum before low
  sum=$(sha256sum "$RELEASE/release.txt" | cut -d' ' -f1)
  expect_fail '清单校验值不对' '校验值不一致' trial fetch "$FILES" "$(printf '0%.0s' {1..64})"
  expect_fail '不用 https 下载' '下载地址 格式不对' trial fetch http://files.example.net/download "$sum"
  # 留下前 40 MB，模拟下载到一半断开。
  head -c 40000000 "$RELEASE/hrm-images.tar.zst" >release/hrm-images.tar.zst.part
  before=$(df -Pk /var/lib | awk 'NR == 2 { print int($4 / 1024) }')
  rm -f -- "$ROOT"/disk.*; watch_disk & local watcher=$!
  cut_off 6 fetch "$FILES" "$sum"
  trial fetch "$FILES" "$sum"
  # 压缩包刚删掉，等最后一次采样记下来。
  sleep 1
  touch "$ROOT/disk.stop"; wait "$watcher"
  low=$(sort -n "$ROOT/disk.low" | head -n 1)
  printf '导入时最多占用|%sM\n导入后占用|%sM\n' "$((before - low))" "$((before - $(tail -n 1 "$ROOT/disk.low")))" >"$ROOT/disk.txt"
  cat "$ROOT/disk.txt"
  [ ! -e release/hrm-images.tar.zst ] || fail '导入后压缩包还在'
  again '下载和导入' '已经导入' fetch "$FILES" "$sum"
}

step_config() {
  bootstrap
  trial check
  fetch_all
  set -- HRM_DOMAIN="$DOMAIN" FRONT_SUBNET=172.31.241.0/28 FRONT_WEB_IP=172.31.241.10 GATEWAY_CONTAINER=check-gateway \
    GATEWAY_NETWORK=check-shared GATEWAY_WEB_IP="$WEB_IP" GATEWAY_SITES_DIR="$GATEWAY/sites" GATEWAY_CONFIG=/etc/caddy/Caddyfile \
    GATEWAY_PEER_URLS="$OTHER"
  expect_fail '还没配置就准备' '还没有配置' trial prepare
  expect_fail '想改成正式站' '不认识的名称' trial config HRM_STAGE=production
  trial config "$@"
  cp app.env "$ROOT/app.first"
  trial config "$@"
  cmp app.env "$ROOT/app.first" || fail '重新配置换掉了口令'
  rm -- "$ROOT/app.first"
  same '三个配置文件的权限' '600 600 600' "$(stat -c %a compose.env app.env db.env | xargs)"
  borrow_secrets
}

# borrow_secrets：把服务器上生成的口令登记遮挡，并抄一份给后面的核对用。
borrow_secrets() {
  local pair
  for pair in db-super:super db-app:app admin:admin; do
    mask "$(cat "secret/${pair%%:*}")"
    printf '%s' "$(cat "secret/${pair%%:*}")" >"$SECRET/${pair#*:}"
  done
}

# ---- 3 到 5. 数据库、结构、公司 ----

# holder 参数…：造一个没启动过的小容器，占着本站的附件卷。输出容器编号。
holder() { docker create -v hrm-trial-material:/data/material "$@" --entrypoint /bin/true "$(site_image app)"; }

# held_volumes：断的时机每次不同，所以固定造出“卷建了一半，还有容器占着”的样子，核对本站的会清掉，别人的绝不动。
held_volumes() {
  local other v
  if docker container inspect hrm-trial-db-1 >/dev/null 2>&1; then fail '第 1 秒时数据库已经建好，这一项没有测到'; fi
  touch trial/prepare.begun
  for v in hrm-trial-db hrm-trial-material hrm-trial-purge; do docker volume create --label hrm.project=hrm-trial "$v" >/dev/null; done
  other=$(holder -v check-foreign:/foreign)
  expect_fail '卷被认不出的容器占着' '认不出是本站的' trial prepare
  same '那个容器和卷都没有动' "$other hrm-trial-material" "$(docker ps -aq --no-trunc --filter "id=$other") $(docker volume ls -q --filter name=hrm-trial-material)"
  docker rm "$other" >/dev/null; docker volume rm check-foreign >/dev/null
  # 一个没有标签，一个带标签，都算本站的，下一次准备时应当自己清掉。
  holder >/dev/null; holder --label hrm.project=hrm-trial >/dev/null
}

# count_strays：本站现有的一次性容器数量。
count_strays() {
  { docker ps -aq --filter label=com.docker.compose.project=hrm-trial --filter label=com.docker.compose.oneoff=True
    docker ps -aq --filter label=hrm.project=hrm-trial; } | wc -l
}

# no_strays：办完以后，本站不能留下一次性容器。用完自动删要一点时间，最多等 10 秒。
no_strays() {
  for _ in $(seq 1 10); do [ "$(count_strays)" != 0 ] || break; sleep 1; done
  same '留下的一次性容器' 0 "$(count_strays)"
}

step_prepare() {
  cd "$SITE"
  # 断在不同的时刻，再从头执行，都要能接上。
  cut_off 1 prepare; held_volumes
  cut_off 2 prepare; cut_off 3 prepare; cut_off 4 prepare; cut_off 6 prepare
  trial prepare
  again '准备数据库' '数据库已在运行' prepare
  grep -o '\./deploy.sh up .*' release/commands.txt >"$ROOT/up.cmd"
  cp release/commands.txt "$ROOT/load.txt"
  expect_fail '没有装结构就启动' '还没有放资料' trial up
  expect_fail '没装第一轮就清点第二轮' '第一轮还没有装完' trial inventory 2
}

# take_inventory 第几次：从屏幕输出里取出清单，和人复制粘贴的内容一样。清单不是机密，照样显示出来。
take_inventory() {
  trial inventory "$1" | sed -n '/^-----$/,/^-----$/p' | sed '1d;$d' >"$ROOT/inventory-$1.json"
  cat "$ROOT/inventory-$1.json"
}

step_install() {
  cd "$SITE"
  local second
  signer_desk
  rehearse
  take_inventory 1; sign_permit 1
  cut_off 1 install 1 "$(secret permit-1)" "$(cat "$ROOT/permit-verify.pub")"
  cut_off 3 install 1 "$(secret permit-1)" "$(cat "$ROOT/permit-verify.pub")"
  trial install 1 "$(secret permit-1)" "$(cat "$ROOT/permit-verify.pub")"
  no_strays
  again '第一轮安装' '跳过' install 1 "$(secret permit-1)" "$(cat "$ROOT/permit-verify.pub")"
  take_inventory 2
  expect_fail '拿第一份许可装第二步' '没有装成' trial install 2 "$(secret permit-1)" "$(cat "$ROOT/permit-verify.pub")"
  sign_permit 2
  # 第一轮断在第 1 秒和第 3 秒，这一轮断在容器刚要启动的时刻附近。
  for second in 1 1.5 2 2.5; do cut_off "$second" install 2 "$(secret permit-2)" "$(cat "$ROOT/permit-verify.pub")"; done
  # 第二份从标准输入给。
  secret permit-2 | ./trial.sh install 2 - "$(cat "$ROOT/permit-verify.pub")" 2>&1 | tee -a "$ROOT/trial.txt"
  check_receipt "$(basename "$(ls receipts/trial-2-*.json | tail -n 1)" .json)" 0011
  cp "$ROOT/rehearsal.json" "$ROOT/out-rehearsal.json"
}

step_company() {
  cd "$SITE"
  local sum
  sum=$(trial company | sed -n 's/^核准摘要：//p')
  expect_fail '核准摘要不符时开通' '没有开通成功' trial company 0000000000000000000000000000000000000000000000000000000000000000
  cut_off 1 company "$sum"; cut_off 2 company "$sum"
  trial company "$sum"
  cp trial/company.json "$ROOT/company.json"
  trial company "$sum"
  same '重新开通还是同一家' "$(jq -S . "$ROOT/company.json")" "$(jq -S . trial/company.json)" >/dev/null
}

# ---- 6 到 7. 资料、到期清除、启动 ----

# check_password：用一次性公钥取回口令，私钥只在“本机”这一边。
check_password() {
  local pub cipher
  openssl genrsa -out "$SECRET/pick.pem" 3072 2>/dev/null
  pub=$(openssl rsa -in "$SECRET/pick.pem" -pubout -outform DER 2>/dev/null | base64 -w 0)
  expect_fail '公钥太短' '只接受 3072 或 4096 位' trial password "$(openssl genrsa 1024 2>/dev/null | openssl rsa -pubout -outform DER 2>/dev/null | base64 -w 0)"
  cipher=$(trial password "$pub" | sed -n 's/^密文：//p')
  base64 -d <<<"$cipher" | openssl pkeyutl -decrypt -inkey "$SECRET/pick.pem" -pkeyopt rsa_padding_mode:oaep \
    -pkeyopt rsa_oaep_md:sha256 -pkeyopt rsa_mgf1_md:sha256 >"$SECRET/picked.json"
  same '取回的登录名' "$ADMIN" "$(jq -r .username "$SECRET/picked.json")"
  [ "$(jq -r .password "$SECRET/picked.json")" = "$(secret admin)" ] || fail '取回的口令不对'
  say '口令能加密取回'
}

step_material() {
  cd "$SITE"
  cut_off 1 material; cut_off 2 material
  trial material
  again '放资料' '跳过' material
  same '登记密钥校验值' "$(wc -w <<<"$KEY_ITEMS")" "$(jq '.initialized + .unchanged' trial/init-key.out)"
  cp keys/personnel-keys.json "$SECRET/personnel-keys.json"
  check_password
  # 换成写全了的业务资料，断在半路一次，再接着办。
  cut_data 2 prepare; run_data prepare
  same '密钥没有被换掉' "$(sha256sum <"$SECRET/personnel-keys.json")" "$(sha256sum <keys/personnel-keys.json)" >/dev/null
  same '检查时说明已办完' 1 "$(trial check | grep -c '已办完：data-prepare')"
}

# ---- 7a. 放虚构资料，照上线时的两条命令走 ----

# data 步骤 [时限]：按云控制台的样子执行，没有终端，也没有输入。输出先存下来，核对过没有口令才显示。
data() {
  env -i PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin HOME=/root ${2:+HRM_TRIAL_LIMIT="$2"} \
    setsid -w ./trial-seed/data.sh "$1" </dev/null >"$ROOT/data.out" 2>&1
}

# show_data：把虚构账号的口令登记遮挡，核对输出里没有，再显示。
show_data() {
  local word
  if [ -e trial/seed/passwords.json ]; then while IFS= read -r word; do mask "$word"; done < <(jq -r '.[]' trial/seed/passwords.json); fi
  no_private "$ROOT/data.out" >/dev/null
  tee -a "$ROOT/trial.txt" <"$ROOT/data.out"
}

# cut_data 秒数 步骤：执行到一半强行结束。
cut_data() {
  timeout -s KILL "$1" ./trial-seed/data.sh "$2" </dev/null >"$ROOT/data.out" 2>&1 || true
  show_data
  say "执行 data.sh $2 到第 $1 秒时强行结束"
}

# short_data 秒数 步骤：把时限调短，必须到时间自己停下，用退出码 75 说明还没做完。
short_data() {
  local code=0
  data "$2" "$1" || code=$?
  show_data
  same "时限 $1 秒时的退出码" 75 "$code"
  same '停下时说明要再执行一次' 1 "$(grep -c '再执行一次同一条命令接着办' "$ROOT/data.out")"
}

# run_data 步骤：退出码 75 就再执行同一条，直到 0。其他代码算失败。执行了几次记在 RUNS 里。
run_data() {
  local code
  for RUNS in $(seq 1 15); do
    code=0; data "$1" || code=$?
    show_data
    case "$code" in 0) return 0 ;; 75) say '到时间先停下，再执行一次' ;; *) fail "data.sh $1 没有办成，退出码 $code" ;; esac
  done
  fail "data.sh $1 执行了 $RUNS 次还没有做完"
}

# no_private 文件…：虚构账号的口令、证件号和银行卡号都不能出现。
no_private() {
  if [ -e trial/seed/passwords.json ]; then
    jq -r '.[]' trial/seed/passwords.json >"$SECRET/words.txt"
    ! grep -qFf "$SECRET/words.txt" "$@" || fail '输出或日志里出现了虚构账号的口令'
  fi
  # 虚构证件号是 TEST 加八位数，银行卡号是十六位数，前面都是零。
  ! grep -Eq 'TEST0000[0-9]{4}|(^|[^0-9A-Za-z])0000000000000[0-9]{3}([^0-9A-Za-z]|$)' "$@" || fail '输出或日志里出现了虚构证件号或银行卡号'
  say '输出和日志里没有虚构账号的口令、证件号和银行卡号'
}

# check_seeded：用经办、审批人、店长和普通员工的虚构账号从网页容器登录，各看各该看的。
check_seeded() {
  SEED_DIR=$SITE/trial-seed SEED_URL=$(inside) SEED_KEY=$(sed -n 's/^HRM_LOGIN_KEY=//p' compose.env) SEED_LIST=$SITE/trial/seed/accounts.txt \
    SEED_BOOK=$(jq -r .initialBookId trial/company.json) SEED_STATE=$SITE/trial/seed/state.json python3 -B "$CHECK_DIR/seeded.py"
}

# check_accounts：账号清单加密取回，和服务器上的一字不差。没放完时不能取。
check_accounts() {
  local pub
  pub=$(openssl rsa -in "$SECRET/pick.pem" -pubout -outform DER 2>/dev/null | base64 -w 0)
  trial accounts "$pub" | sed -n 's/^密文：//p' | base64 -d >"$ROOT/accounts.cms"
  openssl cms -decrypt -inform DER -in "$ROOT/accounts.cms" -inkey "$SECRET/pick.pem" -out "$SECRET/accounts.txt"
  cmp -s "$SECRET/accounts.txt" trial/seed/accounts.txt || fail '取回的账号清单和服务器上的不同'
  say "账号清单能加密取回，密文 $(stat -c %s "$ROOT/accounts.cms") 字节"
}

step_seed() {
  cd "$SITE"
  local began=$SECONDS second
  # 断在三个时刻，再到时间自己停一次，最后执行同一条到做完。
  for second in 10 25 45; do cut_data "$second" seed; done
  short_data 15 seed
  expect_fail '没放完就取账号清单' '虚构资料还没有放完' trial accounts "$(openssl rsa -in "$SECRET/pick.pem" -pubout -outform DER 2>/dev/null | base64 -w 0)"
  run_data seed
  say "虚构资料放完，前后 $((SECONDS - began)) 秒，强行结束 3 次、到时间停下 1 次后又执行了 $RUNS 次"
  printf '放虚构资料|%s 秒，强行结束 3 次、到时间停下 1 次后又执行 %s 次\n' "$((SECONDS - began))" "$RUNS" >>"$ROOT/disk.txt"
  data seed; show_data
  same '做完后再执行没有改动' 1 "$(grep -c '这次没有改动' "$ROOT/data.out")"
  same '检查时说明已办完' 1 "$(trial check | grep -c '已办完：data-seed')"
  check_seeded
  check_accounts
  compose logs --no-color >"$ROOT/logs.txt" 2>&1
  no_private "$ROOT/logs.txt"
}

step_purge() {
  cd "$SITE"
  cut_off 1 purge; cut_off 3 purge
  trial purge
  again '启用到期清除' '现在是打开的' purge
}

# start_site：只有这一步和正式站的做法不同，启动后的核对共用。
start_site() {
  cut_off 4 up; cut_off 15 up
  trial up
  no_strays
}

# stop_site：停用、重新启动，再停用。数据都要还在。
stop_site() {
  trial stop
  trial start
  check_login "$(inside)"
  trial stop
}

# ---- 飞书设置：要在终端里填，用虚构的值 ----

# feed：隔两秒给一行，等提问出现再输入，和人在终端里操作一样。
feed() {
  local line
  while IFS= read -r line; do sleep 2; printf '%s\n' "$line"; done
}

# typed 内容 参数…：开一个模拟终端，按行输入，输出留底。
typed() {
  local input=$1
  shift
  printf '%b' "$input" | feed | script -qefc "./feishu.sh $*" /dev/null | tee -a "$ROOT/trial.txt"
}

step_feishu() {
  cd "$SITE"
  make_secret feishu
  local key
  key=$(secret feishu)
  expect_fail '没有终端时填飞书' '要在能输入的终端里运行' ./feishu.sh on </dev/null
  # 第一次故意多一个空格，应当重新问。最后的空行是按回车确认 HR 企业编号。
  typed "cli_bad value\ncli_check0000\n$key\ncheck_tenant\n\n" on
  same 'HR 企业编号' "$(jq .tenantId "$ROOT/company.json")" "$(sed -n 's/^PLAT_FEISHU_TENANT_ID=//p' app.env)"
  same '密钥写进了配置' 1 "$(grep -cF "PLAT_FEISHU_APP_SECRET=$key" app.env)"
  same '配置文件权限' 600 "$(stat -c %a app.env)"
  wait_outside; check_outside
  same '还没有人用飞书登录' 1 "$(./feishu.sh check | grep -c '没有人用飞书登录')"
  # 用假的校验值登录一次，查看时要能列出来。
  same '假的校验值不能登录' 403 "$(curl -sS -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
    --data '{"code": "check", "state": "check"}' "https://$DOMAIN/admin/v1/feishu/login")"
  same '查看时列出失败' 1 "$(./feishu.sh check | grep -c '1 次：没有登录成功')"
  ./feishu.sh off | tee -a "$ROOT/trial.txt"
  same '关闭后密钥已去掉' 0 "$(grep -cF "$key" app.env || true)"
  wait_outside; check_outside
}
