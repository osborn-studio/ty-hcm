> 历史开发版本，仅供需求、设计与交付追溯。原样本、环境和内部附件不随包。状态按原文时点，不能据此判断本次源码已实现或通过验收。

# 0005 · 17 个页面入口的工程回执

2026-12-14 本机演练。每行按同一页面合并去重，身份数列为本次成功搜索并访问该入口的业务身份数量。9 个授权身份在 7905 合成账套记录 50 次访问，包含每人回到首页。另在 7901 人工测试库按 浏览器脚本（历史引用） 核对路由与表单，未提交工资。

[接口契约](../../../docs/endpoints/modules/PAY-api-and-sequence.md) 中各路径以工资账套为范围，入口授权查询 `scopes` 在上一层。代表接口对应页面读取或单独业务操作。有些角色只显示授权空态或复用已读结果。搜索访问数不等于接口调用数，写入、下载和合成基准的证据见 [各月联验](../acceptance.md#统一管理端工资月联验) 和各专项记录。

| 入口和路由 | 身份数 | 代表接口 | 页面与实际操作 | 交付物或限制 |
| --- | ---: | --- | --- | --- |
| 首页 `/home` | 9 | `scopes`、`batches/assignments`、`disputes` | 经办、复核按待办进入同一分配申请。完成批准、原经办回读和未建批撤回 | 无需出件 |
| 薪酬概览 `/hr/payroll/overview` | 8 | `batches`、`salary/roster` | 区分去重有效雇佣与锁薪人次。经办有权看缺口，受限角色不收取整批个人明细 | 只读进度与金额 |
| 薪资档案 `/hr/payroll/salary` | 3 | `salary/roster`、`salary/versions` | [当前依据及调薪](0005-salary-check.md) 回读已批独立档案和外部核定，核对两版起止日 | 查看档案及历史。本轮未向客户下发名册 |
| 薪酬方案 `/hr/payroll/plans` | 3 | `versions`、`versions/{id}/review` | [配置员送审、独立复核](0005-config-check.md)。获批分配按公司、门店、雇佣查询 | 核对批准版本及分配明细 |
| 薪资项目 `/hr/payroll/items` | 2 | `versions` | 在有权查看方案正文的会话核对现行项目和历史详情。未授权时不从空内容推导项目 | 目录和详情，不导出 |
| 计薪规则 `/hr/payroll/rules` | 2 | `rules/validate-plan`、`rules/trials`、`rules/sandbox` | 配置员验证资格成立和不适用，受控试算批准回读。另用合成调试再验两例和计算步骤 | 受控试算留回执，调试不发布方案 |
| 工资核算 `/hr/payroll/calculate` | 3 | `batches/preflight`、`batches/assignment-preview`、`batches/assignments` | 确认名单和依据，申请分配、按最终方案建三批、试算、送审。退回批次再次试算后送审 | 服务端锁定结果逐项对照。另有 [预检问题下载](../acceptance.md#分段工时与来源预检) |
| 工资复核 `/hr/payroll/review` | 2 | `batches/{id}`、`batches/{id}/actions/{action}` | 分别登录复核、确认身份，核对四个队列、退回原因与三批锁薪，兼岗操作边界有组件测试 | [非零差异归因及 CSV](../acceptance.md#逐人逐项差异归因与复核) 为单独回归 |
| 工资发放 `/hr/payroll/funding` | 3 | `funding-options`、`batches/{id}/tasks` | [候选员工、余额和凭据](0005-payment-check.md) 按权限回读，换批清空 | 已核对本机文件内容的摘要。无银行受理或实际到账 |
| 工资条管理 `/hr/payroll/publish` | 1 | `batches/{id}/payslip-publications` | 按授权确认结果分别发布十月三批工资单，回读发布历史 | 工资条发布记录。未将发布计为到账 |
| 薪资更正 `/hr/payroll/corrections` | 3 | `batches`、`batches/{id}/actions/{action}` | 本人对应原实发和更正实发分列，一项补发 50.00 港元，一项不变。过期申请需重核 | 回读更正确认，本次没有重传客户总表 |
| 人力成本分析 `/hr/payroll/cost` | 4 | `costs`、`cost-templates`、`cost-versions` | [获准模板、组织与期间](0005-cost-evidence-check.md)。两个获批模板、切换清空及本地文件摘要 | 该次只读。另有 [分店成本 CSV](../acceptance.md#逐雇佣分店成本双跑) |
| 薪酬报表 `/hr/payroll/reports` | 2 | `batches/{id}/exports/options`、`batches/{id}/exports/preview` | 个人打印对象 T003 和门店 A2 各预览 10,000.00 港元。门店与整账套可选类型不同 | 本次十月仅预览。另有 [门店五表与撤权下载](../acceptance.md#权限与完整性) |
| 工资异议 `/hr/payroll/disputes` | 2 | `disputes`、`disputes/{id}/resolve` | 复核人员按姓名、工号、薪项和进度筛选，说明结论并结案。以本人身份再次回读 | 结案回执，不导出 |
| 我的工资单 `/self/slips` | 1 | `payslips`、`payslip-notices` | [本人访问](0005-employee-check.md) 查看已发工资、三项组成、依据和支付状态 | 本人浏览。本轮未用该账号核验十月四人的个人明细 |
| 我的年度税参考 `/self/tax` | 1 | `my-annual-tax-references`、`my-annual-tax-references/{id}/file` | 只读取已授权给本人的年度资料 | 真实下载，核对 XLSX 内部结构和 ZIP 完整性。无真实报送 |
| 我的工资异议 `/self/appeals` | 1 | `disputes`、`payslips/{batch}/{employment}/disputes` | 本人从工资单按薪项提交，查看未结和处理结果。本人入口没有结案按钮 | 本人回读，无他人工资文件 |

本机证据在 `〔本机目录〕` 的 `〔附件〕`、`vben-7905-check/result.json` 及分角色记录中。该表只列合成工程结果。历史样本历史对照按原专项记录独立留存，不决定界面、费率、默认值或HCM业务结论。客户数据、实际资金和各项签认尚待 [正式放行](../acceptance.md#正式放行)。

## 截图问题复验

以[经办与自助操作](0005-business-language-check.md)作为本轮截图对应的增量回执。覆盖薪资档案、分配方案、计薪来源、工资更正、员工异议处理及自助查询。九个岗位均已实际进入对应页面。新增[独立工资月](0005-month-check.md)补充非零差异、原件回读、资金回执与关账。两项分别使用 2026 年 12 月和 2027 年 12 月，保留此前人工任务卡。
