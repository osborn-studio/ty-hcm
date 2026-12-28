# PER 0038/0039/0051/0065 交接事项办理与人工核对入口交接

供 0066 登记的新入口与动作清单。实现在 `codex/per-756044-b38e` 分支（基于 `origin/codex/per-756044-b42` 最新提交）。真实写入仍关闭，全部结果来自隔离测试库，不连接任何外部系统。

## 新入口

| RPC | HTTP 路径 | 动作名（日志/命令） | 请求消息 | 回执消息 |
| --- | --- | --- | --- | --- |
| `ReadPersonnelFollowups` | `POST /admin/v1/enterprise-personnel-followup/detail` | `ReadPersonnelFollowups` | `PersonnelFollowupQuery` | `PersonnelFollowupReply` |
| `ReassignPersonnelFollowup` | `POST /admin/v1/enterprise-personnel-followup/reassign` | `PER_FOLLOWUP_REASSIGN` | `PersonnelFollowupReassign` | `PersonnelFollowupReceipt` |
| `ClosePersonnelFollowup` | `POST /admin/v1/enterprise-personnel-followup/close` | `PER_FOLLOWUP_CLOSE` | `PersonnelFollowupClose` | `PersonnelFollowupReceipt` |
| `CorrectPersonnelFollowup` | `POST /admin/v1/enterprise-personnel-followup/correct` | `PER_FOLLOWUP_CORRECT` | `PersonnelFollowupCorrect` | `PersonnelFollowupReceipt` |
| `AddPersonnelFollowupNote` | `POST /admin/v1/enterprise-personnel-followup/note` | `PER_FOLLOWUP_NOTE` | `PersonnelFollowupNoteRequest` | `PersonnelFollowupReceipt` |
| `ManualCheckPersonnelFollowup` | `POST /admin/v1/enterprise-personnel-followup/manual` | `PER_DELIVERY_MANUAL` | `PersonnelFollowupManualCheck` | `PersonnelFollowupDeliveryReceipt` |
| `RecordPersonnelFollowupDelivery` | `POST /admin/v1/enterprise-personnel-followup/result` | `PER_DELIVERY_RESULT` | `PersonnelFollowupDeliveryResult` | `PersonnelFollowupDeliveryReceipt` |

源消息在 `api/protos/hcm/service/v1/personnel_followup.proto`，管理端绑定在 `api/protos/admin/service/v1/i_personnel_followup.proto`，均为本线新增文件。

## 0066 需要登记的项

1. 安全日志动作名：`ReassignPersonnelFollowup`、`ReadPersonnelFollowups`、`ClosePersonnelFollowup`、`CorrectPersonnelFollowup`、`AddPersonnelFollowupNote`、`ManualCheckPersonnelFollowup`、`RecordPersonnelFollowupDelivery`，已加入 `perlog/allowlist.go` 静态许可表。
2. 安全日志路径：`/admin/v1/enterprise-personnel-followup/{detail,reassign,close,correct,note,manual,result}`，已加入 `server/per_safe_log.go` 的 `perHTTPActions` 与 `isPersonnelHTTP` 前缀。
3. 命令动作码：`PER_FOLLOWUP_REASSIGN`、`PER_FOLLOWUP_CLOSE`、`PER_FOLLOWUP_CORRECT`、`PER_FOLLOWUP_NOTE`、`PER_DELIVERY_MANUAL`、`PER_DELIVERY_RESULT`；均由正式入口在同一事务写入 `HcmCommand`，同请求号同内容只回读，换内容拒绝。
4. 权限动作（复用现有动作名，不新增面向前端的动作）：办理复用 `handle`（需 `handover` 的 `write`），查看复用 `handle`、`storeView`、`approvalView`（需 `handover` 的 `read`）。部署目录需为交接动作提供无流程节点限制（`flow=""`、`node=""`）且状态覆盖 `FILL/SUPPLEMENT/VERIFY/RETURNED/APPROVING/ARRIVAL/COMPLETED/ACTIVE/EXIT` 的条目；动作仍为既有 `handle`、`storeView`、`approvalView`。
5. 表结构无新增或改动：复用既有 `hcm_per_followup`、`hcm_per_handoff`、`hcm_per_delivery`、`hcm_per_evidence`、`hcm_command`。新增证据类别仅为 `hcm_per_evidence.proof_kind` 的取值 `MANUAL_CHECK`，不改列和允许值约束。
6. 新增仓储方法：`data.CloseFollowup`、`data.MarkDeliveryManual`、`data.RecordManualDeliveryResult`；`perstore.DecideExitFollowup` 只封装既有 `exitFollowup.decide` 判定，供正式入口复用。更正与说明仍调用既有 `data.RegisterFollowups`、`data.AddFollowupNote`。
7. 并发锁序：入口经 `Workflow.runPERScope` 取得统一企业锁并先锁原单、全部修订、办理稿、待办和执行，再在回调内锁事项与投递，最后在提交后由调用方决定是否投递；本轮没有外部发送。

## 行为与边界

