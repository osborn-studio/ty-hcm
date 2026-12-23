> 历史开发版本，仅供需求、设计与交付追溯。原样本、环境和内部附件不随包。状态按原文时点，不能据此判断本次源码已实现或通过验收。

# 工资导入、复核、发放和关账联调对照

2026-12-14 按 [PAY 逐项核验](PAY-traceability.md) 和 [实施任务](tasks/0005-prototype-check.md) 查阅。以下均为**部分接通，待业务验收**。原型提供操作顺序，角色切换、本地运算和静态金额不进入正式逻辑。PRD 行取HCM v1.2 第 4.1 节，表格行取《HCM 功能清单》「薪酬与成本」C 至 G 列。RFC01 的 0007 依赖 0005、0006，0008 接 0007，0009 接 0008，统一管理端实操归 0010。按 0011 单独核验正式版本双跑及恢复。实通道另走 0016，财务扩展走 0017。

- 原型目录为 `原开发版/src/views/pay/`。编号入口由 `src/domains/pay.ts`、`Panel.vue` 及 `session.ts` 串联。`Exchange.vue`、`Finance.vue`、`Payslip.vue` 与 `Process.vue` 的操作与原型验收清单分别核对。
- 正式入口见 管理端（历史引用）、权限目录（历史引用）、批次工作台（历史引用）。文件定位按 共享页面（历史引用）、Go 领域服务（历史引用）、SQL 迁移（历史引用）。路由为 [账套内相对路径](../../docs/endpoints/modules/PAY-api-and-sequence.md)，跨表约束见 [数据流](../../docs/dataflow/modules/PAY-db-and-flow.md)。
- 旧版参考 `ty-hr-demo` 的 `项目组/tyhr-react-cloud` 分支 `c94c08f`。函数在 `code/app/services/`，页面在 `code/frontend/src/pages/`，历史用例在 `code/test/`，数据库在 `code/db/`。未执行旧系统。
- 下文引述[已有验收记录](acceptance.md)及[同月实操](tasks/0005-month-check.md)。本轮核查原型和既有证据，另在正式代码上离线验证工资单组件。未重跑浏览器、调用支付或操作客户账套。

### 19:31 原型交互复查

`PayMenu.vue` 用当前角色过滤「准备算薪数据」「地区薪税」「工资方案」三组入口。工资批页面先准备工时、薪项、补扣或工作簿。定薪页可转内地社保公积金、个税及香港相关项目，也可转[公式编辑和试算](prototype-23-25.md)。原型 `api/navigation.ts` 用静态岗位控制按钮，正式端需按账套、岗位动作和本人范围核权，不能复制切换角色的操作。

`workflow.ts`、`monthly.ts` 将 13 个动作分成准备数据、预检试算、差异处理、复核锁薪、发放与成本五个阶段。`Process.vue`、`session.ts` 在批次内保留名单、来源、异常、差异、送审快照和异动。核准更正后，原型以批次修订和更正笔数判断是否还需交接或重发。正式复测应同时核对责任岗位、当前进度、阻塞项、可执行操作与下一步，交接版本、到账和实际发布分别从后台回读。不能仅凭计算出的步骤提示断定交接、付款或申报完成。

19:31 更新的 `Exchange.vue` 只有财务下载全部门店工资总表才登记交接，下载单店表不计。`Payslip.vue` 据此开放发布并二次确认公司、工资月和人数。更正后需重新交接，员工在重发前仍见原版。**正式业务差异**　PRD 4.5 要求按已确认批次和发布授权办理，正式发布（历史引用）核对放行条件、最新有效确认及待发布任务。未见「必须先下载全量总表」的强制要求。交接进度可作为操作提示，不应据此新增阻断或把下载视为财务已接收。

### 19:40 至 19:59 原型增量复查

本地原型 `Exchange.vue`、`Finance.vue` 保存于 19:40，`Process.vue`、`monthly.ts`、`PayDetail.vue`、`session.ts` 与 `ledger.ts` 保存于 19:43。工资单页面最后修改于 19:31。19:50 后更新的是原型检查结果，不应按新接口上线统计。

