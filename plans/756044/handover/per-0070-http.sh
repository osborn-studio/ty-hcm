#!/bin/bash
# 从当前检出构建；仅适用于这次批准的 macOS 回环端口。Go、PostgreSQL 17 需已在 PATH。
set -euo pipefail
umask 077
cd "$(dirname "$0")/../../../src/backend"
export TZ=UTC GOFLAGS=-p=3
# 清空继承的业务配置，材料和数据库仅使用本次合成夹具。
for setting in "${!PLAT_@}"; do
    unset "$setting"
done
if [[ $(uname -s) != Darwin ]] || /usr/sbin/lsof -nP -iTCP:55529 -iTCP:55530 -sTCP:LISTEN; then
    echo '平台或分配端口不符，未启动验收。' >&2
    exit 1
fi

# 每轮只清理自己在私有临时目录里创建的簇。停库失败时保留目录。
root=$(mktemp -d /private/tmp/per756044-0070.XXXXXXXX)
export PER_LAB_DATA="$root/db" PER_LAB_BIN="$root/admin" PLAT_DIRECTORY_PORT=55530
finish_personnel_lab() {
    if [[ -f "$PER_LAB_DATA/postmaster.pid" ]]; then
        pg_ctl -D "$PER_LAB_DATA" -m fast -w stop || return 1
    fi
    rm -rf -- "$root"
}
trap finish_personnel_lab EXIT
trap 'exit 1' INT TERM HUP

# 凭据由本次进程生成。先核对数据库监听 PID，再建两个仅含合成数据的库。
export PGPASSWORD
PGPASSWORD=$(openssl rand -hex 24)
initdb -D "$PER_LAB_DATA" -U perlab -A scram-sha-256 --pwfile=<(printf '%s\n' "$PGPASSWORD") -E UTF8 --locale=C >"$root/init.log"
pg_ctl -D "$PER_LAB_DATA" -l "$root/pg.log" -o "-h 127.0.0.1 -p 55529 -k $root" -w start
/usr/sbin/lsof -nP -a -p "$(head -1 "$PER_LAB_DATA/postmaster.pid")" -iTCP@127.0.0.1:55529 -sTCP:LISTEN
for db in plat_test plat_dev; do
    createdb -w -h 127.0.0.1 -p 55529 -U perlab "$db"
    psql -X -w -v ON_ERROR_STOP=1 -h 127.0.0.1 -p 55529 -U perlab "$db" -c 'CREATE EXTENSION btree_gist'
done

# OpenTest 准备一次性模式，正式进程仅连接恢复后的开发库。
export PLAT_TEST_DSN="postgres://perlab:${PGPASSWORD}@127.0.0.1:55529/plat_test?sslmode=disable"
export PLAT_DSN="postgres://perlab:${PGPASSWORD}@127.0.0.1:55529/plat_dev?sslmode=disable"
unset PGPASSWORD
go build -mod=readonly -o "$PER_LAB_BIN" ./app/admin/service/cmd/server
case "${1:-all}" in
    all) expected=10; suite='TestPER0072(Contract|Samples)|TestPER0070(Movement|Roster|Entries|Visible|Imports)|TestPER0066Bindings|TestPERContractRoutes|TestPER0018Disabled17' ;;
    http) expected=5; suite='TestPER0070(Movement|Roster|Entries|Visible|Imports)' ;;
    imports) expected=4; suite='TestPER0070Imports|TestPER0057FormalIntake|TestPER0059SameNameReorder|TestPER0060ReturnGroup' ;;
    *) echo '仅支持 all、http 或 imports' >&2; exit 1 ;;
esac
go test -tags perlive -mod=readonly -count=1 -v -timeout=30m -run "^($suite)$" ./app/admin/service/internal/server >"$root/check.log" 2>&1 || {
    grep -E '(^[[:space:]]*--- FAIL:|^FAIL|^# |[.]go:[[:digit:]]+:[[:digit:]]+:)' "$root/check.log" >&2
    exit 1
}
# 只有实际命中且没有跳过才交付，日志不保留请求和响应。
grep -E '^--- PASS: |^ok[[:space:]]' "$root/check.log"
if grep -q -- '--- SKIP:' "$root/check.log"; then exit 1; fi
[[ $(grep -c '^--- PASS: TestPER' "$root/check.log") == "$expected" ]]
