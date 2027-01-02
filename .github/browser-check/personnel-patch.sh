# ---- 以下由 personnel.sh 插入，只在副本里生效 ----
source "$CHECK_HOME/lib.sh"
eval "$(declare -f cleanup | sed '1s/^cleanup/cleanup_raw/')"
eval "$(declare -f stages | sed '1s/^stages/stages_raw/')"
# 各组后端完全相同，直接用编译任务的产物。
compile() {
  ln -s "$checkTools/bin/personnel" "$root/server"
}
# 一次性数据库不需要断电保护，关掉落盘等待，造数更快。
startPostgres() {
  pg_ctl -D "$root/db" -l "$root/db.log" -w start \
    -o "-h $PGHOST -k $root -p $PGPORT -c fsync=off -c synchronous_commit=off -c full_page_writes=off" >/dev/null
}
# 页面用正式构建的产物，不在每台机器上重新编译。
vite() {
  echo "计时 造数完成 $SECONDS 秒"
  pageServe "$PER_WEB_PORT" "$PLAT_DIRECTORY_PORT" "$VITE_AES_KEY" "$root/page" "$root/web.log" || return 1
  unset VITE_AES_KEY
  cd "$frontend"
  echo "计时 页面就绪 $SECONDS 秒"
}
# 清理前把失败截图收进结果，再报出后端中途停止的源码位置。
cleanup() {
  if [[ -n $(find "$root/results" -name '*.png' 2>/dev/null | head -1) ]]; then
    mv "$root/results" "$CHECK_OUT/fail-$CHECK_GROUP"
    grep '^请求 ' "$root/web.log" >"$CHECK_OUT/fail-$CHECK_GROUP/requests.txt" || true
  fi
  if [[ -f $root/api.log ]] && grep -qE '^ *--- FAIL|^panic' "$root/api.log"; then
    echo "隔离后端中途停止于 $(grep -Eo '[a-zA-Z0-9_]+\.go:[0-9]+' "$root/api.log" | tail -4 | tr '\n' ' ')"
  fi
  cleanup_raw
  if [[ -f $root/db/postmaster.pid ]]; then echo "数据库没有停下 $root"; else rm -rf "$root"; fi
  echo "计时 收尾 $SECONDS 秒"
}
# signal:名称 只推进隔离环境的业务日。其余阶段照原规则，前一阶段没过就停。
stages() {
  local step
  for step in "$@"; do
    if [[ $step == signal:* ]]; then
      rm -f "$root/round.done"; printf '%s' "${step#signal:}" >"$root/round.tmp"; mv "$root/round.tmp" "$root/round.in"
      for ((i=0;i<300;i++)); do [[ -f $root/round.done ]] && break; sleep .1; done
      [[ -f $root/round.done ]] || { echo "业务日没有推进到 ${step#signal:}"; return 1; }
      echo "本次阶段 $step"; continue
    fi
    stages_raw "$step" || return 1
  done
}