| 范围 | 当前可见的实际操作及证据 | 正式版需对照的差距 |
| --- | --- | --- |
| PAY-09、10 | `evidence/pay-flow-web.json` 与 `pay-flow-offline.json` 记录错误工时定位至第 2 行，换表后 6 人可试算。补发后重新预检，抽查两人金额、依据、调整和审批，复核通过再确认锁薪。 | 原型导入本期工时会移除对应员工已采用的原工时并重建来源。正式版须以已批准版本和员工关系防重、核对换源前后变化，不能照搬原型的 744 小时上限或批量共用差异说明。 |
| PAY-11、13 | 两份流程记录都检查了分店表和完整总表对发布的不同影响、发布后进入同月成本、不同角色的入口。原型个人工资单仍按首人取数。 | 交接、发布、到账和成本任务须分别查证。实际工资单按本人、雇佣关系及确认批次回读，发布岗不应为找人而读取整批工资明细。 |
| PAY-12、22 | `evidence/pay-check.json` 记录总表调增 100 后改名重传被拒，更正确认后重发，原始工资和 100 净差分列。`Finance.vue` 支持下载更正影响清单。 | 原型用行内容查重和按员工填新实发。正式工作簿另核签发、原确认、可改金额项目和来源审批。更正影响清单需与按职责下载的关账清单区分，逐项核对原版、净差和状态。 |
| PAY-19、20 | `evidence/pay-entry-web.json` 记录「准备算薪数据 → 办理离职结算」和「税务与供款」入口。流程记录显示原离职交接保留工资批次和待付，重复办理受限。 | 原型只保存结算底稿。客户还需验证正式交接回写、预支抵扣、历史另付凭据和防重。生成底稿不证明税款已申报或供款已缴。 |
| PAY-21 | `Finance.vue` 在每次操作后按指令号、回查时间、结果和金额保留回执。原型检查覆盖未知占款、部分到账和余款办理。 | 原型用固定分摊模拟部分到账。正式端只能以真实有效的指令和回执金额核销，需逐人核同笔回查、重复返回、失败和退款。 |

上述记录来自原型本地网页和离线包。均不能证明 Go 服务、数据权限、真实资金或客户签认已验收。

## PAY-09 工资输入及历史导入

**P0 · PRD 第 53 行 · 清单第 15 行 · RFC 0007**。「准备算薪数据 → 导入工资数据」或办理清单第 3 步进入 `Exchange.vue`，选择工时、历史、累计或回执，下载模板、选择工作簿，按原表行号和员工比对前后值。原型只将本期工时带回工资批，换版后要重核来源与预检，其他三类留存对照。「导入与调整历史」可按模板、文件和来源版本展开工号、原值、新值及依据。正式端要按用途区分后续实际生效范围。

- 已接「工资核算 → 月度数据准备 → 表格预检」。`PayrollImports.vue` 和 `PayrollHistoricalRows.vue` 可核对名单、导出错误和加入来源草稿。支付期初、回执按资金角色分开办理。`import.go` 的 `POST /imports` 和 `GET /imports/{id}`、`/original`、`/issues` 复核权限。迁移 005、012 的 `pay_imports` 保留原件、报告及名单版本，账套、用途、期间、摘要、含名单版本的对照键共同防重。
- 对照旧 `customer-payroll-import.mjs` 的 `parseFiveTable`、`customer-payroll.mjs` 的 `importPreview`、`PayrollHistory.jsx` 和 `customer-payroll.test.mjs`。见 [历史工资联验](acceptance.md) 与 `import_historical_test.go`。已有隔离模板上传、原件下载和缺项对账证据。
- `PayrollImports.vue` 已有中文列名、工号保留前导零和金额按分填写的说明，历史对照仍使用原技术列名。复查历史预检仍需输入回执编号，待补按工资月、用途查找。要核对未指定名单时的匹配缺口是否带入核算前检查。真实模板和逐人差异仍待签认。

## PAY-10 独立复核与确认更正

