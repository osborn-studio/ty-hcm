#!/usr/bin/env bash
# walk.sh：在 GitHub 的临时机器上，按部署手册第 7 节从头走一遍。每个参数是一步，工作流按顺序调用。
# 人、企业、域名都是虚构的，口令和密钥现场随机生成。服务器上不要运行。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/common.sh"

# 模拟网关用和真实网关相同的版本。查法见 deploy/README.md。
GATEWAY_IMAGE=caddy:2.8.4@sha256:226d1f059b75399fe19182893c7184591c07b97afc8dfcf44eeb80c9a77a530f
# 网关网络只有 /29 一个小网段，占满以后只剩最后一个地址给 HRM。
GATEWAY_NET=172.31.240.0/29 WEB_IP=172.31.240.6
CLIENT_NET=172.31.242.0/24

# ---- 1. 临时机器：模拟网关和别的站点 ----

# gateway_files：站点目录归 root，只读挂进网关，和真实网关一样。
gateway_files() {
  sudo install -d -m 755 "$GATEWAY/sites"
  sudo install -m 644 "$CHECK_DIR/gateway.Caddyfile" "$GATEWAY/Caddyfile"
  sudo install -m 644 "$CHECK_DIR/other.caddy" "$GATEWAY/sites/other.caddy"
}

# gateway_boxes：先起网关，地址由 Docker 自动分。再用别的容器把小网段占满。
gateway_boxes() {
  local name
  docker network create --subnet "$GATEWAY_NET" check-shared >/dev/null
  docker network create --subnet "$CLIENT_NET" check-clients >/dev/null
  docker run -d --name check-gateway --network check-shared -p 127.0.0.1:443:443 \
    -v "$GATEWAY/Caddyfile:/etc/caddy/Caddyfile:ro" -v "$GATEWAY/sites:/etc/caddy/sites:ro" -v "$RELEASE:/release:ro" "$GATEWAY_IMAGE" >/dev/null
  docker run -d --name check-other --network check-shared "$GATEWAY_IMAGE" caddy respond --listen :8080 'other site ok' >/dev/null
  for name in check-filler1 check-filler2; do
    docker run -d --name "$name" --network check-shared "$GATEWAY_IMAGE" sleep infinity >/dev/null
  done
  # 网关另接一个网络，用来模拟从不同地址来的访问者。
  docker network connect check-clients check-gateway
}

# trust_gateway：把模拟网关自己签的根证书装进临时机器，访问时照常校验证书。
trust_gateway() {
  local n
  printf '127.0.0.1 %s other.example.net files.example.net\n' "$DOMAIN" | sudo tee -a /etc/hosts >/dev/null
  for n in $(seq 1 30); do
    if docker exec check-gateway cat /data/caddy/pki/authorities/local/root.crt >"$ROOT/root.crt" 2>/dev/null; then break; fi
    sleep 1
  done
  sudo install -m 644 "$ROOT/root.crt" /usr/local/share/ca-certificates/hrm-check.crt
  sudo update-ca-certificates >/dev/null
}

step_host() {
  sudo DEBIAN_FRONTEND=noninteractive apt-get -qq install -y age >/dev/null
  mkdir -p "$ROOT" "$SECRET" "$GATEWAY"
  gateway_files
  gateway_boxes
  trust_gateway
  curl -fsS --retry 10 --retry-all-errors --retry-delay 1 -o /dev/null "$OTHER"
  other_state >"$ROOT/other.before"
  say "模拟网关 $(docker exec check-gateway caddy version | cut -d' ' -f1)，别的站点已能打开"
}

# ---- 2. 建目录和配置（手册命令甲） ----

make_site() {
  install -d -m 700 "$SITE"
  cd "$SITE"
  tar -xzf "$RELEASE/hrm-deploy.tar.gz"
  install -d -m 700 backups
  sudo install -d -o 10001 -g 10001 -m 700 config config/source keys receipts
  cp compose.env.example compose.env; cp app.env.example app.env; cp db.env.example db.env
  chmod 600 compose.env app.env db.env; chmod 755 db-init.sh
}

