#!/usr/bin/env bash
# load-images.sh：把构建好的三个镜像导入这台机器，并给出接下来要执行的整行命令。
#
# 用法：./load-images.sh <成品目录>
# 成品目录就是从 GitHub Actions 下载并解开的那一份，里面有 release.txt 和 hrm-images.tar.zst。
# 只导入镜像，不启动、不停止任何容器，也不删除旧镜像。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

[ $# = 1 ] && [ -d "$1" ] || die '用法：load-images.sh <成品目录>'
SOURCE=$1
LIST=$SOURCE/release.txt

# item 名称：从清单取一项，缺了或重复就停。
item() { env_get "$1" "$LIST" || die "release.txt 里 $1 缺失或重复。"; }

# check_archive：压缩包的内容必须和清单一致，传输中损坏或被换过都会停下。
check_archive() {
  local want
  want=$(item images_sha256); match 压缩包校验值 "$want" '^[0-9a-f]{64}$'
  [ "$(sha256sum "$SOURCE/hrm-images.tar.zst" | cut -d' ' -f1)" = "$want" ] || die '镜像压缩包和清单不一致，重新下载后再试。'
}

# loaded 用途：导入后按名称找到编号，再和清单核对。
# 不同的 Docker 存储方式会用不同的编号称呼同一个镜像，清单里两种都写了，对上一种就行。
loaded() {
  local id
  id=$(docker image inspect --format '{{.Id}}' "$(item "$1_name")") || die "$1 镜像没有导入成功。"
  match "$1 镜像编号" "$id" "$IMAGE_RE"
  case " $(item "$1_ids") " in *" $id "*) ;; *) die "$1 镜像的编号和清单不一致。" ;; esac
  printf '%s' "$id"
}

need_cmd docker sha256sum awk
[ "$(item format)" = 1 ] || die '不认识这份清单的格式。'
REVISION=$(item revision); match 版本号 "$REVISION" "$REVISION_RE"
check_capacity 6 0
check_archive
docker load --quiet --input "$SOURCE/hrm-images.tar.zst" >/dev/null || die '导入失败。'
APP=$(loaded app); WEB=$(loaded web); DB=$(loaded db)
check_image "$APP" app "$REVISION"
check_image "$WEB" web "$REVISION"

say '三个镜像已导入，没有启动任何容器。'
say '首次部署：填好三个配置文件后执行'
say "  ./deploy.sh prepare --revision $REVISION --app $APP --web $WEB --db $DB"
say '启动或更新：装好结构、放好资料后执行'
say "  ./deploy.sh up --revision $REVISION --app $APP --web $WEB"
