#!/bin/sh
# 在新建的随机测试模式中生成合成样本。正式规模只允许明确选择。
set -eu
umask 077

if [ "$#" -ne 2 ]; then
    printf '%s\n' '用法为 per-0069.sh sample|generate|measure 新建的输出目录路径' >&2
    exit 2
fi
case "$1" in
    sample|generate|measure) ;;
    *) printf '%s\n' '不支持该测量模式' >&2; exit 2 ;;
esac
: "${PLAT_TEST_DSN:?需指定独立回环 plat_test 库}"

# 不读取或覆盖其他轮次的文件。
mkdir -- "$2"
PER_0069_OUTPUT=$(cd -- "$2" && pwd -P)
PER_0069_MODE=$1
export PER_0069_MODE PER_0069_OUTPUT
cd -- "$(dirname -- "$0")/.."
go test -mod=readonly -p=2 -tags=perload,perloadtool -count=1 -timeout=30m -v \
    -run '^TestPER0069Tool$' ./app/admin/service/internal/localdb
test -s "$PER_0069_OUTPUT/hire.xlsx"
