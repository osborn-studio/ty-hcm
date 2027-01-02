#!/bin/bash
# 给一个提交号，生成快照、推到检查分支并触发。用法：trigger.sh 提交号 [组名…]，不写组名就跑全部。
# 快照只有一层，父提交是已经公开的基线，本机历史不会被推上去。需要 CHECK_WORDS 指向本机的内部词清单。
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd -P)
cd "$here/../.."
base=49e6711ae branch=codex/hrm-browser-check
source=$(git rev-parse --verify "${1:?请给出要检查的提交号}^{commit}"); shift
[[ -s ${CHECK_WORDS:-} ]] || { echo '请用 CHECK_WORDS 指定本机的内部词清单' >&2; exit 2; }
git fetch -q origin
[[ -n $(git branch -r --contains "$base") ]] || { echo '基线还没有公开，不能当父提交' >&2; exit 1; }

# 在临时索引里拼出要推的树，不动工作目录。别的工作流一律不带，免得顺带触发镜像构建。
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GIT_INDEX_FILE=$work/index
git read-tree "$source"
git rm -rq --cached --ignore-unmatch .github
cp -R .github/browser-check "$work/tools"
rm -f "$work/tools/only.txt"
git log -1 --format='%h %s' "$source" >"$work/tools/source.txt"
if [[ $# -gt 0 ]]; then printf '%s\n' "$@" >"$work/tools/only.txt"; fi
# 逐个写入文件内容并登记，保留可执行标记。
add() {
  local mode=100644
  if [[ -x $1 ]]; then mode=100755; fi
  git update-index --add --cacheinfo "$mode,$(git hash-object -w "$1"),$2"
}
while IFS= read -r file; do add "$file" ".github/browser-check/${file#"$work/tools/"}"; done < <(find "$work/tools" -type f ! -name .DS_Store)
add .github/workflows/browser-check.yml .github/workflows/browser-check.yml
tree=$(git write-tree)
unset GIT_INDEX_FILE

node "$here/scan.mjs" "$base" "$tree" "$CHECK_WORDS"
# 作者用平台给的免打扰邮箱，不公开个人邮箱。
id=$(gh api user --jq '"\(.id)+\(.login)@users.noreply.github.com"') name=$(gh api user --jq .login)
export GIT_AUTHOR_NAME=$name GIT_AUTHOR_EMAIL=$id GIT_COMMITTER_NAME=$name GIT_COMMITTER_EMAIL=$id
commit=$(git commit-tree "$tree" -p "$base" -m 'test: 在检查机上跑浏览器测试' -m 'Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>')
[[ $(git rev-list --count "$base..$commit") == 1 ]] || { echo '快照不止一层，停止推送' >&2; exit 1; }
# 只动这一个分支。远端和刚才看到的不一样就拒绝覆盖。
old=$(git rev-parse -q --verify "refs/remotes/origin/$branch" || true)
git push --force-with-lease="refs/heads/$branch:$old" origin "$commit:refs/heads/$branch"
echo "已推送 $commit，被测提交 $(git log -1 --format='%h %s' "$source")"
# 平台登记这一轮要几秒。
for _ in 1 2 3 4 5 6 7 8 9 10; do
  sleep 4
  url=$(gh run list --workflow browser-check.yml --commit "$commit" --json url --jq '.[0].url // empty' 2>/dev/null || true)
  if [[ -n $url ]]; then echo "$url"; exit; fi
done
echo '还没看到这一轮，请稍后用 gh run list 查看'
