# 第 4～6 批入职 HTTP 联验记录

**合并版定向复验通过。** 最终全测与遗留项见[三批联合验收记录](0075-0077-acceptance.md)。 b456 以 4198a2e6 为基础，依次合入 acct23（45691548）、oldno30（02942a6a）和 fixserver（来源 63e5fcf6）。交付版 `src/backend` 的 Git 树为 `1240aadf8c4bfaa4f5e9194b35053a41fcb18450`。以下记录限于 UTC 定向验证，合并复验版本为 `a2c22c06`。

## 合并版定向验证

| 范围 | 用例与结果 |
| --- | --- |
| 三条完整入职流程 | TestPEREntryE2EFormalSelf、FormalProxy、Reschedule 均通过，分别覆盖本人同名核对、代录后本人确认和到岗前改期。 |
| 入职分段核对 | TestPEREntryE2EPrefixHTTP 的本人和代录两种发起方式、SelfHTTP 的本人声明、VerifyHTTP 的原件核看与逐项结论均通过。 |
| 两个新增入口 | TestPER0023TransferHTTP 通过，误开专号经独立核实和复核后由原账号续填。TestPER0030NoFileRehire 通过，缺档返聘经原册证明核准后沿用原工号到岗。 |
| 路径与装配 | TestPERContractRoutes、TestPER0001InventoryModes、TestPER0066Bindings 和 Modes 通过。40 条原契约和 87 条增量路径逐条核对实际注册，目录、整合、选账三种模式符合预期。 |
| 共享前缀 | TestPERAcceptanceRoutes、DenialOrder、DenialStaleSession 通过。`/admin/v1/enterprise-personnel/` 下 52 条路径包含 40 条原契约、4 条同名核实、发单、归属核实及 6 条原号核准。无办理绑定时，归属查询隐藏单据（404），原号六个入口均拒绝访问（403）。 |
| 迁移与生成 | TestPER0003InspectPERFingerprint 通过。迁移目录和 Ent 模型与 4198a2e6 一致。API、OpenAPI、TS、Ent 和 Wire 重新生成无差异。构建、vet、全后端 lint 通过，14,837 个方法检查零违规。 |

首次合并复验发现两处清单混用。旧服务把共享前缀下的所有请求正文计入 40 条契约，另一处只认新增入口合入前的 45 条路径。已拆分清单，保留原 45 条结果分布，逐项补验新增 7 条。两项失败及相关路径回归均通过，未改业务代码或权限判断。合并版定向验证累计 16 个顶层用例通过，未跳过。

此前发单的通用日志动作已在 b95536c4 修正为 `IssuePersonnelEntry`。账号归属使用 `HandleEntryOwnership`，原号核准六个动作分别按固定方法名记录。两次合入时的日志许可检查均通过。此前失败的 TestPER0021Verify 已随 fixrest 在 33c90c6d 验证通过。

## 环境和边界

- UTC、临时 PostgreSQL 专库、隔离合成企业、正式材料装配。每个用例启动本机临时 HTTP 服务，业务步骤使用各自账号登录，按页面和回执定位，不插入业务数据。上级、组织、账号权限及核准政策由公共环境准备，未开启真实写入。
- 入职按 PRD 6.2 和 P04 不分级。经办人核验并确认到岗，另一位 HR 处理同名任务，审批环节须再次查阅原件。到岗前改期另有一次审批。两级入职配置已实测被拒，设计第 189、2415 行与现有规则一致。
- 入口均在 /admin/v1/ 下。以下按 PRD 第 7 节核对本次入职链涉及的接口。未列出的同编号场景仍归相应批次卡。