**P0 · PRD 第 54 行 · 清单第 16 行 · RFC 0008**。`Process.vue` 从名单到差异核对、送审、退回或撤回、通过、锁薪。打开「月结办理清单」可核工作期、支付期及税务与供款期，锁后引导财务交接、工资单和成本。点击员工进入 `PayDetail.vue`，按工资明细、计算来源、调整与审批核对财务基准、差额、分段计算、凭据和处理意见。工作簿明细下载须另验权限。人员异动、工资来源或冻结明细变化均需复查，影子批只比较差异。原型把一条差异依据赋给全部差异员工，由复核人继续锁薪。正式验收须核对每项差异是否能定位到具体问题，并分别验证复核权和确认权。

- 已接「工资核算 → 工资复核」。`PayrollBatches.vue` 展示待复核、已退回、待锁薪和历史修订。`POST /batches/{id}/actions/{action}` 与 `GET …/commands/{commandId}` 由 `confirm.go`、`batch_action_receipt.go` 等检查自然人、修订、来源和原动作。迁移 003 的 `pay_revisions(batch_id,revision)` 保存快照及结果，`pay_confirmations` 每批一个确认，`pay_commands` 以账号、账套、命令号回读同请求。
- 对照旧 `PayrollWorkbench.jsx`、`payroll-source.mjs` 的 `reviewPreview`、`confirmBatch`、`cancelBatch`、旧迁移 217 的 `ty_pay_adoption` 与 `payroll-foundation.test.mjs`。见 [撤回和锁薪竞态](acceptance.md) 及 `confirmation_calculation_test.go`。同月已保存经办、复核、确认三步成功回执。待用当前交付版和客户岗位复跑撤回竞争、退回后来源变化、重提及锁后跳转。

## PAY-11 工资预览与财务导出

**P0 · PRD 第 55 行 · 清单第 17 行 · RFC 0009**。`Exchange.vue` 选门店看逐人应发、扣项、实发、雇主承担及成本。未锁定结果仅供预览，锁定后财务下载总表或分店表。`Panel.vue` 在交接页按权限展示工资单、银行支付、税务与供款、关账进度，并可转调整表和成本。正式版需核实跳转后仍为原法人、工资月与同一确认版。

- 已接「薪酬报表 → 类型 → 已锁薪工资 → 预览 → 生成及下载」。`PayrollBatches.vue`、`PayrollExportHistory.vue` 经 `GET /batches/{id}/exports/preview`、`POST …/exports`、`GET /exports/{id}/status` 及 `GET /exports/{id}` 取件。`export_preview.go`、`export_queue.go`、`export.go` 复查授权范围、模板、有效期和文件摘要。迁移 003、015、036 的 `pay_export_jobs` 绑定批次修订和模板，`pay_exports` 关联确认批、门店或雇佣并存摘要、内容和过期时间。
- 对照旧 `payroll-finance-formats.mjs` 的 `createConfiguredExport`、`readConfiguredExport`、`payroll-history.mjs` 的 `exportHistory` 和 `payroll-finance-browser-pg.test.mjs`。`export_preview_test.go` 覆盖预览重核。[同月实操](tasks/0005-month-check.md)记录五份文件十张表、工作表保护、合计和文本工号。待按客户模板逐列核对门店交接、受益店分摊、密码适用及过期重取。工作表保护不能证明打开文件须输入密码。

## PAY-12 工资总表调整重传

**P1 · PRD 第 56 行 · 清单第 18 行 · RFC 0017，沿用 0008 的更正确认**。「财务交接 → 调整表重传」进入 `Exchange.vue`，按工号核对原版及金额列，检查重复行和调整依据，列出原值、本次和检查结果。已有待核更正时先处理原申请，提交后转「查看更正」。