# make_backup_key：正式站必须加密备份。试用站不加密，两条路都要走到。
make_backup_key() {
  if [ "$STAGE" = trial ]; then echo none >"$ROOT/backup.pub"; return 0; fi
  age-keygen -o "$SECRET/backup.key" 2>/dev/null
  mask "$(grep '^AGE-SECRET-KEY' "$SECRET/backup.key")"
  age-keygen -y "$SECRET/backup.key" >"$ROOT/backup.pub"
}

# fill_names：名称、网段和网关这几项，实际部署时由人填写。
fill_names() {
  local pair proxy
  proxy=$(docker inspect --format '{{(index .NetworkSettings.Networks "check-shared").IPAddress}}' check-gateway)
  for pair in "HRM_STAGE=$STAGE" "HRM_PROJECT=hrm-$STAGE" "HRM_DB_NAME=hrm_$STAGE" HRM_DB_USER=hrm_app \
    "HRM_DB_VOLUME=hrm-$STAGE-db" "HRM_MATERIAL_VOLUME=hrm-$STAGE-material" "HRM_PURGE_VOLUME=hrm-$STAGE-purge" \
    FRONT_SUBNET=172.31.241.0/28 FRONT_WEB_IP=172.31.241.10 "HRM_DOMAIN=$DOMAIN" \
    GATEWAY_CONTAINER=check-gateway GATEWAY_NETWORK=check-shared "GATEWAY_PROXY_IP=$proxy" "GATEWAY_WEB_IP=$WEB_IP" \
    "GATEWAY_SITES_DIR=$GATEWAY/sites" GATEWAY_CONFIG=/etc/caddy/Caddyfile "GATEWAY_PEER_URLS=$OTHER" \
    "BACKUP_AGE_RECIPIENT=$(cat "$ROOT/backup.pub")"; do
    set_line compose.env "${pair%%=*}" "${pair#*=}"
  done
}

step_config() {
  make_site
  make_secret super; make_secret app; make_secret admin; make_backup_key
  fill_names
  set_line db.env POSTGRES_PASSWORD "$(secret super)"
  set_line db.env HRM_DB_PASSWORD "$(secret app)"
  set_line app.env PLAT_DSN "postgres://hrm_app:$(secret app)@db:5432/hrm_$STAGE?sslmode=disable"
  same '三个配置文件的权限' '600 600 600' "$(stat -c %a compose.env app.env db.env | xargs)"
}

# ---- 3. 导入镜像，只启动数据库 ----

step_prepare() {
  cd "$SITE"
  # 压缩包被改过一个字节就不能导入。
  cp -r "$RELEASE" "$ROOT/broken"; printf x >>"$ROOT/broken/hrm-images.tar.zst"
  expect_fail '导入改动过的压缩包' '和清单不一致' ./load-images.sh "$ROOT/broken"
  rm -rf -- "$ROOT/broken"
  ./load-images.sh "$RELEASE" | tee "$ROOT/load.txt"
  # 接下来的两条命令完全照抄脚本给出的内容。
  grep -o '\./deploy.sh prepare .*' "$ROOT/load.txt" >"$ROOT/prepare.cmd"
  grep -o '\./deploy.sh up .*' "$ROOT/load.txt" >"$ROOT/up.cmd"
  bash "$ROOT/prepare.cmd"
  expect_fail '重复首次准备' '已经部署过' bash "$ROOT/prepare.cmd"
  expect_fail '没有装结构就启动' '数据库结构还没有装完' bash "$ROOT/up.cmd"
}

# ---- 4. 两轮清点、演练、签发、安装（手册命令乙） ----

# signer_desk：模拟签发人的电脑。签发工具从镜像里取，密钥现场生成，不放进部署目录。
signer_desk() {
  local box
  box=$(docker create "$(site_image app)")
  docker cp "$box:/app/permit" "$ROOT/permit"; docker cp "$box:/app/server" "$ROOT/server"
  docker rm "$box" >/dev/null
  openssl genpkey -algorithm ed25519 -out "$SECRET/permit-sign.pem"
  openssl pkey -in "$SECRET/permit-sign.pem" -pubout -outform DER | tail -c 32 | base64 >"$ROOT/permit-verify.pub"
}

