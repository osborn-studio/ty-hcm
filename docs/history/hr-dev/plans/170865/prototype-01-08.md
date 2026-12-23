> 历史开发版本，仅供需求、设计与交付追溯。原样本、环境和内部附件不随包。状态按原文时点，不能据此判断本次源码已实现或通过验收。

# 工资范围、规则、来源与试算对照

2026-12-14，按HCM PRD v1.2 第 45–52 行及 `HCM功能清单〔附件〕`「薪酬与成本」第 7–14 行核对，八项均为 P0。已复查 19:40、19:50 两轮原型变更。所引[验收记录](acceptance.md)均来自既有隔离环境。组件、服务、浏览器和签认工资月分别取证。当前未取得逐人逐项客户签认结果。后续联调见[本轮任务](tasks/0005-prototype-check.md)。

- 原型以 `原开发版/src` 为根，由 `router.ts`、`views/pay/Panel.vue` 按编号分派。下文原型文件均在 `views/pay`，共享 `domains/pay.ts`、`components/RecordDialog.vue` 和 `stores/desk.ts`。对照 `功能验收清单.md` 第 70–77 行。`PayMenu.vue` 按当前权限从「薪资与规则」展开工资方案、地区薪税，从可编辑的「工资核算」展开准备算薪数据。后者可核对工时、采用薪项、登记补扣、导入工资和办理离职结算。原型中的本地金额、角色切换和审批结果仅说明交互意图。
- 正式路由在菜单（历史引用）和入口（历史引用），统一前缀 `/hr/payroll/`。共享组件在 `src/frontend/src/views`。接口（历史引用）除范围列表外均从 `/api/v1/payroll/scopes/{scope}` 进入，服务在 `src/backend/internal/payroll`，计算在 `src/backend/internal/paycalc`，表名按 `src/backend/internal/data/migrations` 核查。
- 旧版仅作参考。`ty-hr-demo` 的 `项目组/tyhr-react-cloud` 分支，提交 `c94c08f`。下文脚本、页面和测试分别相对 `code/app/services`、`code/frontend/src/pages`、`code/test`。`code/db` 的 217 与 239 脚本可追溯旧版批次、试算、来源义务和配置快照。旧表、金额样例及默认规则均不迁入正式工程。
- RFC01 先核 0003 权限与 0004 雇佣关系。0005、0006 分别提供已核工时和业务薪项，0007 组批试算后衔接 0008 独立复核与锁薪、0009 文件、0010 真实界面、0011 试点双跑。各项标明主任务，跨项验收仍须走完整链路。

## 19:40 与 19:50 原型复查

`〔本机目录〕` 的 19:40:01 记录 46 个文件，新增 `serviceCosts.ts`，更新入口、菜单和业务页面。19:50:01 记录 47 个文件，新增 `policyReview.ts`，调整 `monthly.ts`、`session.ts`、`Process.vue`、`PayDetail.vue`、`Inputs.vue` 及 `Rules.vue` 等。`FormulaEditor.vue`、`formulaBook.ts` 未在这两轮再次改动，需结合新的批次状态重新核对。以上时间均为本机时间。

| 原型已有回执（相对 `原开发版/evidence`） | 已观察范围 | 仍须正式验证 |
| --- | --- | --- |
| `pay-entry-web.json`，19:46，26 次入口访问 | 25 个编号，含两次 PAY-01。PAY-05 从逐项对账进入，PAY-25 从工资方案进入 | 实际岗位可见范围、接口复查权限和再登录进度 |
| `pay-check.json`，19:44，12 组 | 影子隔离、来源防重、送审后时薪变化、逐人复核等 | 当前平台真实写入、冻结及拒绝旧修订 |
| `pay-flow-web.json`，19:44，9 组 | 13 步清单、移动端、异常输入改正、合同现金项、调后重算、二次锁薪确认、员工明细和导出 | 当前授权名册、签认文件、服务端逐项复算和实际下载 |
| `formula-web.json`，19:32，9 组 | 公式模板回读、条件与分段、映射、忽略缓存、错误拦截和影子隔离，末组含 PAY-25 只试算 | 该回执早于 19:43 的月度流程修改。须重验跨版本失效及正式批准 |

