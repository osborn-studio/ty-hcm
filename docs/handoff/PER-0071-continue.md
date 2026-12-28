# 0071 续办

2026-12-28 更新。P19 已在新名册完成五分钟测量和万行预检。核对时将带构建标签的 E2801、E2802 与普通测试结果一并提供，命令见 [0071 卡片末尾](../../plans/756044/tasks/0071-756044-task.md)。P113、P115 已按复验结论登记，P70 已补跨账套提示。尚待固定版本完整测试。

## 早期断点和脚本记录

主线 codex/per-756044-b11scene 含 9e25df7c。P01～40 核证 38 通过，P09 整例交薪酬 B4，P19 缺 E814 的 Linux perlive 负载，留红给 0069。后续从 P41 开始。
TestPERSlicesGroup 首次在 per_slices_group_test.go:24 扫描整份响应命中 4002。原日志 redsuiteserver19.json 未显示字段，原断言不变，整批复跑通过。若再现先定位字段，不可忽略摘要或放宽越权检查。

## 本机脚本和隔离库

在仓库根用 zsh，脚本及专库只保留在原机。已停止 55524，先确认端口空闲。全程 UTC、串行、合成数据、真实写入关闭。
~~~sh
export D=/tmp/b11scene.euvRPo I=src/backend/app/admin/service/internal C=plans/756044/tasks/0071-756044-task.md P=docs/prd/modules/PER-员工与任职-prd.md
source "$D/env"
lsof -nP -iTCP:55524 -sTCP:LISTEN
# 确认空闲后启动。专库配置保留在 pg，端口和监听地址必须显式给出，否则会落到默认 5432。结束时务必停止。
pg_ctl -D "$D/pg" -l "$D/db.log" -o "-p 55524 -h 127.0.0.1" -w start
python3 "$D/screen.py"
python3 "$D/active.py" 'P(4[1-9]|50)'
python3 "$D/gaps" 'P(4[1-9]|50)' show
# 审过测试及辅助断言、更新表后，再运行对应组。
python3 "$D/group.py" 'P(4[1-9]|50)' >"$D/group-next.log"
cat "$D"/suite*.json >"$D/results.json"
PER0071_RESULTS="$D/results.json" zsh "$D/run" gateNext '^TestPER0071(Scenarios|Checklist)$/^P(4[1-9]|50)$' >"$D/gateNext.log"
pg_ctl -D "$D/pg" -m fast -w stop
~~~
screen.py 无参统计 492 项已通过的顶层记录及缺名，active.py 列指定例尚未执行的引用。group.py 按例取证据、逐包每次最多 26 项，跳过已有终态和 E814。
run 参数为日志名、完整正则、包名（默认 server），在后端根运行 go test -count=1 -json，写入 $D/日志名.json。单跑诊断不要用 suite 前缀。
核证按源文件 AST 和包路径、测试全名匹配，必须有 run、pass 和该批包 pass。跳过子项、重复、残缺和失败批次均无效。结果只拼本轮 suite*.json，不拼诊断或历史失败。
失败批次修复后用 zsh "$D/retry" suiteserver24 这种形式整批替换（参数换为实际批名，非 server 另给包名），原记录另存 red 前缀。跨版变动需重核受影响批次。

## 更新一例和已知断点

卡在 $C。先核断言，补缺时先写失败用例，再改实现。用 PYTHONPATH="$D" python3 调用 from edit import *，update('P编号','测试后缀或包/TestPER全名','实际断言','缺口') 后 save()。空缺口代表已覆盖，按证据填写。
同时更新场景表、E 证据表和 per_scenario_acceptance_test.go 的 reviewed71（save 自动完成），摘要绑定 PRD 6.15 和映射表。每批约 20 例写卡并推送。不要重跑旧 init.py、gate.py。
P41～P123 和 23 原号未整轮核证，按表中缺口和当前源码筛。第 9 批已合入，P44/45/104 仍须串验名单入册后办理、补证重入和两种先后。
P62 三条复聘及 P121～123 重审、终止已在 suite 内。续核锁期、权限、未知和重开后重审。P113 已批准合入并按证据结果核对，来龙去脉见 PER-0071-P113.md。
D15.10 续核逐人替代证据和撤代理、取消与受阻先后、日交接旧回执及连续更正、接手与改期双向回避。P14 的 0051LateReceipt、DailyChain 已通过。
原号重点 9 旧号、14 纠错、23 经办离职、15 本人账号、13 换币、20 调公司、29 截止、26 混件、6 手机、16 必看字段。55 图和 28 差异交前端，算薪交 B4，录用交 B7，外部回执交对应系统，逐项清单未完成。