# rehearse：在单独的临时测试库里演练一次，两轮共用结果。
rehearse() {
  make_secret rehearse
  POSTGRES_PASSWORD=$(secret rehearse) docker run -d --name check-rehearse -e POSTGRES_PASSWORD -e POSTGRES_DB=plat_test \
    -p 127.0.0.1:15432:5432 "$(site_image db)" >/dev/null
  # 首次初始化会重启一次，要等到对外端口能连。
  timeout 90 bash -c 'until docker exec check-rehearse pg_isready -q -h 127.0.0.1 -U postgres -d plat_test; do sleep 1; done'
  PLAT_TEST_DSN="postgres://postgres:$(secret rehearse)@127.0.0.1:15432/plat_test?sslmode=disable" \
    "$ROOT/permit" rehearse >"$ROOT/rehearsal.json"
  docker rm -f -v check-rehearse >/dev/null
}

# sign_permit 第几次：先不确认，应当签不出来。再照着提示原样输入。
sign_permit() {
  local phrase
  if "$ROOT/permit" sign -inventory "$ROOT/inventory-$1.json" -rehearsal "$ROOT/rehearsal.json" \
    -key "$SECRET/permit-sign.pem" </dev/null >"$ROOT/none" 2>"$ROOT/ask"; then fail '没有确认也签出了许可'; fi
  [ ! -s "$ROOT/none" ] || fail '没有确认却有输出'
  phrase=$(grep -o '「.*」' "$ROOT/ask" | tail -n 1); phrase=${phrase#「}; phrase=${phrase%」}
  say "第 $1 次签发，确认文字：$phrase"
  printf '%s\n' "$phrase" | "$ROOT/permit" sign -inventory "$ROOT/inventory-$1.json" -rehearsal "$ROOT/rehearsal.json" \
    -key "$SECRET/permit-sign.pem" >"$SECRET/permit-$1" 2>/dev/null
  mask "$(secret "permit-$1")"
}

# inventory 第几次：只读清点。
inventory() {
  compose run --rm --no-deps -T --entrypoint /app/permit ops inventory -retired hrm_retired >"$ROOT/inventory-$1.json"
}

# install_permit 第几份许可 回执名：在部署机上安装。
install_permit() {
  PLAT_PER_PERMIT=$(secret "permit-$1") PLAT_PER_VERIFY_KEY=$(cat "$ROOT/permit-verify.pub") \
    compose run --rm --no-deps -T -e PLAT_PER_PERMIT -e PLAT_PER_VERIFY_KEY -e "PLAT_PER_RECEIPT=/receipts/$2.json" ops prepare
}

# check_receipt 回执名 步骤：回执由 10001 持有，用 sudo 读。
check_receipt() {
  same "回执 $1" "$2 true" "$(sudo cat "receipts/$1.json" | jq -r '"\(.Stage // .stage) \(.Verified // .verified)"')"
}

step_install() {
  cd "$SITE"
  signer_desk
  rehearse
  inventory 1; sign_permit 1
  same '第一轮安装' PREPARED "$(install_permit 1 first | tail -n 1)"
  check_receipt first 0010
  expect_fail '只装了一半就启动' '数据库结构还没有装完' bash "$ROOT/up.cmd"
  inventory 2
  expect_fail '拿第一份许可装第二步' '结构准备失败' install_permit 1 wrong
  sign_permit 2
  same '第二轮安装' PREPARED "$(install_permit 2 second | tail -n 1)"
  check_receipt second 0011
  # 演练结果只有结构指纹，随成品交给签发人，正式签发时不用再演练。
  cp "$ROOT/rehearsal.json" "$ROOT/out-rehearsal.json"
}

# ---- 5. 开通企业（手册命令丙） ----

# day_start：中国时间今天零时，按手册的写法。
day_start() { date -u -d "$(TZ=Asia/Shanghai date +%F) 00:00 +0800" +%FT%TZ; }

step_company() {
  cd "$SITE"
  local digest
  jq -n --arg user "$ADMIN" --arg key "check-$(openssl rand -hex 6)" --arg from "$(day_start)" \
    --arg until "$(date -u -d '+300 days' +%FT%TZ)" '{customerKey: "check-corp", name: "示例企业", kind: "SINGLE", timeZone: "Asia/Shanghai",
    bookCode: "main", bookName: "示例账套", username: $user, adminName: "示例管理员", personKey: "check-admin",
    from: $from, until: $until, operator: "check-operator", evidence: "check-approval", requestKey: $key}' >"$ROOT/request.json"
  digest=$(compose run --rm --no-deps -T ops review <"$ROOT/request.json")
  # 摘要不对时不能开通。
  export PLAT_PASSWORD PLAT_PROVISION_APPROVED_DIGEST=0000
  PLAT_PASSWORD=$(secret admin)
  apply() { compose run --rm --no-deps -T -e PLAT_PROVISION_APPROVED_DIGEST -e PLAT_PASSWORD ops apply <"$ROOT/request.json"; }
  expect_fail '核准摘要不符时开通' '未连接数据库' apply
  PLAT_PROVISION_APPROVED_DIGEST=$digest
  apply >"$ROOT/company.json"
  same '开通企业' ACTIVE "$(jq -r .state "$ROOT/company.json")"
  same '同一申请重查' "$(jq -S . "$ROOT/company.json")" "$(apply | jq -S .)" >/dev/null
}

# ---- 6. 放业务资料和密钥，启用到期清除 ----

# make_material：从仓库里的示例目录改出权限目录，再写一份已核实人员。
make_material() {
  local tenant book user example=$REPO/src/backend/app/admin/service/internal/uxisolation/testdata/personnel-catalog.example.json
  tenant=$(jq .tenantId "$ROOT/company.json"); book=$(jq -r '.initialBookId | tostring' "$ROOT/company.json")
  user=$(jq .adminUserId "$ROOT/company.json")
  jq --argjson t "$tenant" --arg b "$book" --argjson u "$user" \
    'map(.tenantId = $t | .bookId = $b | .managers = [{userId: $u, personKey: "check-admin"}])' "$example" >"$ROOT/scope-catalog.json"
  jq -n --argjson t "$tenant" --arg b "$book" '[{tenantId: $t, bookId: $b, personKey: "check-second", name: "示例第二位", evidenceRef: "check-proof"}]' \
    >"$ROOT/verified-people.json"
  jq -n --arg u "$ADMIN" --arg b "$book" '{operation: "init-key", username: $u, bookId: $b}' >"$ROOT/init-key.json"
}

# 资料加密密钥的全部用途，和手册 7.1.1 列的相同。
KEY_ITEMS='TEMP ASSET PHONE ID NAME CARD REASON READING PROFILE OFFER EXEMPT_REASON SALARY DECISION_REASON REPORT NOTE FIELD_REASON PAY'

# make_keys：每种用途一把加密密钥，共用一把查重密钥。校验值先空着，由 init-key 补。
make_keys() {
  local item empty match tenant
  tenant=$(jq .tenantId "$ROOT/company.json")
  empty=$(head -c 32 /dev/zero | base64); match=$(openssl rand -base64 32); mask "$match"
  for item in $KEY_ITEMS; do
    jq -n --arg i "$item" --argjson t "$tenant" --arg s "$(openssl rand -base64 32)" --arg m "$match" --arg e "$empty" \
      '{Item: $i, Tenant: $t, Version: 1, SealKey: $s, MatchKey: $m, SealCheck: $e, MatchCheck: $e}'
  done | jq -s . >"$SECRET/personnel-keys.json"
}

step_material() {
  cd "$SITE"
  local f
  make_material; make_keys
  expect_fail '业务资料没放好就启动' '没放好' bash "$ROOT/up.cmd"
  for f in scope-catalog verified-people init-key; do sudo install -o 10001 -g 10001 -m 600 "$ROOT/$f.json" "config/$f.json"; done
  sudo install -o 10001 -g 10001 -m 600 "$SECRET/personnel-keys.json" keys/personnel-keys.json
  # 登记密钥校验值，命令要用 /app/server，口令从管道给。
  printf '%s\n' "$(secret admin)" | compose run --rm --no-deps -T -e PLAT_PER_CONFIG_FILE=/etc/hrm/init-key.json \
    --entrypoint /app/server ops personnel-config >"$ROOT/init-key.out"
  same '登记密钥校验值' "$(wc -w <<<"$KEY_ITEMS")" "$(jq .initialized "$ROOT/init-key.out")"
  sudo rm -- config/init-key.json
}

step_purge() {
  cd "$SITE"
  expect_fail '没启用时核对清除记录' '还没有启用' ./purge.sh check
  ./purge.sh init
  expect_fail '重复启用到期清除' '已经启用过' ./purge.sh init
}

# ---- 7. 启动后端和网页 ----

# inside：不经过网关，直接访问网页容器。
inside() { printf 'http://%s:8080' "$WEB_IP"; }

# wait_web：等网页容器的自检变成健康，最多 2 分钟。
wait_web() {
  timeout 120 bash -c "until [ \"\$(docker inspect --format '{{.State.Health.Status}}' $(compose ps -q web))\" = healthy ]; do sleep 2; done"
}

# start_site：启动后端和网页。试用站换成 trial.sh。
start_site() { bash "$ROOT/up.cmd"; }

# check_sdk：飞书脚本地址要真的写进了页面脚本，清单里也要写明。少了它，员工在飞书里只能用口令登录。
check_sdk() {
  same '清单里的飞书脚本' yes "$(sed -n 's/^feishu_sdk=//p' "$RELEASE/release.txt")"
  local found
  found=$(docker run --rm --network none --entrypoint grep "$(site_image web)" -rlF -- "${FEISHU_SDK_URL:?}" /srv) || true
  case "$found" in *.js*) ;; *) fail '页面脚本里没有飞书脚本地址' ;; esac
  say "页面脚本里有飞书脚本地址：$FEISHU_SDK_URL"
}