| 清单与经办环节 | 实际接口 | 实测结果 |
| --- | --- | --- |
| P04、P78 发起与开户 | enterprise-personnel/drafts/issue、users、enterprise-personnel-activation/issue、personnel-activation/consume、login | 发单同时建原单和待激活账号。管理员按登录名查人并发凭据，本人设密后独立登录。长核实引用完整保留，绑定可回查同一登记。 |
| P50 本人入口 | enterprise-personnel-entry/list、status 和 my-entry/read | 本人只取得一张待办，登录后可填写，单号与修订匹配。 |
| P04、P50 本人填写 | my-entry/save、photo、declare | 暂存后按开始、分块、归单上传身份证和卡照，签署后进入核验。 |
| P52 代录后确认 | enterprise-personnel-verify/read、proxy/save、proxy/upload 和 my-entry/answer | 经办签送后本人核对身份、卡号和工资安排再确认，审批人看到原因与本人已确认。 |
| P04、P26 经办核验 | enterprise-personnel-verify/read、material/view、material/shown、item/verify | 按当前原件号和版本逐字节核看，十项均有人工结论与决定时间。四张单共核 40 项。登记表和其他材料另见下方复验结果。 |
| P01 同名异人 | enterprise-personnel/names/tasks、task、original、decide | 第一人通过相同 HTTP 链完成入职。第二人同名、证件不同，未核对送审返回 409。另一位 HR 打开系统派发的候选，查看双方原件并说明异人，待办清空后送审。 |
| P29 审批看原件 | enterprise-personnel/approvals/desk、preview、change 和 enterprise-personnel-verify/read、original/view、original/shown | 经办借审批用途读取返回 403。审批人只见证件，未展示时批准返回 400，展示并确认后批准。 |
| P39 到岗前改期 | enterprise-personnel-reschedule/preview、submit、read 和 approvals 待办、预览与确认 | 原约次日，经办改到当日，独立审批后子单已生效，原单指令代为 2。按新日期报到并入职。 |
| P04、P73 报到、亲验和正式生效 | enterprise-personnel-arrival/detail、report、inspect 和 enterprise-personnel/approvals/preview、change | 每次用详情返回的原单版本写入。只报到未查验时派发返回 409。查验后派发与同请求重放均为 APPLIED。只读核实每单唯一工作、首段、工号与占用，以及生效日和工资归属。 |

## e10eebf4 主流程结果

- TestPEREntryE2EFormalSelf、FormalProxy、Reschedule、PrefixHTTP、SelfHTTP 的最终 UTC 定向运行通过，退出码 0，含启停库约 65 秒。另有 VerifyHTTP、TestPER0042ArrivalBlockedRead、ArrivalIssueGuards、TestPER0066Bindings 和 Modes 通过。0066 逐条核对 80 条增量路径和注册方式。旧 EnterprisePersonnel 契约另核 40 条，保留全文操作与标签计数。
- 发单操作日志当前显示通用 PERSONNEL，作为非阻断项交协调方。生成物由源定义重建。交付前构建、vet、lint 和方法检查通过，专库已清理。固定版本全部测试由协调方安排，未做单独竞态或第二时区复测。

## 合入 attview 后的附件复验

用户于 2026-12-27 确认入职登记表、其他材料由审批人只看核验结果。经办查看原件时须具备本店完整授权。原先在 material/view 返回 503 的三项已用 UTC 复验，未改原断言。

| 用例 | 实测结果 |
| --- | --- |
| TestPER0036VerifyEntryMaterials | 经办未查看即核验返回 400。两类原件均能打开并确认展示，十二项核验通过后能送审和批准。 |
| TestPER0036VerifyStaleMaterial | 错件查阅键返回 409，错版改用文字说明返回 400，未写入核验。 |
| TestPER0036VerifyMaterialReplaced | 核验通过时送审预览返回 200，换件后再预览返回 409。 |

TestPER0036AttachmentApproval 验证审批页仅给出两个材料项目的通过状态。审批人经 material/view、original/view 读取两类附件均返回 403，身份证原件按原规则核看后仍可批准。AttachmentRights、AttachmentExpiry 和 AttachmentFieldSet 验证缺权、过期和归类不完整均受阻。资料更正证明沿用冻结的更正原件清单，姓名、证件和历史版本三个 HTTP 场景通过。

本次定向回归累计 25 项通过。另有 TestPER0021Verify 在合并前 e10eebf4 和合并后均报“现场核验取得审批回执”，保留原断言，交协调方处理。交付检查构建、vet、lint 和 14,497 个方法均通过。专库已停止并清理，未跑全量。

## 逐项核验补验

补齐旧识别入口退役后的断言时，TestPER0022MismatchDecision、TestPER0036VerifyReading 复现异常读数无说明即通过，TestPER0027CardWorkerHints 复现换卡差异显示为不可用。已按机器任务的整单依据查读数，人工凭据仍按逐项依据核对。三项均由失败转为通过。

UTC 定向累计 10 项通过，另七项为 TestPER0022VerifyRevoked、PendingRevoked、VerifyConflict、Pending、Holder、Type、ChangedDay。撤权统一返回 403，同号退回、改核实标记、改过期结论和改代次均返回 409。换号不能覆盖同代结论。识别判定和人工决定时间均保留，合成授权限定本次经办和单项说明，通过资料仓储回读与提交一致，密文不含说明原文。构建、vet、lint 和 14,507 个方法检查均通过。
