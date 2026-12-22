# PER 员工与任职 · 评审记录

[模块 PRD](PER-员工与任职-prd.md) · [总 PRD](../backend-prd.md#m2) · 0012 B2 复验（内部材料未收录）

## 2026-12-20 第一轮 · 查需求和现有实现

| 核对点 | 证据 | 文档处置 |
| --- | --- | --- |
| 账号与正式任职分开 | [人员关联历史](../../../src/backend/app/admin/service/internal/data/ent/schema/hcm_identity.go)、[用户编辑](../../endpoints/modules/PLAT-205963-企业用户.md) | 第 2、4.1、4.3 节区分稳定人员键、核准绑定、雇佣号、任职段。多账号仍按自然人回避 |
| 有效依据与统计 | [任职核准](../../../src/backend/app/admin/service/internal/orgfacts/reference.go)、[统计](../../../src/backend/app/admin/service/internal/orgfacts/summary.go)、[份额](../../../src/backend/app/admin/service/internal/orgfacts/fte.go) | 第 4.4、4.6、4.12 节明确岗位、名额、工资组三项引用，月界截取和借调不重复累计。没有核准依据时保留待核 |
| 审批与恢复 | [审批决定](../../../src/backend/app/admin/service/internal/flow/decision.go)、[执行](../../../src/backend/app/admin/service/internal/flow/execution.go)、[回查](../../../src/backend/app/admin/service/internal/directory/workflow_settle.go) | 第 4.11 节补足审批受阻后撤回、作废、再次提交、终止与恢复互斥。身份变更不得转交批准 |
| 导入与权限 | [请求限制](../../../src/backend/app/admin/service/internal/server/http.go)、[五维授权](PLAT-公共平台与权限体系-prd.md) | 第 4.10、5.2 节分开普通命令与文件接收。预检锁定依据，跨企业冲突不泄露隐藏人员。接收文件、预检、业务生效分别留证 |

## 现有能力回归

在 src/backend 目录使用独立 PostgreSQL，按以下范围重新执行。orgfacts 8 项、flow 3 项、server 7 项通过，共 18 项，无跳过。覆盖既有规则、工作流和账号服务，不证明正式任职接口已实现。

```powershell
$env:GOWORK = 'off'
go test -count=1 -v -mod=readonly ./app/admin/service/internal/orgfacts ./app/admin/service/internal/flow ./app/admin/service/internal/server -run '^Test(Transfer|Assignments|AssignmentProof|LoanShare|Costs|ReferenceLimits|PendingParties|ReportDependency|DecisionExceptionalReturn|FlowIdentityExclusion|ExecutionTermination|EditorKeepProjection|BookUserPositions|FirstLinkHistoryHTTP|WorkspaceCutoverCalendar|WorkflowRevoked|WorkflowPermanent|WorkspaceCutoverProof)$'
```

## 第二轮 · 独立复核与逐条处理

开发工具 在只读审阅中提出六项差异。逐条回查原文及代码后已在 v0.3 修正。

| 差异 | 核实位置 | 修改与复验 |
| --- | --- | --- |
| 身份变化不能只暂停敏感操作 | [平台 IAM-01](PLAT-公共平台与权限体系-prd.md#iam-01) | 4.3 明确终止旧会话与续期、清退当前及预约授权与委托、重验管理覆盖。见 P02、P17 |
| 工作地、组织和工资月份不能共用一个时区 | 总 PRD 第 5 节，[期间校验](../../../src/backend/app/admin/service/internal/orgfacts/period.go) | 4.1 与 5.1 分开业务日、账套边界与授权时刻。界面含最后一天，仅向组织事实交接时转换为首个失效日。见 P06、P19、P23 |
| 重新指派不能更换冻结目标 | [平台 WF-03](PLAT-公共平台与权限体系-prd.md#wf-03) | 4.11 仅允许按原规则重验，改变目标须退回重送。见 P22、P25 |
| 人员、雇佣与申请的状态不同 | 总 PRD 的用人、入职、调店与复聘图 | 4.1 补身份纠错、试用、离职待交接、取消和预占释放。见 P02、P07、P13、P25 |
| 已核准零份额不是缺值 | [TestAssignmentProof](../../../src/backend/app/admin/service/internal/orgfacts/summary_test.go) | 5.1 明示零保留，人数照计，FTE 不增加。见 P23 |
| XLSX 之外需覆盖 CSV | 总 PRD 第 5 节及 RPT-03 | 4.10、5.2 改用两种输入，20 MiB、每批 1 万行、50 并发查询按总稿建议。见 P15、P16、P19、P24 |

## 修订后复查

按需求、权限边界、状态转换、重复受理和下游交接重新核对，未发现新的阻断项。静态核对覆盖全部 9 项 P0，25 项场景编号连续，两张状态图中的状态均可从起点到达。另查文档相对路径、章节锚点及表格列数。未将上述检查记作 B2 实跑。

**2026-12-20 业务评审通过。** 用户确认“评审通过 你可以继续执行任务了”。本次确认覆盖 PRD v0.3。B2 以人工入职和分段名册交付为首批终点。岗位、工资组、名额及占用依据按现有已批准来源核对，缺少有效依据仅保留待核。第 5 节新增的文件解压上限、临时文件时限、限流和预检时效属于工程验收建议。正式签认政策及来源由客户按试点另行核对。接续步骤为 T3 数据库与数据流设计。