step_up() {
  cd "$SITE"
  start_site
  check_sdk
  same '后端日志里的到期清除' 1 "$(compose logs app 2>&1 | grep -c PER_PURGE_ENABLED)"
  same '密钥文件可用' 0 "$(compose logs app 2>&1 | grep -c PER_KEYS_REJECTED || true)"
  check_login "$(inside)"
  # 停止等待：后端和网页都要正常退出，不能被强行结束。
  compose stop web app >/dev/null 2>&1
  same '正常停止的退出码' '0 0' "$(docker inspect --format '{{.State.ExitCode}}' "$(compose ps -a -q app)" "$(compose ps -a -q web)" | xargs)"
  compose start app web >/dev/null 2>&1
  wait_web
  check_login "$(inside)"
}

# ---- 7a. 虚构资料只能进试用站 ----

# step_seed：正式站两条命令都要拒绝，也不能留下任何文件。
step_seed() {
  cd "$SITE"
  local mode
  for mode in prepare seed; do expect_fail "正式站放虚构资料 $mode" '这是正式站，不能放虚构资料' sudo ./trial-seed/data.sh "$mode"; done
  [ ! -e trial ] || fail '被拒绝后留下了文件'
}

# check_seeded：更新、恢复以后，虚构资料要还能看。正式站没有这些资料。
check_seeded() { :; }

