#!/bin/bash
# 给一台检查机装数据库和中文字体，再解开编译产物。浏览器用机器自带的正式版。
set -euo pipefail
source "$(dirname "$0")/lib.sh"
# 正式环境用第 17 版数据库，检查机自带的是旧版。没有中文字体时排版会不同。
sudo install -d /usr/share/postgresql-common/pgdg
sudo curl -fsSo /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc https://www.postgresql.org/media/keys/ACCC4CF8.asc
echo "deb [signed-by=/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc] https://apt.postgresql.org/pub/repos/apt $(lsb_release -cs)-pgdg main" |
  sudo tee /etc/apt/sources.list.d/pgdg.list >/dev/null
sudo apt-get update -q
sudo apt-get install -yq postgresql-17 lsof fonts-noto-cjk
sudo systemctl stop postgresql || true
sudo locale-gen en_US.UTF-8
echo /usr/lib/postgresql/17/bin >>"$GITHUB_PATH"
# 打包时保留了可执行标记和链接，直接解开。已经装好完整依赖的机器不覆盖。
tar -xf "$checkTools/server.tar" -C "$checkTools"
tar -xf "$checkTools/page.tar" -C "$checkTools"
if [[ ! -d $frontend/node_modules ]]; then tar -xf "$checkTools/browser.tar" -C "$frontend"; fi
/usr/lib/postgresql/17/bin/postgres --version
google-chrome --version
fc-match sans-serif:lang=zh-cn