- 整单查看分别核对每项授权对应的职责列。没有整单权限时先按事项登记或最新指派的成员、绑定和自然人筛选，仅投影本人事项、说明和投递。无匹配项返回 403。
- 0016 接手仅接管待提交原单。已确认后的 `reassign` 沿用候选成员锁，要求双方都有同门店交接经办写权，并按核准归并根确认指派人与候选人是不同自然人，不能自行认领。只推进指定项并发版本，写入命令、事件和含前后身份与依据的 `MANUAL_CHECK/REASSIGN`，保留原登记和办理稿。换绑或缺少可还原的登记身份时，须另由经办改派。已替代行不能发起新命令。
- 查看、办结、更正、说明都先按当前账号绑定、门店和既有权限动作重验，再核对原单事项责任人；责任成员和绑定必须一致，自然人按核准归并根核对，只有责任人本人可以办结、更正或追加说明。
- 人工事项（`routing=MANUAL`，无下游投递）由责任人 `CLOSE` 办结，保存结论依据、办结时刻和版本，并同事务追加带命令和身份的 `MANUAL_CHECK` 证据；已办结后不能改回，只能由责任人对最新现行版 `CORRECT` 追加下一版，旧版保留为只读前件（仅失去现行性）。同日两次更正依次指向前一版，同时提交同一前件只成一笔。
- 更正与说明都按 `RegisterFollowups`/`AddFollowupNote` 的原凭据去重；同请求号由命令域先回读，同凭据异内容返回 409。
- 有下游投递的事项不能由本入口直接结清。`manual` 只把已领取发送代、无在途租约的投递意图转人工核对（状态 `MANUAL`，不调用发送或查询）；`result` 只登记人工核对结果。终态回执只有在已有发送代（`attempt>0`）且人工提供受控回执键和引用时，才复用既有确认、交接和结清规则回写；尚未领取发送代时返回 409，不伪造对方。
- `correctDay` 与 `reviewDay` 仍只有测试调用，没有正式生产入口：按 PRD 6.13 与设计 15.8，月度工资更正补差归薪酬模块（B4）后续实现，当前无 B4 任务卡；正式重签入口本身也尚未建立（`payrollSigning` 仅测试装配，生产导出仍走 `payrollBatch`）。本轮未接线，未伪造已核准工资月来源，详见 0065 与 0072 卡记录。
- 0051 的正式离职确认在第 7、8 批合并线启用。本分支单独运行仍只有旧离职月件。无期间的人工更正只接续同一工作同一修订的已结现行项，不改旧月件、不生成逐日投递。未核系统项保持待核。

## 第 7、8 批合并线启用

1. 合入本分支后，在仓库根对照 b78 的 `dfb430b2`。其 `directory/personnel_exit_end.go` 直接批量新增跟进，缺少责任人登记证据，且把自填未完成的 CUSTOM 也设为 VERIFY。对该版本执行 `git apply --check --unidiff-zero docs/handoff/PER-0038-b78-exit-owner.patch` 后执行相同命令去掉 `--check`。若文件已经变化，按补丁内容合入对应方法，避免按旧行号应用。补丁在离职确认事务内批量存证，保留系统项待核，仅开放手工未结事项的本人办结。
2. 在 `src/backend` 的隔离测试环境运行 `go test -tags per_batch78 -count=1 -run '^TestPER0051FollowupFormalExit$' ./app/admin/service/internal/server`。文件为 `server/per_followup_exit_0051_test.go`，启用常规回归时去掉首行构建标签。依赖 0050 发起和 0051 确认夹具。用 HTTP 正式发起、提交、终审、模拟当代停权回执、确认、仅查看自己一项、办结、追加更正，核对原月件全字段不变和其他七项仍待核。
3. 本线在临时目录试装上述组合，不往 b78 推送。报到用例的登记稿来自 `seedDocket0016`，报到、亲验和到岗走 HTTP。工作交接登记和本地尝试使用 `RegisterFollowups`、`ClaimDelivery` 仓储夹具，当前没有正式工作投递后台调用者。没有对外发送或验证真实回执。

## 测试对应

- `TestPER0038FollowupEntries`：查看权限、责任人限制、办结、重放、不可改回、追加说明、连续两次更正各指最新前件、原记录只读。
- `TestPER0038FollowupRace`：两个更正竞争同一前件只成一笔，现行链唯一。
- `TestPER0038FollowupMergedSelfReassign`：旧别名和保留根两个账号不能把他人事项互相改派给自己，双向均 403 且无版本、命令、事件或证据副作用。
- `TestPER0039FollowupManual`：人工核对不发送，未领取发送代时转人工与结果均被拒。已领取发送代且租约过期见 `TestPER0039FollowupManualClaimed`，待核结果只登记本地依据。
- `TestPER0039FollowupManualResult`：已领取发送代且人工取回受控回执时，按既有确认/交接/结清规则回写；夹具只模拟本地领取，不证明外部已经发送或送达。
- `TestPER0043FollowupTerminateRace`：跟进办结与异动终止并发，锁序串行、结果一致。
- `TestPER0043FollowupReissueRace`：跟进办结与重开并发，只建一份新单，原单和跟进状态一致。