- 已接「已锁薪的原工资 → 工资更正工作簿」，来源复核岗也可在「月度数据准备」办理。`PayrollAdjustmentWorkbooks.vue`、`PayrollAdjustmentWorkbookPreview.vue` 调 `/batches/{id}/adjustment-workbooks`、`/adjustment-workbook-imports` 及 `/{id}/review`、`/{id}/adjustment`。`adjustment_workbook.go` 和 `adjustment_workbook_review.go` 校验原签发记录、基准及可改行，批准来源后另建更正批。迁移 028 的 `pay_adjustment_workbook_issues` 保存原批、基准和冻结摘要，`pay_adjustment_workbook_imports` 按账套、原批和文件摘要防重，批准来源和更正批各自唯一。
- 旧 `customer-payroll.mjs` 的 `editRowInputs` 和 `customer-payroll.test.mjs` 供核对编辑边界。见 [调整重传](acceptance.md) 与 `adjustment_workbook_test.go`。隔离 Chrome 及桌面 Excel 已验证同表、逐项差异、双人核定和更正。未决口径为原型直接填实发，当前 `internal/payimport/adjustment_workbook.go` 仅支持直接金额来源、整数分及固定六列。应补门店选择、中文表头与原表行说明，原始编号及摘要收进追溯。按客户批准方式生成差额，不得用实发直接覆盖冻结工资。

## PAY-13 工资单发布与异议

**P0 · PRD 第 57 行 · 清单第 19 行 · RFC 0009**。`Payslip.vue` 选员工预览、发布或更正发布，分别看基本工资、奖金补发、个人供款与扣减、核准净差和旧版，另看资金状态。员工就工资项目提出问题，办理人答复。原型仅按首名员工保留一组问答，资金状态取批次结果。正式版须验证多人、多条异议、分人到账和更正前后工资单均不串用。

- 已接「工资条管理」「我的工资单」「我的工资异议」「工资异议」。`PayrollSlipPublications.vue`、`PayrollSlips.vue` 和 `PayrollDisputeQueue.vue` 通过 `/batches/{id}/payslip-publications`、`/payslips`、`/payslip-notices`、`/payslips/{batch}/{employment}/disputes` 和 `/disputes/{id}/resolve` 办理。`payslip.go`、`payslip_payment_status.go` 按本人、原确认批和实际回执核对。迁移 003、023、032 的 `pay_payslips` 以批次及雇佣定位，通知修订与撤回状态单列。`pay_disputes` 保留项目、意见、状态、结案人和时间。
- 对照旧 `payroll-source.mjs` 的 `publishPayslips`、`payslip`、旧表 `ty_pay_payslip` 和 `payroll-foundation.test.mjs`。见 [到账归属及独立结案](acceptance.md)、[岗位复验](tasks/0005-business-language-check.md) 与 `payslip_publications_test.go`。同月已回读发布及本人结清，截图对应的未决问题只试填回复。待当前管理端用新异议串联员工提交、非本人结案、更正发布及员工复查。结案不改工资，已读不剥夺异议权。

### 地区核定到工资单的显示范围

1. `PayrollRegional.vue` 供获权岗位核对核定期、员工与雇主应缴、实缴及差额。已批准结果经 `regional_sources.go` 的 `sources` 和 `hkSources` 分开映射两侧应缴、个税本期应扣及香港给薪，须被对应工资方案采用后才能成为工资分项。实缴差额仍在核定台账，不能自动变成本期补扣。
2. `payslip.go` 以确认批原名单和本人为准，只给本人应发和个人扣项。公司承担作为成本供授权岗位核对，不进入个人扣款或分项异议。`payslip_basis.go` 只投影冻结的项目名称、计算方式、部分计算依据及方案版本，不提供个人所得税的累计明细、申报或缴款证明。缺少项目时不能按币种推算，也不能把未列出当作零。
3. `PayrollSlipsBreakdown.vue` 和 `payrollEmployee.ts` 在工资组成和异议选择中使用同一中文名称，个人扣项与公司成本分开说明，保留零金额和原付款状态。仅隔离账套的已知项目可翻译为个人社保、住房公积金、个税或个人强积金。正式工资优先显示原确认项目名，未知技术代号提示名称待核。员工仍可按原项目提交异议。
4. `payslip_publication_labels.go` 从原确认版匹配姓名、工号、人员及雇佣关系。发布岗通过 `PayrollSlipPublications.vue` 按姓名或工号查询，跨页后选择员工查历史、填写撤回或重发原因，再确认操作。查看历史使用该条原雇佣，返回保留筛选和页次。未获信息放行或旧单无法匹配时显示资料待核，只能展开核对原雇佣编号，不借用现行花名册。
5. 本轮离线新增 `employee-slip-regional.test.ts` 和 `payslip-publications.test.ts`，连同原工资单、异议及中文用例共 6 文件 33 项通过，共享前端类型检查通过。发布查询使用模拟接口，待真实岗位复核姓名检索、历史回读、撤回及重发。网页组件测试不等于客户正式工资月验收。

