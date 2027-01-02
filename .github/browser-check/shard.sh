#!/bin/bash
# 一台检查机依次跑分到的几组。参数：结果目录 组名…  有一组没过就以失败结束，但后面的组照跑。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd -P)
mkdir -p "$1"
out=$(cd "$1" && pwd -P); shift
others=" $(bash "$here/platform.sh" --list | paste -sd' ' -) "
bad=0
for name in "$@"; do
  echo "::group::$name"
  start=$SECONDS code=0
  # 单组最多 45 分钟，超时按失败算，不拖住后面的组。
  if [[ $others == *" $name "* ]]; then
    timeout -k 120 45m bash "$here/platform.sh" "$name" "$out" 2>&1 | tee "$out/other-$name.log" || code=$?
  else
    timeout -k 120 45m bash "$here/personnel.sh" "$name" "$out" || code=$?
  fi
  echo "::endgroup::"
  echo "$name 退出码 $code 用时 $((SECONDS-start)) 秒"
  printf '%s\t%s\t%s\n' "$name" "$code" "$((SECONDS-start))" >>"$out/done.tsv"
  [[ $code -eq 0 ]] || bad=1
done
exit $bad
