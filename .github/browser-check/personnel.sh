#!/bin/bash
# 跑一组人事用例。参数：组名 结果目录。
# 沿用仓库 e2e/personnel/run.sh 自建空库、后端和页面，只在副本里改读目录、记录器和编译产物。
set -u
source "$(dirname "$0")/lib.sh"
name=$1 out=$2
tsv=$out/per-$name.tsv log=$out/per-$name.log
# 先清掉全部 PER_ 开关，只留本组声明的。
for key in $(compgen -v PER_); do unset "$key"; done
IFS=$'\t' read -r _ round flags rest < <(node "$checkHome/list.mjs" "$frontend" "$name" | sed $'s/\t\t/\t-\t/')
[[ -n ${round:-} ]] || { echo "没有这一组 $name"; exit 2; }
IFS=$'\t' read -ra steps <<<"$rest"
for f in ${flags#-}; do if [[ $f == *=* ]]; then export "PER_$f"; else export "PER_$f=1"; fi; done
export PER_ROUND=$round PER_DB_PORT=$checkDb PER_API_PORT=$checkApi PER_WEB_PORT=$checkWeb TZ=UTC
export PER_ENV_FILE=/dev/null CHECK_TSV=$tsv CHECK_HOME=$checkHome CHECK_GROUP=$name CHECK_OUT=$out CHECK_TESTS=$frontend/e2e
run=$(mktemp /tmp/check-run.XXXXXX)
sed -e "s#^frontend=.*#frontend=$frontend#" -e 's#^source .*env\.sh.*#:#' -e 's#--reporter=./e2e/personnel/round-reporter.ts#--reporter="$CHECK_HOME/reporter.mjs"#' \
  -e 's#--trace=off "\$@"#--trace=off --config="$CHECK_HOME/config.mjs" "$@"#' \
  -e "s#^folder=.*#folder=$frontend/e2e/personnel#" "$frontend/e2e/personnel/run.sh" |
  awk -v f="$checkHome/personnel-patch.sh" '/^# 人工常驻脚本只复用函数/ { while ((getline line < f) > 0) print line } { print }' >"$run"
# 四处都换到了才允许启动，仓库脚本改了写法时在这里停下。
grep -q 'CHECK_HOME/reporter.mjs' "$run" && grep -q 'CHECK_HOME/config.mjs' "$run" && grep -q stages_raw "$run" && grep -q "^folder=$frontend" "$run" ||
  { echo '运行脚本和预期不符，未启动'; exit 2; }
: >"$tsv"
{ echo "开关 ${flags#-}"; bash "$run" --stages "${steps[@]}"; } 2>&1 | tee "$log"
code=${PIPESTATUS[0]}
rm -f "$run"
# 前一阶段没过，后面阶段的用例不冒充跑过，逐条记成没跑到。
done=$(grep -c '^本次阶段 ' "$log" || true); cd "$frontend" || exit 2
export PER_CHECKS=${PER_CHECKS:-}
for step in "${steps[@]:$done}"; do
  [[ $step == signal:* ]] && continue
  file=${step%%:*} pattern=.; [[ $step == *:* ]] && pattern=${step#*:}
  pnpm exec playwright test --list "e2e/personnel-$file.spec.ts" --grep "$pattern" 2>/dev/null |
    sed -nE "s#^ *(.*/)?(personnel-[a-z-]+\.spec\.ts):([0-9]+):[0-9]+ › (.*)#\2	\4	没跑到	0	\2:\3	前一阶段没过#p" >>"$tsv"
done
exit "$code"
