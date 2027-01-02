#!/usr/bin/env bash
# roster.sh：把后端测试放进和正式环境限额相同的容器，实测一份接近 20 MB 的名单要多少内存。
# 只在 GitHub 的临时机器上用。结果写进运行页面。

set -Eeuo pipefail
REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)
OUT=${RUNNER_TEMP:?}/roster
PACKAGE=app/admin/service/internal/server

# image_arg 名称：镜像版本只在 Dockerfile 里写一次，这里直接取用。
image_arg() { sed -n "s/^ARG $1=//p" "$REPO/deploy/Dockerfile"; }

# limit 名称：限额取自正式编排，改了编排这里跟着变。
limit() { awk -v k="$1" '/^  app:/ { on = 1 } /^  web:/ { on = 0 } on && $1 == k ":" { print $2; exit }' "$REPO/deploy/compose.yaml"; }

mkdir -p "$OUT"
docker run --rm -v "$REPO/src/backend:/src:ro" -v "$OUT:/out" -w /src -e GOEXPERIMENT=jsonv2 -e CGO_ENABLED=0 \
  -e GOWORK=off -e GOTOOLCHAIN=local "$(image_arg GO_IMAGE)" go test -c -mod=readonly -o /out/server.test "./$PACKAGE"

pass=$(openssl rand -hex 24); echo "::add-mask::$pass"
POSTGRES_PASSWORD=$pass docker run -d --name roster-db -e POSTGRES_PASSWORD -e POSTGRES_DB=plat_test "$(image_arg DB_IMAGE)" >/dev/null
timeout 90 bash -c 'until docker exec roster-db pg_isready -q -h 127.0.0.1 -U postgres -d plat_test; do sleep 1; done'

# 和后端容器一样的内存上限和 Go 内存目标，不给交换空间。
memory=$(limit mem_limit); target=$(limit GOMEMLIMIT)
echo "内存上限 $memory，Go 内存目标 $target"
PLAT_TEST_DSN="postgres://postgres:$pass@127.0.0.1:5432/plat_test?sslmode=disable" \
  docker run --name roster --network container:roster-db --memory "$memory" --memory-swap "$memory" --cpus 1 \
  -e PLAT_TEST_DSN -e PLAT_TEST_MEMORY=1 -e "GOMEMLIMIT=$target" -v "$REPO/src/backend:/src:ro" -v "$OUT:/out:ro" \
  -w "/src/$PACKAGE" "$(image_arg RUN_IMAGE)" /out/server.test -test.run '^TestOpeningMemory$' -test.v | tee "$OUT/roster.txt"
grep -q '^--- PASS: TestOpeningMemory' "$OUT/roster.txt"

{
  printf '### 后端办大名单的内存（上限 %s）\n\n| 情形 | 峰值 MB |\n| --- | --- |\n' "$memory"
  sed -n 's/.*内存峰值 \(.*\) \([0-9]*\)$/\1 \2/p' "$OUT/roster.txt" | awk '{ printf "| %s | %d |\n", $1, $2 / 1048576 }'
} | tee -a "${GITHUB_STEP_SUMMARY:?}"