# ---- 8. 对外开放：只动自己的一个站点文件 ----

# watch_other：在后台一直访问别的站点，任何一次失败都记下来。
watch_other() {
  while [ ! -e "$ROOT/watch.stop" ]; do
    curl -fsS -o /dev/null --max-time 5 "$OTHER" || echo miss >>"$ROOT/watch.miss"
    echo hit >>"$ROOT/watch.hit"
    sleep 0.2
  done
}

gateway() { sudo ./gateway.sh "$@"; }

# refuse_gateway：该拒绝的几种情况都要真的拒绝。
refuse_gateway() {
  local real
  expect_fail '没写重载就放站点' '没有写 --reload' sudo ./gateway.sh publish
  expect_fail '没得到答复就放站点' '先通知网关负责人' sudo ./gateway.sh publish --reload --peer-confirmed 好
  # 网关重建后地址变了，配置没改时要停下说明原因。
  real=$(sed -n 's/^GATEWAY_PROXY_IP=//p' compose.env)
  set_line compose.env GATEWAY_PROXY_IP 172.31.240.3
  expect_fail '网关地址和配置不一致时检查' '网关可能重建过' sudo ./gateway.sh check
  expect_fail '网关地址和配置不一致时更新' '网关可能重建过' bash "$ROOT/up.cmd"
  set_line compose.env GATEWAY_PROXY_IP "$real"
  # 有人改了网关文件还没重载时，不能替他上线。
  printf '# 别人改到一半\nhalf.example.net {\n\trespond 200\n}\n' | sudo tee "$GATEWAY/sites/half.caddy" >/dev/null
  expect_fail '别人改到一半时检查' '还没重载' sudo ./gateway.sh check
  sudo rm -- "$GATEWAY/sites/half.caddy"
}

