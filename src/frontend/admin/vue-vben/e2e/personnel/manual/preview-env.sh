#!/bin/bash
# 本机预览环境。被 run.sh 读取时只设变量，直接执行时在同一环境里运行后面的命令。
# 只用本机已装的工具，不安装也不下载，缺少工具时停止。
PER_ENV_FILE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/preview-env.sh"
export PER_ENV_FILE
# 虚构数据库、材料、口令和日志都在这里，整个目录可以删除。位置由运行的人指定，没有指定就停下。
export PER_MANUAL_ROOT="${PER_MANUAL_ROOT:?请先设置 PER_MANUAL_ROOT，指向外置盘上名为 ty-hcm-preview 的目录}"
# 下载缓存单独放，不混入其他项目，方便整体撤回。位置同样由运行的人指定。
cache="${PER_CACHE_ROOT:?请先设置 PER_CACHE_ROOT，指向本项目专用的下载缓存目录}"
brew=/opt/homebrew/opt
# 本机 Homebrew 的 Node 22 缺旧版系统库，可用 PER_NODE_BIN 指定另一份 Node 22。
node="${PER_NODE_BIN:-$brew/node@22/bin}"
for tool in "$brew/postgresql@17/bin/postgres" "$node/node" "$brew/go/bin/go"; do
  # 只看文件在不在不够，要确实能启动。
  if ! "$tool" --version >/dev/null 2>&1 && ! "$tool" version >/dev/null 2>&1; then
    echo "本机缺少或无法启动 $tool" >&2
    exit 69
  fi
done

# 另装的 libpq 18 也带 initdb 和 pg_ctl，17 版必须排在前面。
export PATH="$cache/bin:$brew/postgresql@17/bin:$node:$brew/go/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"
export LC_ALL=en_US.UTF-8 NO_PROXY=127.0.0.1,localhost no_proxy=127.0.0.1,localhost
unset NODE_OPTIONS NODE_PATH GOROOT

# 生成代码要用 jsonv2。平时禁止联网取模块，下载那一步单独放开。
export GOEXPERIMENT=jsonv2 GOTOOLCHAIN=local CGO_ENABLED=0 GOWORK=off GOPROXY=off
export GOPATH="$cache/go" GOMODCACHE="$cache/go-mod" GOCACHE="$cache/go-build"
# 模块缓存保持可写，撤回时才能直接删除。
export GOFLAGS=-modcacherw

# 前端包管理器和包都放进专用缓存，不读取本机的 npm 登录信息。
# $cache/bin 里是 corepack 生成的 pnpm 入口，排在 Homebrew 的 pnpm 前面。
export COREPACK_HOME="$cache/corepack" npm_config_userconfig="$cache/npmrc"
export npm_config_store_dir="$cache/pnpm-store" npm_config_cache_dir="$cache/pnpm-cache" npm_config_state_dir="$cache/pnpm-state"

# 给虚构的系统管理员也设上同一份随机口令，用来看组织、岗位和角色页面。
export PER_REPAIR=1

# 直接执行时运行后面的命令。
if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
  if [[ $# -eq 0 ]]; then
    echo '用法 preview-env.sh 命令 [参数]' >&2
    exit 2
  fi
  exec "$@"
fi
