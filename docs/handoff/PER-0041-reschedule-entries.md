# 0041 到岗前改期交接

分支 `codex/per-756044-b41-entry`。以下供 0066 登记，真实写入仍关闭。沿用现有表、原单已批修订和预留工号。

## 入口与动作

服务为 `PersonnelReschedule`，以下入口均为 POST。安全日志按 RPC 名登记，命令另列。

| HTTP 路径 | RPC | 命令 | 资格和用途 |
| --- | --- | --- | --- |
| `/admin/v1/enterprise-personnel-reschedule/preview` | `PreviewReschedule` | 只读 | 按已批准原单和申请日试算 |
| `/admin/v1/enterprise-personnel-reschedule/submit` | `SubmitReschedule` | `PER_RESCHEDULE` | 现经办 `entry/submit` 或到岗确认人 `arrival`、流程 `submit`。已报到限本次亲验人按实到日提出 |
| `/admin/v1/enterprise-personnel-reschedule/read` | `ReadReschedule` | 只读 | 重验当前资格，按本人请求号与原单回读子单 |
| `/admin/v1/enterprise-personnel-reschedule/expiry` | `RecheckRescheduleExpiry` | `PER_RESCHEDULE_EXPIRY` | HR 具备 `identity.photo/original` 权限，在企业锁内按登录人、VERIFY 用途、原件和版次回查展示凭据 |

- 契约位于 `src/backend/api/protos/{admin/service/v1/i_personnel_reschedule,hcm/service/v1/personnel_reschedule}.proto`，沿用 Platform、Wire 及审批服务。HTTP 注册和日志许可见 `server/http.go`、`server/per_safe_log.go`、`perlog/allowlist.go`。绑定检查为 `TestPER0066Bindings`。
- 子单类型为 `ENTRY_DATE`。审批、退回、撤回沿用 `APPROVE`、`RETURN`、`WITHDRAW`。已亲验且改期落实后，原执行沿用 `PER_DISPATCH` 单独登记、投递及回查，改期与入职分别出具结果。只允许本次送审人撤回。
- 接手基线 `0e1567e4`。普通合并 `e95338b2` 引入 `534496a8`，`d504ec1b` 引入 `953d050f`。连续改期和竞争见 `22a1c70f`、`e8ebb09f`，实际改期及入职见 `c2c22c07`、`7b38ac77`，失效与锁期见 `d79c4ba1`，推迟接续见 `ce7d123e`，终止及待核见 `cf9eb9e6`，方法整理见 `87bcf883`，终审复核编制见 `8038a9be`。

## 验收对应

下表中 0041 的测试名省略 `TestPER0041` 前缀。

| 验收 | 测试 | 检查结果 |
| --- | --- | --- |
| 1 在审计划与实际查验分开 | `PlanRaceHTTP`、`PreviewHTTP`、`SubmitRequiresExpiry`、`ExpiryRecheckHTTP`、`DateExpiryBinding`、`HeldReviewHTTP` | 在审可报到，先退回或撤回再亲验。换日、换图重核，终审重新检查增量编制 |
| 2 未落实与已落实分开处理 | `ReturnWithdrawReleaseAdded`、`ActualReturnHTTP`、`ApproveAppliesDate`、`BeforeWrite`、`Return`、`Applied`、`InstructionGuards` | 退回撤回只退新增、原签署失效，先锁后批被拒。落实后旧代封存，推迟仅接续新日起的预留 |
| 3 连续改期及自动办理 | `ConsecutiveHTTP`、`ActualHTTP`、`UnknownHTTP`、`UnknownWrite`、`Latest`、`WrongReceipt` | 每次请求独立回读，只有亲验人能按实提单。改期成功后原单另行入职，入职待核不重复派发 |
| 并发和幂等 | `SubmitAndReadHTTP`、`PlanRaceHTTP`、`CloseRaceHTTP`、`TerminateRaceHTTP`、`DispatchRaceHTTP` | 两笔竞争、同号重放、确未到、独立终止和到岗确认均按锁内现况裁决 |

UTC 定向回归 59 项通过，终审补改后单独跑受影响的 9 项通过，合计 60 项去重。覆盖 0041 全部及相关 0042、0043、0066、审批送审。编译、相关包 vet、lint 和方法检查均为零错误。上海时区 60 项在调整要求前已通过。竞态按新指令中止，留合并版统一验证。隔离库 55516 已停止。

**测试边界**　改期四入口、审批、报到、亲验及到岗确认经 HTTP 办理，未手插这些命令或查验事实。上游 0037 公共夹具仍以合成命令准备发单、首次启用及本人填写，未在本分支合入独立的发单和本人填写分支。完整上游 HTTP 链应在合并版复核。独立处置未写成改期及改期指令未知的覆盖来自判定和仓储用例，未新增此类处置 RPC。
