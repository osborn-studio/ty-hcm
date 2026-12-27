# 第9批 HTTP 补测交接

基线 `89d40bcffa5fb2885e7988d9147aeab7098859f7`；分支 `codex/per-756044-b09t`；原分支 `codex/per-756044-b09` 与 `origin/codex/per-756044-b09` 未动。专库端口 55526（`/tmp/per-756044-b09t/pgdata`，库 `plat_test`），真实写入保持关闭。

## 接管与提交

上一位在 89d40bcf 开工后因同时调用数超限停下，工作区留有两份未提交文件（本交接与 0060 红用例）。本次沿用其验收清单、专库与分支，未重做。

- `66879474` test: 补0060在册补缺正式HTTP用例（未完成）
- `25b89511` feat: 接通启用名单在册补缺与重复核对
- `091dad66` test: 补0058续办换序错行旧模板HTTP用例
- `9def4f29` test: 补0057上传上下界与危险文件HTTP用例
- `be04bb1a` refactor: 收敛启用补缺方法与用例上限
- 本文件所在提交 docs: 登记第9批HTTP补测与验证结果

## 验收项与测试对应（均从正式 HTTP 入口走完）

| 验收项 | 测试 | UTC / Asia/Shanghai |
| --- | --- | --- |
| 0058 上传→部分确认→办理资格到期拒绝→恢复重验，回执不重复开户 | `TestPER0058FormalExpiry` | 8.63s / 8.39s |
| 0058 首传 24 小时到期只读原回执、未收人拒办，恢复后断点续办 | `TestPER0058FormalUploadExpiry` | 9.64s / 7.73s |
| 0058 换行序重传仍回原单号、不重复开户 | `TestPER0058FormalReorder` | 10.30s / 8.45s |
| 0058 同内容跨批重传只回原回执、不重复开户 | `TestPER0058FormalRetransmit` | 13.36s / 7.53s |
| 0058 旧模板键在 begin 以 404 拒绝；旧列表头返回受控失败且零开户 | `TestPER0058FormalOldTemplate` | 10.29s / 7.96s |
| 0058 错行只阻断本人，明选先办合格组，修复后只补该组 | `TestPER0058FormalRepair` | 8.40s / 10.50s |
| 0060 名单含已册人员，提交核对后原卡/原职/原号归属不变，只补缺项 | `TestPER0060FormalSupplement` | 8.60s / 10.44s |
| 0060 已册人员同内容重传提交冲突且零改写 | `TestPER0060FormalDuplicate` | 6.99s / 9.53s |
| 0057 空文件/超 20 MiB/超 100 MiB 解压/超 10000 行/101 列、公式、宏、嵌套、加密、外链均从 HTTP 上传拒绝且不开户 | `TestPER0057FormalUploadRejects` | 13.65s / 15.69s |
| 回归：既有 0057/0059/0060 正式入口与 0037 首单 | `TestPER0057FormalIntake`、`TestPER0059FormalIssue`、`TestPER0060FirstEmployee`、`TestPER0060FormalGroup`、`TestPER0037FormalCycle` | 均通过 |

## 新增入口与动作清单（供 0066 登记）

**无新增 HTTP 入口、proto 消息、路由、权限动作、表或列。** 0060 只接通既有 `PersonnelOpening` 的 `preview/submit/review`；请求号、摘要、统一企业锁、同一请求只办一次和结果回读沿用原入口与既有判定层/执行链。

## 核对结论与实现说明

- 检查报告 1.2 G3 成立：HTTP 启用路径原先在 `openingIdentity` 拒绝任何已册同证或同名人员，在册补缺无法经正式入口办理。现按证件匹配标记或公司原号定位当前有效现档，复用 `perstore.OpeningGroup`：锁内批量装载现值、在职、号史与在办事实，只补缺失资料/待遇或缺失公司任职；原共用资料现值、原任职段、待遇、号主和工号用途不变。
- 报告 1.2 G2 表述需校正：HTTP `ConfirmIntake` 的续办与防重不是由 `ImportLease.resume` 驱动，而是由服务端登记/命令账本回读与锁内首传期限判定；已从 HTTP 验证部分确认、办理资格到期、首传到期、恢复重演以及原回执不换单。
- 为避免同一人员多次补缺撞 `hcm_case` 与 `hcm_execution` 唯一约束，名单原单与生效键改为按同人同组内容稳定派生；同内容重传仍命中同一原单键并在提交阶段冲突退出，不重复建档。
- 未改表、列、迁移、允许值或已批准规则；未启用真实写入。规则发布正式入口尚由 `756044-cfg` 建设，0057/0058/0060 测试仅暂用现有双签内部命令准备规则，均已在测试注明。

## 验证记录

- 方法检查（对 89d40bcf..HEAD 的本线 Go 改动运行 `~/lina/.ty-hcm-dev/harness-check/check`）：`合计方法 197 map[]`，0 违规。
- 编译：`go build -mod=readonly ./...` 退出 0，7.12 秒。
- `go vet -mod=readonly ./...` 退出 0，24.36 秒。
- `make lint`（含 vet 与 `golangci-lint run ./...`）：`0 issues.`，退出 0，21.22 秒。
- UTC（`~/lina/.ty-hcm-dev/tz-run go test -mod=readonly -count=1 -v -timeout=30m ... ./app/admin/service/internal/server`）：14 项通过、0 失败、0 跳过，总 133.81 秒。
- Asia/Shanghai（`TZ=Asia/Shanghai`、Go zoneinfo zip、sandbox 禁系统 zoneinfo）：14 项通过、0 失败、0 跳过，总 137.99 秒。
- 竞态（同 14 项加 `-race`）：14 项通过、0 失败、0 数据竞争，测试总 311.99 秒（含 -race 墙钟 5 分 36.5 秒）。
- 原始日志在本机 `/tmp/per-756044-b09t/{utc-final,shanghai-final,race-final,lint}.log`，未入库。

## 边界与未完成

- 0057 恰好 20 MiB、100 MiB、10000 行的接收边界仍由既有 `perfile` 边界单测覆盖；本次 HTTP 补测覆盖越界拒绝、100 列结构边界（可解析但非签认表头返回受控报告）、101 列拒绝，以及公式/宏/嵌套/加密/外链拒绝与零开户。
- 0060 HTTP 用例覆盖同一账套同一门店的在册员工补第二家公司；跨账套补缺与同名待核仍待后续。缺失资料/缺失待遇的装载与写入分支已接通并由既有 `perstore` 单测验证，本次 HTTP 夹具未制造无 HTTP 入口可产生的缺字段旧档。
- 未跑全量测试，未启用真实写入，未补规则发布 HTTP 入口（`756044-cfg`）。