# check_outside：从网关外面看，页面能打开，自检地址看不到。
check_outside() {
  local path
  same '打开登录页' 200 "$(status "https://$DOMAIN/")"
  for path in /readyz /healthz /web-health; do same "外面访问 $path" 404 "$(status "https://$DOMAIN$path")"; done
  same '网页容器也不转发 /readyz' 404 "$(status "$(inside)/readyz")"
  curl -fsS "https://$DOMAIN/" | grep '<title>' >/dev/null || fail '登录页内容不对'
  check_login "https://$DOMAIN"
}

# post_size 网址 字节数：发一份指定大小的正文，输出状态码和对方收到的字节数。被拦下时只有状态码。
post_size() {
  head -c "$2" /dev/zero >"$ROOT/body.bin"
  curl -sS -k --resolve "limits.example.net:443:172.31.242.40" -o "$ROOT/body.out" -w '%{http_code}' --data-binary "@$ROOT/body.bin" \
    "https://limits.example.net/admin/v1/$1" || printf 断开
  if grep -Eqx '[0-9]{1,12}' "$ROOT/body.out" 2>/dev/null; then printf ' %s' "$(cat "$ROOT/body.out")"; fi
}

# check_limits：只测网关这一层的大小限制。另起一个同版本的网关，后面接一个什么都收的程序，网页容器和后端不参与。
check_limits() {
  local photo=enterprise-personnel-opening/preview identity=enterprise-personnel-profile/identity
  {
    printf '{\n\tlocal_certs\n}\n'
    sed -e 's#__HRM_DOMAIN__#limits.example.net#g' -e 's#__GATEWAY_WEB_IP__#172.31.242.1#g' hrm.caddy.template
  } >"$GATEWAY/limits.caddy"
  python3 -I "$CHECK_DIR/sink.py" 172.31.242.1 & local sink=$!
  docker run -d --name check-limits --network check-clients --ip 172.31.242.40 -v "$GATEWAY/limits.caddy:/etc/caddy/Caddyfile:ro" "$GATEWAY_IMAGE" >/dev/null
  # 网关刚启动，头一两次连不上是正常的。连上以后要先看到后面那个程序的回答，才开始测大小。
  same '单独的网关已启动' ready "$(curl -fsS -k --retry 20 --retry-all-errors --retry-delay 1 --resolve limits.example.net:443:172.31.242.40 https://limits.example.net/ 2>/dev/null)"
  # 每一组各试一次刚好放行的和刚好超过的。
  same '网关放行普通接口 120 KB' '200 120000' "$(post_size hcm/accounts 120000)"
  same '网关拦下普通接口 140 KB' 413 "$(post_size hcm/accounts 140000)"
  same '网关放行名单 31 MB' '200 31000000' "$(post_size "$photo" 31000000)"
  same '网关拦下名单 33 MB' 413 "$(post_size "$photo" 33000000)"
  same '网关放行身份资料 56 MB' '200 56000000' "$(post_size "$identity" 56000000)"
  same '网关拦下身份资料 58 MB' 413 "$(post_size "$identity" 58000000)"
  docker rm -f check-limits >/dev/null; kill "$sink"
}

