#!/usr/bin/env bash
# 在 Linux 检查机上跑后端全部测试。先编译一次，再按块分给多台机器，每台同时开几个互不相干的临时库。
# 用法：run.sh build 输出目录 ｜ run.sh shard 程序目录 第几台 共几台 结果目录 ｜ run.sh sum 结果目录
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd -P)
backend=$repo/src/backend
# 每块的测试数，以及每台机器同时开的库数。
block=5 lanes=3
export GOEXPERIMENT=jsonv2 GOTOOLCHAIN=local CGO_ENABLED=0 GOWORK=off TZ=UTC LC_ALL=en_US.UTF-8

# 有测试文件的包，按目录排序。testdata 不算。
packages() {
  (cd "$backend" && git ls-files '*_test.go' | xargs -n1 dirname | grep -v testdata | sort -u)
}

# 逐包编译测试程序。文件名用目录名，斜杠换成双下划线。
build() {
  mkdir -p "$1"
  local out dir
  out=$(cd "$1" && pwd -P)
  cd "$backend"
  for dir in $(packages); do
    go test -mod=readonly -ldflags='-s -w' -c -o "$out/${dir//\//__}" "./$dir"
  done
  ls "$out" | wc -l
}

# 列出全部测试，每行一块：包、测试名用竖线连接。
blocks() {
  local bin=$1 file dir
  for file in "$bin"/*; do
    dir=$(basename "$file")
    dir=${dir//__//}
    # 先在包目录里取名，避免程序读不到同目录的样本。
    (cd "$backend/$dir" && "$file" -test.list .) | grep '^Test' | xargs -n "$block" |
      while read -r names; do echo "$dir ${names// /|}"; done
  done
}

# 起一个只用于本轮的临时库，地址写进环境变量。口令随机生成，不输出。
database() {
  local root=$1 port=$2 pass
  mkdir -p "$root"
  pass=$(openssl rand -hex 16)
  (umask 077; printf '%s' "$pass" >"$root/pass")
  initdb -D "$root/data" -U hcm --pwfile="$root/pass" -A scram-sha-256 -E UTF8 --locale=en_US.UTF-8 >"$root/init.log" 2>&1
  pg_ctl -D "$root/data" -l "$root/server.log" -w -o "-p $port -h 127.0.0.1 -k $root -c max_connections=200 -c fsync=off" start >/dev/null
  PGPASSWORD=$pass createdb -h 127.0.0.1 -p "$port" -U hcm plat_test
  PGPASSWORD=$pass createdb -h 127.0.0.1 -p "$port" -U hcm plat_dev
  export PLAT_TEST_DSN="postgres://hcm:$pass@127.0.0.1:$port/plat_test?sslmode=disable"
  # 维护命令的测试要一个可以清空的专用库，没有就跳过。
  export PLAT_MAINT_CLI_DSN="postgres://hcm:$pass@127.0.0.1:$port/plat_dev?sslmode=disable" PLAT_MAINT_CLI_RESET=1
}

# 各通道的库用哪个端口。迁移包里建临时角色的测试只认 55647 或 55488，演示样本那条只认 55488，
# 维护命令和同包其他测试两个都不能用。
ports=(55647 55601 55488)

# 一条通道：自己的库、自己的临时目录，依次领取分给它的块。
lane() {
  local bin=$1 list=$2 out=$3 n=$4 root dir names code id=0
  root=$(mktemp -d)
  database "$root/pg" "${ports[n]}"
  mkdir "$root/tmp"
  export TMPDIR=$root/tmp
  while read -r dir names; do
    id=$((id + 1)) code=0
    (cd "$backend/$dir" && "$bin/${dir//\//__}" -test.run "^($names)\$" -test.timeout 25m -test.v) >"$out/$n-$id.log" 2>&1 || code=$?
    echo "$code $n-$id $dir $names" >>"$out/done.$n"
  done <"$list"
  pg_ctl -D "$root/pg/data" -m fast -w stop >/dev/null
}

# 一台机器：取出属于自己的块，平均分给各条通道。
shard() {
  local bin out index=$2 total=$3 n
  bin=$(cd "$1" && pwd -P)
  mkdir -p "$4"
  out=$(cd "$4" && pwd -P)
  blocks "$bin" | awk -v i="$index" -v t="$total" 'NR % t == i' >"$out/mine"
  echo "共 $(wc -l <"$out/mine") 块"
  # 对端口有要求的几个包放到固定通道，其余平均分。
  awk -v t="$lanes" -v o="$out" '{ n = NR % t; if ($1 ~ /data\/migrations$/) n = 0; if ($1 ~ /cmd\/server$|internal\/localdb$/) n = 1; if (/TestOrgUXIsolationSample/) n = 2; print > (o "/lane." n) }' "$out/mine"
  for ((n = 0; n < lanes; n++)); do
    touch "$out/lane.$n"
    lane "$bin" "$out/lane.$n" "$out" "$n" &
  done
  wait
  sum "$out"
}

# 汇总：每块都要有结果，任何一条失败或没跑完都算不通过。
sum() {
  local out=$1 want got
  want=$(wc -l <"$out/mine") got=$(cat "$out"/done.* 2>/dev/null | wc -l)
  echo "跑完 $got 块，应有 $want 块"
  echo "通过 $(cat "$out"/*.log | grep -cE '^--- PASS' || true) 失败 $(cat "$out"/*.log | grep -cE '^--- FAIL' || true) 跳过 $(cat "$out"/*.log | grep -cE '^--- SKIP' || true)"
  grep -hE '^--- (FAIL|SKIP)|^panic' "$out"/*.log || true
  [[ $want -eq $got ]] && ! grep -qvE '^0 ' "$out"/done.*
}

"$@"
