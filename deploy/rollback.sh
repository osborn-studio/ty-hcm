#!/usr/bin/env bash
# rollback.sh：把程序换回上一个版本。只换镜像，数据库和附件保持现状。
#
# 用法：./rollback.sh --program-only
# 必须写 --program-only，表示知道这不会把数据退回去。数据恢复是另一件事，见 restore.sh。
# 两个版本的数据库结构不同时会拒绝：旧程序读不懂新结构，也不能用旧库覆盖新数据。

. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

[ $# = 1 ] && [ "$1" = --program-only ] || die '用法：rollback.sh --program-only'
PREVIOUS=$HRM_DIR/previous-release.env

need_cmd docker python3 awk stat
load_settings
check_private "$PREVIOUS"
REVISION=$(env_get HRM_REVISION "$PREVIOUS"); match 上一版本号 "$REVISION" "$REVISION_RE"
APP=$(env_get APP_IMAGE "$PREVIOUS")
WEB=$(env_get WEB_IMAGE "$PREVIOUS")
NOW=$(need APP_IMAGE)
check_image "$APP" app "$REVISION"
check_image "$WEB" web "$REVISION"

# 结构指纹缺失也算不同，宁可停下。
TREE=$(image_label "$APP" hrm.schema-tree)
[ -n "$TREE" ] && [ "$TREE" != unknown ] && [ "$TREE" = "$(image_label "$NOW" hrm.schema-tree)" ] ||
  die '上一版的数据库结构和现在不同，不能直接退回。请修好程序再更新。'
[ "$NOW" != "$APP" ] || die '现在运行的就是上一版。'

check_web_ip
acquire_lock
# deploy.sh 会再做一次全部检查、先备份、换镜像、失败时自动换回。
# 这里复用它，避免出现两套切换逻辑。换完后“上一版”会变成刚才的新版，可以再换回来。
exec_rc=0
"$HRM_DIR/deploy.sh" up --revision "$REVISION" --app "$APP" --web "$WEB" || exec_rc=$?
[ "$exec_rc" = 0 ] || die '回滚没有成功，请看上面的说明。'
say "程序已换回 ${REVISION}。数据没有退回。"
