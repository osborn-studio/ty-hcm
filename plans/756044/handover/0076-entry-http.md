# 第 4～6 批入职 HTTP 联验记录

本记录对应与它一同提交的 b456 合并代码。三条完整流程均通过。登记表与其他附件的三项核验仍失败，联合验收尚未完成。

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
| P04、P26 经办核验 | enterprise-personnel-verify/read、material/view、material/shown、item/verify | 按当前原件号和版本逐字节核看，十项均有人工结论与决定时间。四张单共核 40 项。登记表和其他附件另见下方失败项。 |
| P01 同名异人 | enterprise-personnel/names/tasks、task、original、decide | 第一人通过相同 HTTP 链完成入职。第二人同名、证件不同，未核对送审返回 409。另一位 HR 打开系统派发的候选，查看双方原件并说明异人，待办清空后送审。 |
| P29 审批看原件 | enterprise-personnel/approvals/desk、preview、change 和 enterprise-personnel-verify/read、original/view、original/shown | 经办借审批用途读取返回 403。审批人只见证件，未展示时批准返回 400，展示并确认后批准。 |
| P39 到岗前改期 | enterprise-personnel-reschedule/preview、submit、read 和 approvals 待办、预览与确认 | 原约次日，经办改到当日，独立审批后子单已生效，原单指令代为 2。按新日期报到并入职。 |
| P04、P73 报到、亲验和正式生效 | enterprise-personnel-arrival/detail、report、inspect 和 enterprise-personnel/approvals/preview、change | 每次用详情返回的原单版本写入。只报到未查验时派发返回 409。查验后派发与同请求重放均为 APPLIED。只读核实每单唯一工作、首段、工号与占用，以及生效日和工资归属。 |

## 结果与断点

- TestPEREntryE2EFormalSelf、FormalProxy、Reschedule、PrefixHTTP、SelfHTTP 的最终 UTC 定向运行通过，退出码 0，含启停库约 65 秒。另有 VerifyHTTP、TestPER0042ArrivalBlockedRead、ArrivalIssueGuards、TestPER0066Bindings 和 Modes 通过。0066 逐条核对 80 条增量路径和注册方式。旧 EnterprisePersonnel 契约另核 40 条，保留全文操作与标签计数。
- TestPER0036VerifyEntryMaterials、TestPER0036VerifyStaleMaterial、TestPER0036VerifyMaterialReplaced 在 material/view 均实得 503，预期 200。含这三项的定向运行退出码 1。原断言与未分类拒绝规则保持，待所有者确认并授权合入 attview 后复验。
- 发单操作日志当前显示通用 PERSONNEL，作为非阻断项交协调方。生成物由源定义重建。交付前构建、vet、lint 和方法检查通过，专库已清理。固定版本全部测试由协调方安排，未做单独竞态或第二时区复测。
