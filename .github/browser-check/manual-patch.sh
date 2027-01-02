# ---- 以下由 platform.sh 插入，只在副本里生效 ----
source "$CHECK_HOME/lib.sh"
# 直接用编译任务的产物，不在这台机器上重新编译。
build() {
  ln -s "$checkTools/bin/manual" "$root/server"
  seed
  ln -s "$checkTools/bin/admin" "$root/admin"
}
# 页面用正式构建的产物。
vite() {
  pageServe "$PER_WEB_PORT" "$PLAT_DIRECTORY_PORT" "$VITE_AES_KEY" "$root/page" "$root/web.log"
}
