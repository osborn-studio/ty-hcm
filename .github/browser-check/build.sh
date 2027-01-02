#!/bin/bash
# 在检查机上编译一次，产物分发给各台机器。用法：build.sh server｜page 产物目录
set -euo pipefail
mkdir -p "${2:?请给出产物目录}"
export CHECK_TOOLS; CHECK_TOOLS=$(cd "$2" && pwd -P)
source "$(dirname "$0")/lib.sh"

# 后端四个程序：人事造数服务、组织平台造数服务、人工预览造数、正式后端。编译映射沿用仓库自己的脚本。
server() {
  # 与仓库约定的编译开关一致。去掉调试符号，只为传得快。
  export GOEXPERIMENT=jsonv2 GOTOOLCHAIN=local CGO_ENABLED=0 GOWORK=off GOFLAGS=-ldflags=-s
  local work bin=$CHECK_TOOLS/bin
  work=$(mktemp -d); mkdir -p "$bin" "$work/personnel" "$work/manual" "$work/platform"
  (cd "$backend" && go mod download)
  personnel "$work/personnel" browser "$bin/personnel"
  personnel "$work/manual" manual "$bin/manual"
  (cd "$backend" && go build -mod=readonly -overlay="$work/manual/overlay.json" -o "$bin/admin" ./app/admin/service/cmd/server)
  platform "$work/platform" "$bin/platform"
  ls -l "$bin"
  tar -cf "$CHECK_TOOLS/server.tar" -C "$CHECK_TOOLS" bin
}

# 用 run.sh 里的编译函数编译人事程序。它按自己的位置推算目录，所以读入改好目录的副本。参数：临时目录 方式 输出文件
personnel() (
  root=$1
  export TMPDIR=$1
  sed -e 's#^source .*env\.sh.*#:#' -e "s#^frontend=.*#frontend=$frontend#" -e "s#^backend=.*#backend=$backend#" \
    -e "s#^folder=.*#folder=$frontend/e2e/personnel#" "$frontend/e2e/personnel/run.sh" >"$1/run.sh"
  source "$1/run.sh"
  compile "$2"
  mv "$root/server" "$3"
)

# 组织平台的造数程序临时并入后端目录编译，仓库里不新增文件。参数：临时目录 输出文件
platform() {
  local path=app/admin/service/internal/localdb file list=''
  for file in "$checkHome"/seed/*.go; do list+=",\"$backend/$path/other_$(basename "$file")\":\"$file\""; done
  printf '{"Replace":{%s}}' "${list#,}" >"$1/overlay.json"
  (cd "$backend" && go test -mod=readonly -tags uxacceptance -vet=off -overlay="$1/overlay.json" -c -o "$2" "./$path")
}

# 页面按部署时的参数做正式构建，密钥先写占位值。再把浏览器工具单独打包，各台机器不用重新安装依赖。
page() {
  # 构建要用真正的包管理器，绕开只会启动测试的同名小脚本。
  export PATH=${PATH#"$checkHome/shim:"}
  cd "$frontend"
  pnpm install --frozen-lockfile --ignore-scripts
  pnpm -r run stub --if-present
  VITE_GLOB_API_URL=/ VITE_AES_KEY=$pageKey NODE_OPTIONS=--max-old-space-size=6144 pnpm -F '@vben/web-antd...' run build
  test -s apps/admin/dist/index.html
  grep -rqF "$pageKey" apps/admin/dist
  tar -cf "$CHECK_TOOLS/page.tar" -C apps/admin dist
  local parts
  parts=$(find node_modules/.pnpm -maxdepth 1 \( -name '@playwright+test@*' -o -name 'playwright@*' -o -name 'playwright-core@*' \))
  # 名称里没有空格，按空白拆开即可。
  tar -cf "$CHECK_TOOLS/browser.tar" $parts node_modules/@playwright node_modules/playwright node_modules/.bin/playwright
  du -sh "$CHECK_TOOLS"/*
}

case "$1" in
  server) server ;;
  page) page ;;
  *) echo '用法：build.sh server｜page 产物目录' >&2; exit 2 ;;
esac
