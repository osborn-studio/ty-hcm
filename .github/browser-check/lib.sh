#!/bin/bash
# 各脚本共用的位置、环境和页面服务。只在检查机上用，每台机器同一时间只跑一组，所以端口固定。
checkHome=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
checkRepo=$(cd "$checkHome/../.." && pwd -P)
frontend=$checkRepo/src/frontend/admin/vue-vben
backend=$checkRepo/src/backend
# 编译任务的产物解开后放在这里：bin 是后端和造数程序，dist 是正式构建的页面。
checkTools=${CHECK_TOOLS:?请先设置 CHECK_TOOLS，指向编译产物目录}
# 构建页面时写进去的占位密钥，起页面时换成本组的随机值。正好 16 个字符，满足页面的长度要求。
pageKey=PageKeyToReplace
# 数据库、后端、页面三个端口。组织类用例只认五位端口。
checkDb=61000 checkApi=61001 checkWeb=61002
export LC_ALL=en_US.UTF-8 NO_COLOR=1 CI=1

# 仓库脚本用 pnpm 启动测试，这里换成只会启动测试的小脚本。
export CHECK_FRONTEND=$frontend PATH=$checkHome/shim:$PATH

# 把占位密钥换成本组的随机值。没有换到或者没有换干净都不启动。
pageCopy() {
  local key=$1 dir=$2 file
  [[ $key =~ ^[A-Za-z0-9_+/=-]{16,}$ ]] || { echo '传输密钥格式不对' >&2; return 1; }
  cp -R "$checkTools/dist" "$dir"
  while IFS= read -r file; do sed -i "s#$pageKey#$key#g" "$file"; done < <(grep -rlF "$pageKey" "$dir")
  if grep -rqF "$pageKey" "$dir" || ! grep -rqF "$key" "$dir"; then echo '页面里的密钥没有换好' >&2; return 1; fi
}

# 起页面服务并等它能打开，web_pid 是它的进程。环境清空，页面拿不到数据库和登录口令。
# 参数：页面端口 后端端口 密钥 页面存放目录 日志文件
pageServe() {
  local i
  pageCopy "$3" "$4" || return 1
  env -i PATH="$PATH" node "$checkHome/serve.mjs" "$4" "$1" "$2" >"$5" 2>&1 &
  web_pid=$!
  for ((i=0;i<60;i++)); do
    kill -0 "$web_pid" 2>/dev/null && curl -fsS "http://127.0.0.1:$1" >/dev/null 2>&1 && return
    sleep .5
  done
  echo '页面没有就绪' >&2
  return 1
}