step_gateway() {
  cd "$SITE"
  check_limits
  gateway check; refuse_gateway; check_other '几次拒绝'
  rm -f -- "$ROOT"/watch.*; watch_other & local watcher=$!
  gateway publish --reload --peer-confirmed '演练负责人 刚刚答复'
  check_other '放置 HRM 站点'; check_outside
  gateway check
  gateway withdraw --reload --peer-confirmed '演练负责人 刚刚答复'
  check_other '撤下 HRM 站点'
  if curl -fsS -o /dev/null --max-time 5 "https://$DOMAIN/" 2>/dev/null; then fail '撤下后 HRM 仍能打开'; fi
  gateway publish --reload --peer-confirmed '演练负责人 刚刚答复'
  check_other '再次放置'; check_outside
  touch "$ROOT/watch.stop"; wait "$watcher"
  # 三次重载期间别的站点一次都不能失败。站点目录里也不能多出别的文件。
  [ ! -e "$ROOT/watch.miss" ] || fail "重载期间别的站点有 $(wc -l <"$ROOT/watch.miss") 次打不开"
  say "重载期间访问别的站点 $(wc -l <"$ROOT/watch.hit") 次，全部成功"
  case "$STAGE" in production) set -- hrm.caddy ;; *) set -- hrm-trial.caddy ;; esac
  same '站点目录里的文件' "$1 other.caddy" "$(sudo ls -A "$GATEWAY/sites" | xargs)"
}

# ---- 9. 登录次数限制，在网关后面再核对一次 ----

# try_login 来源地址 [附加请求头]：从指定地址经网关用错的口令登录，输出状态码。
try_login() {
  local body
  body=$(jq -cn --arg p "$(openssl rand -base64 32)" '{username: "check_nobody", password: $p, grant_type: "password"}')
  docker run --rm --network check-clients --ip "$1" --add-host "$DOMAIN:$(client_gateway)" "$GATEWAY_IMAGE" \
    wget -S -q -O /dev/null --no-check-certificate --header 'Content-Type: application/json' ${2:+--header "$2"} \
    --post-data "$body" "https://$DOMAIN/admin/v1/login" 2>&1 | sed -n 's/.*HTTP\/1.1 \([0-9]*\).*/\1/p' | head -n 1 || true
}

client_gateway() { docker inspect --format '{{(index .NetworkSettings.Networks "check-clients").IPAddress}}' check-gateway; }

step_throttle() {
  cd "$SITE"
  local n
  # 同一账号加同一来源，15 分钟内最多错 10 次。
  for n in $(seq 1 10); do same "来源甲第 $n 次输错" 401 "$(try_login 172.31.242.50)" >/dev/null; done
  same '来源甲第 11 次' 429 "$(try_login 172.31.242.50)"
  same '来源甲伪造来源地址' 429 "$(try_login 172.31.242.50 'X-Forwarded-For: 203.0.113.9')"
  same '来源乙不受影响' 401 "$(try_login 172.31.242.51)"
}

# 飞书设置只在试用站那一台走，正式站用的是同一份脚本。
step_feishu() { say '飞书设置在试用站那一台核对'; }

. "$CHECK_DIR/later.sh"
# 试用站的安装步骤换成 trial.sh，演练的就是上线时用的那一份。
if [ "$STAGE" = trial ]; then . "$CHECK_DIR/unattended.sh"; fi

# 每一步记下用时，最后汇总成表。
name=${1:?缺少步骤名称}
declare -F "step_$name" >/dev/null || fail "没有这一步：$name"
mkdir -p "$ROOT" "$SECRET"
started=$SECONDS
"step_$name"
printf '%s|%s\n' "$name" "$((SECONDS - started))" >>"$ROOT/timings.txt"
say "$name 通过，用时 $((SECONDS - started)) 秒"