## PAY-19 离职结算预支与补差

**P0 · PRD 第 63 行 · 清单第 25 行 · RFC 0008**。`Finance.vue` 新接 `ExitPay.vue`，从已完成离职交接的 PER-08 记录进入待办，选择对应发薪主体与工资月，核实发、已另付和待付，确认底稿后回记原交接记录。待锁薪时保留底稿，不发起付款。锁薪后核累计应得、已另结清及待核差额，填依据送审，负差转待核。

- 已接「工资发放 → 支付审批与回执」办理历史另付和「薪资更正」核净差。`PayrollPriorPayments.vue`、`PayrollFundingFollowups.vue` 调 `POST /funding/prior-payment`、`/prior-payments/{id}/match` 和 `/review`，从 `/batches/{id}/funding-followups` 查负差。`prior_payment_match.go` 关联原指令、雇佣、币种、工资义务及确认版。迁移 018 的 `pay_prior_payment_claims` 按集团、雇主和外部凭据号防重，`pay_prior_payment_allocations` 按凭据和义务逐项分摊。复核后入已结，保留工资成本。
- 对照旧 `contract-payroll.mjs` 的 `contractTermSource`、`payroll-extensions.mjs` 的 `getWageFundingSource`、`contract-payroll.test.mjs` 及 `payroll-payments.test.mjs`。`prior_payment_root_test.go` 验证确认归属。[另付历史](acceptance.md)描述隔离核销，原三份相对路径回执未在工作树找到。已另行[从预登记走到财务核对](acceptance.md)，保留旧证据缺失说明。
- 2026-12-15 补齐「历史另付」独立分区。首次确认前只依签认计薪名单暂存原付款凭据，迁移 042 存当时的人员与来源。确认后可匹配本账套原版和后续更正，并按薪项上限核对其他另付与支付期初净实付。普通工资出现负实发时保留明细、阻止推进。更正负差沿原差额流程。
- 2026-12-15 [离职底稿与两地社保入口](acceptance.md)。工资发放按当月已确认工资选择员工，外部办结交接凭据、资金占款、已结及其中已另付、审批与退回均已在隔离账套联验。未锁薪时不提供确定待付金额。PER-08 原生交接、锁薪前暂存和回写暂未接通。预支及应收须另外核原单及扣项，不能把另付工资作为扣款。

## PAY-20 发放与申报任务

**P0 · PRD 第 64 行 · 清单第 26 行 · RFC 0008、0009**。`Finance.vue` 逐行显示付款、工资单、税务与供款、成本的负责组和进度。按权限转「核对回执」「查看发布」「核对归属」，税务与供款只生成内部底稿，显示待外部办理。原型成本行固定显示已归集，正式端需回查入账结果。

- 已接「工资发放 → 发放清单／支付审批与回执」。`PayrollBatchTasks.vue`、`PayrollPayeeVersions.vue`、`PayrollFundingOpenings.vue` 对应 `GET /batches/{id}/tasks`、`/payee-versions` 和 `/funding-openings`。`confirm.go`、`tasks.go`、`payees.go` 分离确认、任务回读和收款资料批准。迁移 003、019 的 `pay_tasks` 每个确认批按任务类别唯一，`confirmation_revision` 与任务修订独立。迁移 021、022 的 `pay_payee_versions` 以账套、雇佣、渠道及版本唯一，`pay_funding_openings` 关联已核导入。
- 对照旧 `PayrollFinance.jsx`、`payroll-extensions.mjs` 的 `createRecipient`、`createFundingOpening`、`createFiling`、旧迁移 227 和 `payroll-payments.test.mjs`。见 [回执与工作项](acceptance.md) 及 `tasks_test.go`。已有隔离收款、原付款、工资单和成本回读。任务卡当前主要供查询及刷新，待补按授权直达付款、薪单、申报和成本，明确负责岗位与未联调状态。客户收款、期初和申报回执另验。