四份原型回执的 `errors` 均为空。这里记录的是本机已有回执，未在本次复查中重跑，也未据此标记正式验收通过。

### 从月度核算看待补顺序

1. **先确保不会沿用过期依据。** PAY-01、02、05、06、07 应能在重新登录后按服务端状态继续办理。输入或人员变动时，说明影响到哪一批、哪份雇佣和哪一笔资料，给出撤回、重选、重新预检或锁薪后更正入口。工资组维护和真实上游资料仍是依赖。
2. **再把单人差异查到底。** PAY-05、08 优先在同一员工视图串联薪项、计算来源、导入前后值、调整和审批。核对权限后下载相同修订的个人明细。补扣前后实发由服务端试算，扣款增加与应发增加要单独核对。
3. **衔接配置和受控试算。** PAY-03、04 与 [PAY-25 规则扩展及公式试算](prototype-23-25.md#L32) 需覆盖核对底稿、工作簿取式、字段映射和适用人员比较。PAY-04 的正式规则校验继续按 P0 执行，PAY-25 的扩展功能保持 P2。

## PAY-01 工资批次与影子试算 · PRD 45 · 清单 7 · 0007

- **原型**　`Process.vue` 选公司、工资月、支付期、税务及供款期、正式或影子用途建批，已有同键记录可继续办理。`workflow.ts` 将步骤分别标注责任岗位，`session.ts` 在切换角色或入口时筛选可见批次。影子在差异分析后停止。
- **正式前端部分完成**　`calculate` 的 `BatchWorkspace.vue`、`MonthlyProgress.vue` 和工资核算（历史引用）选择授权工资范围、工作起止日、工资月、支付及税费期间，选方案、计薪来源和模板，先检查名单再建批。现有选择依赖已配置的法人和工资组，薪酬接口内未见单独的工资组新增、修改和停用入口。
- **服务及数据**　`GET /api/v1/payroll/scopes`、`GET /batches/options`、`POST /batches/preflight` 和 `POST /batches`。迁移 003 的 `pay_scopes` 按集团、法人、工资组和币种唯一，`pay_batches.scope_id` 关联范围，`purpose` 区分正式、影子和更正。影子不占正式义务，禁止进入确认、发布、发放、成本及申报。
- **旧版与证据**　`PayrollWorkbench.jsx`、`payroll-source.mjs` 的建批逻辑和 `payroll-source-batch.test.mjs`。[记录 419–422](acceptance.md)含浏览器名单交互、HTTP 预检、SQLite 及 PostgreSQL 影子试算验证。待用同月两法人、一人多关系、同源影子并行核对列表、金额、任务和导出。

## PAY-02 薪资档案与调薪 · PRD 46 · 清单 8 · 0007

- **原型**　`Rules.vue` 录入前后两段时薪及已核小时，`salary.ts` 根据生效日回看标准。`policyReview.ts` 提供分段算例文字，PAY-02 没有「留存核对记录」按钮。`session.ts` 的 `syncPayroll` 监听人事变动，草稿需重核名单，已送审版本记录待处理变动。同步时主要更新已有员工的门店，固定样例公司和月中日期不能作为正式适用条件。
- **正式前端部分完成**　`salary` 的 `SalaryRosterGrid.vue`、薪资档案（历史引用）通过姓名、工号或门店找人，检查核定来源、档案冲突和生效段，再定调薪、查历史或批量导入。
- **服务及数据**　`/salary/roster`、`/salary/preview`、`/salary/imports/{id}/stage`、`/salary/versions` 及 `/{id}/review`。`salary_roster_basis.go`、`salary_resolve.go` 和 `salary_snapshot.go` 按有效片段检查重叠及缺口。迁移 031 的 `pay_salary_versions` 要求起日早于不含的止日，批准版本以 `scope_id, kind, object_key, head_period` 唯一，个人档案按月，标准可跨月。037 的 `pay_salary_import_items` 在同次导入内约束非空雇佣不能重复。
- **旧版与证据**　`PayrollSetup.jsx`、`payroll-setup.mjs`、`payroll-salary-sheet.mjs` 和 `payroll-setup-review.test.mjs`。[记录 405](acceptance.md)、[522](acceptance.md)含隔离界面批量错误重试、档案、变动日期及历史回读。待从真实名册验证跨店、复聘、月中入离职和调薪各段。全职、兼职等标签与法定资格须单独核对。

## PAY-03 工资项目与方案 · PRD 47 · 清单 9 · 0007

- **原型**　`PayMenu.vue` → 工资方案 → 工资项目。`Rules.vue` 选台账记录并展开核对字段，按同方案和薪项提示重复。重复时不得留存，否则可按记录和版本保留核对人、时间、输入和结果，查看历史并下载内部底稿。项目的方向、单位、归属和舍入还需按 PRD 逐项核对。
- **正式前端部分完成**　`items` 的 `ItemCatalog.vue` 区分当前和历史，转方案编辑（历史引用）核定项目性质、单位、税费及成本标签。`plans` 的 `PayrollVersions.vue` 送审。同法人、工资组内依批准个人例外、门店方案、公司默认的顺序分配，按最终方案分别复核。已有方案审批留痕，未见独立于审批的项目范围核对历史及底稿下载。
- **服务及数据**　`GET /rules/item-catalog`、`POST /versions` 及 `/versions/{id}/review` 处理方案，`/batches/assignment-preview`、`/batches/assignments` 和对应审批动作处理人员分配。003 的 `pay_versions.body` 存项目，批准版本以 `scope_id, kind, object_key, period` 唯一。038 的 `pay_assignments` 分离提交和复核人，`pay_assignment_batches` 主键为分配与方案，批次唯一。
- **旧版与证据**　`payroll-setup.mjs`、`PayrollAssignments.jsx` 和 `payroll-setup.test.mjs`。[记录 222](acceptance.md)、[522–523](acceptance.md)含 Chrome 项目维护、独立审批及四份雇佣按 2、1、1 拆批。待核关闭项目后法定、合同义务及历史重现。固定月薪与全额时薪重叠时须有批准的叠加或替代规则，缺失应拦截。

## PAY-04 公式计算与规则校验 · PRD 48 · 清单 10 · 0007

- **原型**　`Rules.vue` 转 `FormulaEditor.vue`。可选已有版本、手工输入公式、插入工资字段，或由 `formulaBook.ts` 读取工作表、选择公式单元格、展开本表引用并映射工资字段。`rules.ts` 计算受限表达式，按时薪员工对照步骤和实发变化。PAY-04 中有权经办可将通过的表达式用于当前可编辑批次，并经 `session.revise` 触发重新预检。切换批次、修订、公式或人员后旧试算失效。[PAY-25](prototype-23-25.md#L32) 允许编辑和预演，禁止采用到工资批次。
- **正式前端部分完成**　`rules` 的 `PayrollRuleList.vue` 转公式编辑（历史引用），通过 `PayrollPlanCheck.vue` 校验、`PayrollRuleTrials.vue` 核对算例，再送独立批准。未见从工资公式模板选单元格、映射字段再转换为正式受控表达式的完整操作。导入工资数据的表格预检与此不同，缓存金额不能代替公式，正式批次必须采用已批准规则。导入时还须核对原式、来源工作表和单元格、字段或显式常量的映射，无法转换的引用应列明原因。
- **服务及数据**　`/rules/validate-plan`、`/rules/sandbox`、`/rules/trials`、`/rules/trials/{id}/propose` 至 `/versions/{id}/review`。`paycalc/plan.go`、`formula.go` 和 `rules_controlled_eval.go` 校验依赖、单位和计算步骤。026 的 `pay_rule_trials` 以范围和证据摘要唯一，保存 `cases_body`、`evaluation_body`，试算通过才可提案，`proposal_version_id` 唯一关联方案版本。
- **旧版与证据**　`customer-payroll-engine.mjs`、`code/app/payroll-source-formulas.mjs` 与 `payroll-formula-core.test.mjs`。[记录 398–401](acceptance.md)为 Chrome 表单与 PostgreSQL 同一 19 函数算例，[549](acceptance.md)为管理端实操。待复跑批准规则、失效日期、未定义变量及单位不一致，逐步比对相同输入和舍入后的重复结果。

## PAY-05 工资试算与逐项对账 · PRD 49 · 清单 11 · 0007

- **原型**　`monthly.ts` 和 `workflow.ts` 按「建批 → 名单 → 导入或沿用 → 工时与奖金 → 预检 → 试算 → 差异 → 调整 → 复核 → 锁薪 → 财务导出 → 工资单发布 → 成本分析」提示下一步。`Process.vue` 支持按姓名、工号、门店和差异筛选，下载预检异常。`PayDetail.vue` 展开「工资明细、计算来源、调整与审批」及单人下载。
- **正式前端部分完成**　`calculate` 经名单和来源检查（历史引用）、`PayrollBatches.vue` 查逐项结果、登记差异并提交。`review` 负责独立复核、退回和锁薪。月度进展（历史引用）按名册和工资批统计，批次详情（历史引用）有逐项对照与批次下载。名单、来源核对已在预检后分别确认，仍需验证切换账号后的进度与依据能否回读，核对每类缺口的返回路径。原型可一次填写多名员工的同一说明，正式复核须保留逐项归因及授权依据。
- **服务及数据**　`GET /batches/{id}`、`POST /batches/{id}/actions/{action}` 和 `GET /batches/{id}/reconciliation.csv`。`worker.go`、`pilot_reconciliation.go` 和 `confirmation_calculation.go` 读取版本、计算并复核。`pay_revisions` 以批次和修订为主键，保存方案、来源、模板关联及快照、结果。`pay_difference_resolutions` 结合雇佣、项目和来源留存处置。
- **旧版与证据**　`customer-payroll.mjs`、`payroll-history.mjs`、`customer-payroll.test.mjs`。[记录 523](acceptance.md)为隔离环境各角色经 Chrome 实办四份雇佣六笔分录、三批锁薪并发布，个人例外批曾退回、重算和再次送审。待核试点全员财务明细、已核零与缺失、差错定位及重算。汇总相等不能替代逐项核对。

## PAY-06 已核考勤采用 · PRD 50 · 清单 12 · 0005

- **原型**　准备算薪数据 → 核对工时。`Inputs.vue` 按当月名单匹配 `TIME-14` 已封存记录，选择采用或在影子批预演，可返回核勤复核。`session.outdated` 发现来源被撤销或换版后，草稿可撤销过期采用，已送审需先退回。生产核对须找回原签认值，缺少原记录时不可按零工时恢复。
- **正式前端部分完成**　`calculate` 的月度数据准备由 `PayrollImports.vue` 导入，来源选择（历史引用）处理冲突，`PayrollSourceChecks.vue` 核对建批缺口。冲突面板无法代替全部工时明细及采用回执。
- **服务及数据**　`/imports`、`POST /sources/selection-preview`、`POST /versions` 的 `sourceSelections`。`source_selection_groups.go` 检查雇佣、指标和期间重叠，分钟、秒、天分别核对。确认时 `time_source_adoption.go` 复查跨批采用，004 的 `pay_source_adoptions` 主键为批次、义务、来源和来源版本。
- **旧版与证据**　`advanced-time-v2.mjs`、`payroll-source.mjs`、`leave-payroll.mjs` 及 `leave-payroll.test.mjs`。[记录 244–246](acceptance.md)、[449](acceptance.md)含 Chrome 切换已核候选、HTTP 替代净差和分段验证。待接入正式已核考勤与外部基线，同月分别验证计薪天、实际和核定工时、加班及支付单位。

## PAY-07 跨模块薪项采用与防重 · PRD 51 · 清单 13 · 0006

- **原型**　准备算薪数据 → 采用薪项。`Inputs.vue` 列出 `PERF-11`、`TIME-21`、`LRN-08`、`DOR-06` 及新增 `PER-11` 合同现金条款的已核业务候选，按授权回到来源单据。绩效替代原奖金额，住宿扣结与其他薪项按同一事项差量变更。原型中的固定映射和本地状态变更不替代正式采用回执。
- **正式前端部分完成**　`calculate` 的来源版本、采用选择和来源检查（历史引用）共用导入与预检。仍需补齐各上游实际授权回执及挂起后的处置入口。
- **服务及数据**　`/sources/selection-preview`、`/versions`、`/batches/preflight` 及确认动作。`source_selection.go`、`preflight_sources.go`、`adoption.go`、`confirm.go` 检查来源和稳定义务。`pay_adopted_sources` 以集团、法人和义务为主键，`root_batch_id` 指向根批次，来源改名或修订不能新增付款义务。
- **旧版与证据**　`performance-payroll.mjs`、`contract-payroll.mjs`、`learning-payroll.mjs` 及 `payroll-formula-cross-module.test.mjs`。[记录 244–245](acceptance.md)、[426–427](acceptance.md)含 Chrome 核准奖金采用和 23 组 HTTP 核对。待用已核绩效、合同、培训、住宿、费用、福利及派遣逐类验证双入口、改名、拆批、重算和挂起，预演不得入正式工资。

## PAY-08 固定津贴、浮动薪项与补扣 · PRD 52 · 清单 14 · 0007

- **原型**　准备算薪数据 → 补发扣减。`Inputs.vue` 选员工及方向，填写正金额和依据，对照当前实发、调整后实发和本次累计补扣。原型按序号、理由及数值防重，将方向、金额与依据记入调整历史。改动后退回预检，已送审先退回或撤回，锁薪后才走更正。
- **正式前端部分完成**　`calculate` → 月度数据准备 → `PayrollVersions.vue` → `PayrollSourceRoster.vue`。原来只显示调整笔数。已批准的可调整来源行现可直接点「补发扣减」，或打开「拟定来源修订」后点「登记补扣」。本轮补扣登记（历史引用）按员工、已核项目和原表记录选择，填写增减金额或重新核定的总额、核定单号与原因。清单和复核（历史引用）对照原金额、方向及调整后金额。正式页面不预估实发。已锁工资另走薪资更正。
- **服务及数据**　`GET /imports/{id}` 回读 `pay_imports.report` 中本月已授权的明细，`POST /versions` 的 `kind=source` 和 `body.adjustments` 随来源送审。`setup.go` 先展开导入、处理来源选择，再由 source_adjustments.go（历史引用） 比对雇佣、项目、原义务、版本、原值及证据，禁止重复和直接调整地区法定来源。`pay_versions.body` 保存原记录与调整，`worker.go` 重放，原始记录不改写。增减的是薪项金额，实发方向以批准方案和服务端试算为准。
- **旧版与证据**　`customer-payroll.mjs` 的 `editRowInputs` 和 `customer-payroll.test.mjs`。后端测试（历史引用）覆盖冲突和保留项目，[历史接口记录](acceptance.md)含选定奖金来源后调整的影子试算。前端组件测试（历史引用）验证 10 个补扣场景，连同原名单选择和原件核对共 23 例通过，接口用内存回执。现有契约仅支持调整已有货币来源，未能匹配到薪项名称时按原表坐标和原额核对。仍需经办、复核、重读、试算验证正数补发和扣减、重复房补、原额过期与已确认工资不变。

## 与地区核定的交叉核对

- `policyReview.ts`、`Rules.vue` 根据所选台账和版本重置输入，按原记录保留核对历史、内部下载及操作人。新原型还会在某些记录缺值时回填示例金额。正式经办核对签认原件，未知金额显示待核，真实零值保留，切换员工后清掉此前实缴资料。
- [PAY-14、15](prototype-14-18.md#L9) 接入工资来源时需逐项核对个人扣项和公司承担。原型把累计税额减去前期已缴及抵减，仅供演示。正式 内地个税计算（历史引用） 依据已签认规则核累计税与累计已扣，实际缴款按凭据另行对账。原型固定费率、默认值和简化公式不进入正式计算。
- 提交前核对（历史引用）按签认原件显示基数、费率、双方实缴、期初与本期税务资料。更正须重选复签文件。表单测试（历史引用） 10 例含重选后只提交新材料。来源匹配（历史引用）另验换版、人员及期间不符和重复采用。两组均有本机组件或函数测试，接口替身不证明正式工资已采用，仍须以真实审批、核算和缴费回执分开验收。

## 计薪来源调整复验

2026-12-14 隔离 PostgreSQL 的 2028 年 4 月样本。工资核算中使用「月度数据准备」的「补发扣减」，选择 0428 的门店奖金，在原 200.00 港元基础上补发 1.25 港元。提交核准依据和原因，另一账号复核。重新登录后核对批准版保留 201.25 的补扣清单。方案配置岗单独建模板和工资方案，独立批准后由经办预检，问题 0 项。真实试算应发、实发和成本均为 201.25 港元，员工扣项和雇主另承担均为 0。没有向原工资重复增加整笔奖金。此次验证未办理实际付款。资料准备和审批的本机证据见[地区核算复验](prototype-14-18.md#地区台账和工资试算复验)同目录的 `〔附件〕`、`〔附件〕` 和 `〔附件〕`。

## 两地核定工资锁薪及导出

2026-12-14 补验 PAY-01、05、10、11、13 至 17、23、24 的[两地工资复核、确认与财务核对](acceptance.md)。计划的业务版本、生效期、已确认工资的姓名和实际薪项按同次试算读取。导出预览区分本次补扣和累计结果。正式签认、实缴及外部渠道仍待验证。

### 2026-12-15 岗位复查

PAY-02、03、05 已实测普通经办按业务名、生效日选中方案并带入分配，未向经办返回方案正文。见[方案分配及两地缴费和给薪核对](acceptance.md)。

## 名单分配和跨页核对

对照方案分配和工资核算。经办选默认方案、批准名单及模板，按交接店添加门店规则，再跨页批量选择个人例外。批量选择（历史引用）沿用已授权预检人员，保留已有规则，复用预演、送审及分批接口。勾选两项经办核对后才可提交。见[12 人按最终方案分批](acceptance.md)。

## 分配建批和回读

2026-12-15，PAY-03、05。按原型分配结果查看对应工资。整组建批或撤回后在原申请回读，父页刷新期间不沿用上一次的可办理状态。待核资料换版可打开本批使用的原申请。已退回且原依据仍适用时直接重新试算。见[原申请实测](acceptance.md)和[经办步骤](薪酬经办操作说明.md#分批后资料换了怎么办)。

## 定调薪工作簿

PAY-02、09。按原型人员的用工类型、定薪的生效日及旧系统工资档案办理顺序，补充中文模板（历史引用）。仅通过唯一工号和当前已批名单确认身份。多任职、跨门店以及指定等级仍按员工档案与原有明细流程办理。中文表按元、旧表按分，预检和历史统一以元显示。[隔离验证](acceptance.md)包含前导零、两段定薪与跨岗复核。
