#!/usr/bin/env bash
# data.sh：给试用站放虚构资料。正式站一律拒绝。不等人输入，断了再执行同一条命令就接着办。
#
# 这个文件夹放在部署目录里，名字叫 trial-seed。在部署目录里用 root 执行
#   ./trial-seed/data.sh prepare   开通企业以后、第一次启动以前：放好业务资料文件和密钥，登记密钥校验值
#   ./trial-seed/data.sh seed      后端和网页启动以后：建门店、人员、授权、规则、在职名单和入职单
# 退出码：0 做完了；75 时间到了先停下，再执行一次；其他是没有办成，屏幕上写着停在哪一步。
#
# 默认读 trial.sh 留下的文件。放在别处时用环境变量指定
#   HRM_TRIAL_OPENING          开通企业用的申请，默认 trial/request.json
#   HRM_TRIAL_RECEIPT          开通企业时输出的结果，默认 trial/company.json
#   HRM_TRIAL_ADMIN_PASSWORD   首位管理员的口令，默认 secret/admin
#   HRM_TRIAL_STATE            造数自己的记录、账号清单和出错内容，默认 trial/seed
#   HRM_TRIAL_LIMIT            一次最多办多少秒，默认 240

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
. "$HERE/../lib.sh"

MODE=${1:-}
case "$MODE" in prepare | seed | rule) ;; *) die '用法：data.sh prepare 或 data.sh seed' ;; esac

STATE=${HRM_TRIAL_STATE:-$HRM_DIR/trial/seed}

# only_trial：环境类别、名称和库标记都要是试用站，有一样不对就停。
only_trial() {
  [ "$(id -u)" = 0 ] || die '要用 root 执行，才能把文件交给后端。'
  load_settings
  [ "$HRM_STAGE" = trial ] || die '这是正式站，不能放虚构资料。'
  [ -n "$(dc ps -q db)" ] || die '数据库没有运行，先执行 deploy.sh prepare。'
  [ "$(db_psql "$HRM_DB_NAME" <<<"SELECT current_setting('plat.mark', true);")" = trial ] || die '库标记不是试用站，可能连错了库。'
}

# run_rule：执行一条规则命令。口令从标准输入来，内容在 config/trial-rule.json。只给 seed.py 调用。
run_rule() {
  load_settings
  [ "$HRM_STAGE" = trial ] || die '这是正式站，不能放虚构资料。'
  dc run --rm --no-deps -T -e PLAT_PER_CONFIG_FILE=/etc/hrm/trial-rule.json --entrypoint /app/server ops personnel-config
}

# check_places：目录归后端账号，app.env 已打开组织资料核准这一项。
check_places() {
  local f
  for f in config keys; do [ "$(stat -c %u "$HRM_DIR/$f")" = 10001 ] || die "$f 目录要归 10001 所有。"; done
  [ "$(env_get PLAT_ORG_APPROVAL_FILE "$HRM_DIR/app.env" || true)" = /etc/hrm/org-approvals.json ] ||
    die 'app.env 里要打开 PLAT_ORG_APPROVAL_FILE 这一行，去掉行首的 # 和空格，再执行一次。'
}

# run_python 步骤：设置只从环境变量给，不出现在命令行里。
run_python() {
  local address key
  address=$(need FRONT_WEB_IP); key=$(need HRM_LOGIN_KEY)
  TRIAL_STAGE=$HRM_STAGE TRIAL_URL="http://$address:8080" TRIAL_LOGIN_KEY=$key TRIAL_TOOL=$HERE/data.sh \
    TRIAL_CONFIG=$HRM_DIR/config TRIAL_KEYS=$HRM_DIR/keys TRIAL_STATE=$STATE TRIAL_LIMIT=${HRM_TRIAL_LIMIT:-240} \
    TRIAL_OPENING=${HRM_TRIAL_OPENING:-$HRM_DIR/trial/request.json} TRIAL_RECEIPT=${HRM_TRIAL_RECEIPT:-$HRM_DIR/trial/company.json} \
    TRIAL_ADMIN_PASSWORD=${HRM_TRIAL_ADMIN_PASSWORD:-$HRM_DIR/secret/admin} python3 -B "$HERE/seed.py" "$1"
}

# take_lock：和部署脚本用同一把锁。上次被强行结束时锁会留下，记录的进程已经不在了，才删掉它。
take_lock() {
  local pid
  if [ "${HRM_LOCK_HELD:-0}" != 1 ] && [ -d "$LOCK_DIR" ]; then
    pid=$(cut -d' ' -f1 "$LOCK_DIR/owner" 2>/dev/null) || pid=''
    if [[ $pid =~ ^[0-9]+$ ]] && kill -0 "$pid" 2>/dev/null; then die '另一个操作正在进行，等它结束再执行。'; fi
    rm -f -- "$LOCK_DIR/owner"; rmdir -- "$LOCK_DIR"
  fi
  acquire_lock
}

# finish 退出码：75 不算失败，但也不能当作做完。
finish() {
  case "$1" in
    0) ;;
    75) exit 75 ;;
    *) die "没有做完。查清原因后再执行同一条命令，会从停下的地方接着办。详细内容在 $STATE/last-error.txt。" ;;
  esac
}

prepare() {
  local code=0 running=''
  # 正常情况下这时还没启动。已经启动又是第一次登记密钥的，办完要重启才认得。
  grep -q '"init-key"' "$STATE/state.json" 2>/dev/null || running=$(dc ps -q app)
  run_python prepare || code=$?
  finish "$code"
  if [ -n "$running" ]; then
    dc up -d --force-recreate --no-deps app >/dev/null 2>&1
    wait_healthy app 180 || die '后端重启后没有变健康。查看：docker compose --env-file compose.env logs --tail 50 app'
  fi
  say '业务资料和密钥已放好。下一步执行 deploy.sh up，启动后再执行 ./trial-seed/data.sh seed。'
}

seed() {
  local code=0 name
  for name in app web; do [ -n "$(dc ps -q "$name")" ] || die '后端或网页没有运行，先执行 deploy.sh up。'; done
  wait_healthy app 120 && wait_healthy web 60 || die '后端或网页不健康，先查清原因。'
  run_python seed || code=$?
  finish "$code"
  say "虚构资料已全部放好。账号和口令在 $STATE/accounts.txt，只有 root 能看。"
}

if [ "$MODE" = rule ]; then run_rule; exit; fi
need_cmd docker python3 openssl stat awk install
only_trial
check_places
take_lock
install -d -m 700 "$STATE"
"$MODE"