## PAY-21 银行支付与代发回执

**P2，启用渠道时提前 · PRD 第 65 行 · 清单第 27 行 · RFC 0008、0016**。`Finance.vue` 将可付净额、已另结清、本批已付、未知占款、剩余可办分列。未知仅查原指令，部分、失败和退款分别处理，后续转关账与更正。原型的部分到账比例仅为示意，正式按逐笔回执核销。

- 已接隔离「支付审批与回执」。`PayrollPaymentIntents.vue`、`PayrollPaymentReceipts.vue` 对应 `/payment-intents`、`/{id}/transition`、`/{id}/receipt-template` 和 `/payment-receipts/{id}/review`。`payment_intents.go` 与 `payment_receipt_binding.go` 校验收款版、批准者、原指令修订和凭据。迁移 009 的 `pay_payment_intents` 限制同集团、雇主、雇佣、工资月及币种的在途指令，未知保留占用。迁移 027 的 `pay_payment_receipts` 按账套、导入摘要、原行及指令修订防重。
- 对照旧 `payroll-extensions.mjs` 的 `recordPaymentReceipt`、`applyAgencyReceipt`、`ty_pay_payment_receipt` 和 `payroll-payments.test.mjs`。见 [回执联验](acceptance.md) 与 `payment_receipt_binding_test.go`。同月已通过手工文件回传和独立复核后回读内部结清。指令与回执写入仅开放合成模式，预填模板限人工银行文件。未接真实银行或代发，启用前需验证未知回查、剩余额度、退款，以及代发方收款与员工逐人到账分别举证。

## PAY-22 薪酬关账与净差更正

**P0 · PRD 第 66 行 · 清单第 28 行 · RFC 0008**。`Finance.vue` 按员工看累计已确认和已另付，填更正后累计应得与依据，核待补或待扣净差，送独立复核。原付款保留，工资、税务、供款、财务各自办理关账。原型财务遇未清款或占款、薪酬遇待审更正时拦截，并可回看处理记录。正式阻断范围按相应职责、原义务和期间逐项判定。

- 已接「薪资更正」和「工资发放 → 期间或对象关账」。`PayrollBatches.vue`、`PayrollPeriodClosures.vue`、`PayrollObjectClosures.vue` 调 `POST /batches/{id}/adjustments`、`/closures`、`/closures/objects` 和 `/closures/impact`。`adjustment.go`、`confirmation_head.go`、`object_closure.go`、`closure_report.go` 核对原批准累计与当前修订。迁移 011、017 的 `pay_adjustment_keys` 和 `pay_confirmation_heads` 关联原批、实际对照批及修订。迁移 003、020 的 `pay_closures` 和 `pay_object_closures` 按账套、期间、职责和版本保存历史，对象另加 `subject_id`。计薪净差只减同义务已确认净额，已付和占款由资金账另核。
- 对照旧 `payroll-source.mjs` 的 `confirmBatch`、旧 `ty_pay_obligation` 和 `payroll-integrity.test.mjs`，四职责关账以本仓契约为准。见 `object_closure_guards_test.go` 与 [同月实操](tasks/0005-month-check.md)。该月四项期间关账与影响清单已核，两项对象只查询。早期[对象关账](acceptance.md)记录的两份相对路径回执本次未找到，待当前版复核单对象重开、局部争议不阻无关批、已付与未付净差、失败重放和凭据下载。

## 本次核查范围

在同月实操所列 `month12` 证据目录，核对 `source`、`approve`、`send`、`review`、`lock`、`publish`、`print-final`、`receipt-check`、`employee-paid` 与 `period` 各自时间戳最新的已存回执，均标记完成且错误列表为空。文件金额和格式来自原实操记录，本次未重新下载。早期[期间关账](acceptance.md)另有两份相对路径回执未在当前工作树找到。上述缺失只表示证据尚待复核，不能推断功能失效。原型验收、历史工程联验、当前管理端合成环境和客户签认分开记录。

## 工资条历史检索复验

2026-12-14 发布岗在 2027 年 12 月隔离账套进入工资条管理，按工号 0007 查到一条历史，核对林晓晴。换成无匹配工号 99999 时结果为零。只查已授权的历史，不重复发布、撤回或通知员工。

## 两地核定工资锁薪及导出

2026-12-14 补验 PAY-01、05、10、11、13 至 17、23、24 的[两地工资复核、确认与财务核对](acceptance.md)。计划的业务版本、生效期、已确认工资的姓名和实际薪项按同次试算读取。导出预览区分本次补扣和累计结果。正式签认、实缴及外部渠道仍待验证。

补充 PAY-11、13、14 至 16 的[工资单发布与文件名称复验](acceptance.md)。核对香港本月工资单的最新确认、预计份数、发布、按员工查历史和非本人隔离。两地个人打印表和双方缴费核对表按实际下载文件验算。正式回执另验。

## 本人扣项的异议与答复

PAY-13。本人从个人扣款点入核对依据，在本项提交问题，撤回后可查进度和答复。后台按反馈核对原单可见状态，与复核岗结案、工资更正和资金安排分开。见[香港工资单发布及手机视口实测](acceptance.md)。

### 工资单与异议补验

内地员工能从扣款项目核对依据并针对零额公积金提问。撤回期间仅保留通知和可见问答，重新发布后仍可查阅答复。工资单的发布状态和异议办理状态分开核对。详见[内地员工扣款与异议复验](acceptance.md)。

## 从表格预检回到本月名单

PAY-09 在月度数据准备选择已批名单后，按原版带回员工、有效期和核定资料。接收回执（历史引用）须核对名单与原有草稿，禁止默默替换已收起的其他草稿。参见[两份实际工作簿复验](acceptance.md)。仍需由另一人批准后才能作为计薪输入。

## 工资修订和确认项目

2026-12-15，PAY-10、11。经办、复核与确认岗可分别回看所选工资版本的办理记录（历史引用）。确认岗在「待锁薪」核对最终方案与金额。财务在「薪酬报表」预览两侧核对表，可逐项核对个人扣款与公司承担。详见[三批确认](acceptance.md)及[导出原件](acceptance.md)。

## 本人工资扣款说明

PAY-13，从自助入口按工资月查已发布工资。收起行保留工资单原名和已核零元提示，展开后按个人核定复核项目、比例和基数。本期不适用的缴费只读，按项异议仍只针对本人实际工资明细。见[手机和桌面实测](acceptance.md)。

## 锁薪后交接和关账

按 Finance、Exchange 现有页面，锁薪后展示本人可见的交接事项、责任岗位、所属月份、当前凭据和下一步。已生成文件、已核定工资、已发布工资单均须分别核实实际付款、机构缴款或员工查看情况。财务交接与关账按内地社保、公积金或香港强积金区分。

关账先看期间，单人用姓名和工号定位。工资更正沿原正式工资查询。余额、占款、超付、超额占用和异常分列。跨组资金另核。不增加未经批准的关账阻断和支付规则。[实测](acceptance.md)及[岗位说明](薪酬经办操作说明.md#锁薪后怎样交接与关账)。

## 已扣预支逐月核对

PAY-19，功能清单第 25 行。原型 `pay.ts` 的预支冲回及旧系统 `217_tyhr_payroll_foundation.sql` 个人扣项说明办理方向。HCM按核定扣项、原始凭据和当前锁薪结果核对。工资发放中的预支与应收（历史引用）支持选本人工资和原单、核实累计、独立审批与退回、原单跨月续核。两个月份的[浏览器实测](acceptance.md)只覆盖合成预支原单，未自动读写外部应收或新增扣款。
