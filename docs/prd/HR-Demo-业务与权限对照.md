# HCM HR Demo 与本期业务、权限对照

2026-12-18 · [功能清单 v1.4](backend-feature-list.md#role-policy) · [总 PRD v1.4](backend-prd.md#role-policy) · [平台 v0.7](modules/PLAT-公共平台与权限体系-prd.md#roles) · [组织 v1.2](modules/ORG-人力资源规划与组织管理-prd.md#scope) · [项目技术蓝图](../architecture/HR-技术蓝图.md)

**本期决定。** 先复用 Holo 通用组织、用户、岗位、角色和权限管理，再在同一目录上适配 HR。业务参考为 12 月 9 日原始 HR Demo。企业初始化提供四个预设角色，支持企业自定义角色和个人完整授权。后附的 12 月 15 日入口矩阵只保留作回归样例。

## 1. 业务依据和项目选择

原始 Demo 路径为同级归档 `HR_项目全量归档_20261209/01_当前源码/ty-hr/code`。下表列出相对源码位置，便于评审时复查。

| 来源 | 核对结果 | HR 项目选择 |
| --- | --- | --- |
| Holo `identity/service/v1/tenant.proto`、`org_unit.proto` 和 `tenant_service.go` | 租户负责客户标识、管理员和订阅，组织单元另含租户标识、父节点和子树。开通租户与建立根是两个操作 | 合并开通体验，后台保留客户隔离。集团或单体根只填一次，客户业务端不管理租户订阅 |
| Holo 用户编辑抽屉 `views/app/opm/user/list/user-drawer.vue` | 用户可多选角色、组织、岗位 | 保留直接编辑。用户页与角色成员页共享授权变更，普通保存，高风险同页确认。账号归属与正式人事异动分开 |
| `app/services/hr-organization.mjs`、`db/207_tyhr_three_level_organization.sql` | 集团、品牌公司、门店有上下级关系，账套有单独关联，岗位可承接直属上级同一标准岗位，支持月度编制 | 默认一棵组织树、账套关联节点。支持单体及直管模式，明确企业级编号、核算归属、汇总去重、FTE 和招聘预占 |
| `frontend/src/pages/System.jsx`、`app/services/platform-authz.mjs` | 操作人员、角色、角色成员、完整授权、授权模拟分开。可增自定义角色，可授权角色或账号 | 既有角色保留。允许企业新建、复制、维护、分配、停用与按引用状态删除或归档。支持个人限时直授及单人授权模拟 |
| `app/services/platform-core.mjs` | 资源、动作、范围、字段和期限须由一条授权满足 | 落实到菜单、功能、数据、字段、流程。单条授权独立判定，显式拒绝和自然人回避优先。配置管理不自动带来薪资权限 |
| `app/services/test-accounts.mjs` 和 12 月 15 日的四角色交互原型 | 测试身份、原型账号和业务角色目录有不同用途 | 不导入测试身份、模拟切换或角色数量限制。四个预设来自本项目决定，新增角色不受原型入口列数限制 |

## 2. 四个预设和企业分工

以下 23 个薪酬分组只用于对照旧版样例。实际启用以本批次核准模板为准。表中分组数不能直接转换为员工权限。

| 角色 | 编码 | 薪酬回归分组 | 典型办理 |
| --- | --- | --- | --- |
| 管理层 | `hcm:management` | 6 组，approvePlan、approveTemplate、approveSource、review、confirm、cost | 审核方案、模板和资料，独立复核、确认锁薪及查成本汇总 |
| HR 专员 | `hcm:hr` | 5 组，configure、template、intake、operate、publish | 办理组织人事、假勤，准备计薪资料、试算、送审、更正与发布 |
| 普通员工 | `hcm:employee` | 1 组，employee | 本人的已发布工资单、年度税参考和异议 |
| 系统管理员 | `platform:admin` | 0 组 | 在可管理的账套内办理用户、权限和审计，管理资格另行核准 |

另外 11 组默认关闭，包含成本明细及编审 3 组、发放与核对 4 组、期间关账 4 组。详见[完整分组与动作](backend-prd.md#company-examples)。试算、送审、更正、下载等子动作逐一核准。新增角色可按职责配置，不自动复制成员、个人范围或管理资格。

**门店示例。** 甲、乙共同使用企业新增的店长角色，各管一家门店。临时直接给甲授权乙店的考勤查看与异常处理一个月。模拟须显示甲无乙店工资明细及导出权，实际请求也应拒绝。到期后仅撤去临时授权，原店范围保留。

## 3. 已有 HR 能力如何整合

| 当前依据 | 复用和调整 |
| --- | --- |
| [现有组织模型](../../src/backend/app/admin/service/internal/data/ent/schema/org_unit.go)、[服务注册](../../src/backend/app/admin/service/internal/server/http.go) | 核对 Holo 组织、岗位、用户及成员关系依赖，先接通通用服务与管理页面，再加 HR 映射与历史。保留组织编号 |
| [账号接口记录](../endpoints/modules/PLAT-api-and-sequence.md)、[旧版设计](../dataflow/modules/PLAT-db-and-flow.md) | 复用账号启停、人员绑定历史、管理资格、会话失效和审计。通过编辑目标用户增设管理员，保留管理连续性校验 |
| [角色目录](../../src/backend/app/admin/service/internal/roles/list.go)、[角色写入](../../src/backend/app/admin/service/internal/roles/change.go)及[现有前端](../../src/frontend/admin/vue-vben/apps/admin/src/views/hcm/roles/role-form.ts) | 保留企业自定义角色。预设业务权限可修订与恢复。旧界面限制和原型账号清单都不能替代实际权限判定 |
| [授权分配](../../src/backend/app/admin/service/internal/memberwrite/assignment.go)与[平台成员角色投影](../../src/backend/app/admin/service/internal/memberwrite/projection.go) | 保留跨账套的细分授权。用户页与角色成员页共用同一写入逻辑，不以角色多选框全量覆盖历史分配。单用户只读模拟和变更影响预览分别验收 |

<a id="transition"></a>

## 4. 存量客户和业务入口如何切换

1. 在隔离环境记录原企业、组织、账套、账号、人员绑定、全部预设与自定义角色、在用及预约授权、限制项、代理、审批引用和历史版本。
2. 按稳定编号核准企业与顶层组织。若试点资料包含按账套各建的集团根，先记录原编号、有效期间和目标节点，人工核准映射后再建立范围。旧事实保留原编号与版本，禁止按同名自动合并。
3. 同一客户原有自定义角色按原身份保留。核对停用、历史引用、范围、字段、期限、管理资格及实际允许和拒绝结果。不得强制转成四个预设，不得扩大授权。
4. 旧用户和角色入口保持可回退。正式切换前演练冻结写入、核准增量、统一切换和受控回退，不开放两套并行写入。出现角色遗失、权限扩大、重复核算、未结依赖或管理空档时阻止切换。
5. 逐项回读新旧角色成员、关联员工、管理人和审批结果。若需回退，先暂停候选入口，核对切换后新增数据，按已核准步骤恢复原入口并重验。实际实施见[计划 205963](../../plans/205963-20261218-plan.md)。

<a id="matrix"></a>

## 5. 12 月 15 日原型的历史入口矩阵

以下四列只回答旧原型中哪些默认账号能看到相应入口。按 168 个需求号重排，便于查找操作场景。不能以此表生成生产授权、限制新增角色，或向用户开放暂缓功能。

以 12 月 15 日原型的《角色与权限矩阵》为来源，按本期 PRD 的编号和批次重排。原型的管理层、HR 专员、普通员工、系统管理员分别可进入 17、141、10、20 项，存在重叠。162 个编号至少有一个默认入口，6 个需另行授权。IAM-02 在原型中称“功能数据字段授权”，此处用本期名称。点击编号查看该项办理条件。

“有”代表演示可见，“—”代表演示初值无此入口。企业自定义角色与个人授权按实际配置另验。H 项保持暂缓，审批和本人服务均须核验对应动作。

模板修订按稳定编码、需求号、子动作、适用批次、范围和签认版本核对。缺失或出现不可映射的权限时停止应用并保留原版。恢复预设不能恢复已撤回的成员范围。

### B0 · 12 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [IAM-01](backend-prd.md#iam-01) | 登录会话与账户停用 | — | — | — | 有 |
| [IAM-02](backend-prd.md#iam-02) | 角色管理与五维权限配置 | — | — | — | 有 |
| [IAM-03](backend-prd.md#iam-03) | 账套及组织范围隔离 | — | — | — | 有 |
| [IAM-04](backend-prd.md#iam-04) | 敏感字段保护 | — | — | — | 有 |
| [IAM-05](backend-prd.md#iam-05) | 职责分离与服务账号 | — | — | — | 有 |
| [IAM-06](backend-prd.md#iam-06) | 授权变更撤销与模拟 | — | — | — | 有 |
| [IAM-07](backend-prd.md#iam-07) | 操作审计与回溯 | — | — | — | 有 |
| [WF-01](backend-prd.md#wf-01) | 表单校验与草稿 | — | 有 | — | — |
| [WF-02](backend-prd.md#wf-02) | 提交冻结与重新送审 | — | 有 | — | — |
| [WF-03](backend-prd.md#wf-03) | 审批人解析与代理 | — | — | — | 有 |
| [WF-05](backend-prd.md#wf-05) | 批准执行及幂等恢复 | 有 | — | — | — |
| [UX-01](backend-prd.md#ux-01) | 角色工作台与常用入口 | 有 | 有 | 有 | 有 |

### B1 · 5 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [ORG-01](backend-prd.md#org-01) | 集团品牌与门店 | — | 有 | — | — |
| [ORG-02](backend-prd.md#org-02) | 业务主体与成本归属 | — | 有 | — | — |
| [ORG-07](backend-prd.md#org-07) | 业务角色与完整授权 | — | — | — | 有 |
| [ORG-08](backend-prd.md#org-08) | 授权期限代理与撤销 | — | — | — | 有 |
| [ORG-06](backend-prd.md#org-06) | 组织历史与人数口径 | — | 有 | — | — |

### B2 · 9 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [PER-01](backend-prd.md#per-01) | 永久人员编号 | — | 有 | — | — |
| [PER-02](backend-prd.md#per-02) | 人员识别与重名核对 | — | 有 | — | — |
| [PER-03](backend-prd.md#per-03) | 雇佣任职与借调 | — | 有 | — | — |
| [PER-09](backend-prd.md#per-09) | 人事资料导入 | — | 有 | — | — |
| [PER-06](backend-prd.md#per-06) | 入职与招聘交接 | — | 有 | — | — |
| [PER-04](backend-prd.md#per-04) | 人事花名册 | — | 有 | — | — |
| [PER-05](backend-prd.md#per-05) | 员工全貌 | — | 有 | — | — |
| [PER-07](backend-prd.md#per-07) | 转正调动晋级与调薪 | — | 有 | — | — |
| [PER-08](backend-prd.md#per-08) | 离职复聘与结清 | — | 有 | — | — |

### B3 · 6 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [PER-10](backend-prd.md#per-10) | 合同台账 | — | 有 | — | — |
| [PER-11](backend-prd.md#per-11) | 合同条款与工资映射 | — | 有 | — | — |
| [TIME-12](backend-prd.md#time-12) | 已核外部工时导入 | — | 有 | — | — |
| [TIME-13](backend-prd.md#time-13) | 工时替换与差额更正 | — | 有 | — | — |
| [TIME-14](backend-prd.md#time-14) | 核勤复核与工资采用 | 有 | 有 | — | — |
| [RPT-03](backend-prd.md#rpt-03) | 批量导入与预检 | — | 有 | — | — |

### B4 · 24 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [PAY-02](backend-prd.md#pay-02) | 薪资档案与调薪 | 有 | 有 | — | — |
| [PAY-03](backend-prd.md#pay-03) | 工资项目与方案 | 有 | 有 | — | — |
| [PAY-04](backend-prd.md#pay-04) | 公式计算与规则校验 | 有 | 有 | — | — |
| [PAY-01](backend-prd.md#pay-01) | 工资批次与影子试算 | — | 有 | — | — |
| [PAY-09](backend-prd.md#pay-09) | 工资输入及历史导入 | 有 | 有 | — | — |
| [PAY-06](backend-prd.md#pay-06) | 已核考勤采用 | — | 有 | — | — |
| [PAY-07](backend-prd.md#pay-07) | 跨模块薪项采用与防重 | — | 有 | — | — |
| [PAY-08](backend-prd.md#pay-08) | 津贴补发扣减与调整 | — | 有 | — | — |
| [PAY-16](backend-prd.md#pay-16) | 香港工资与假期给薪 | — | 有 | — | — |
| [PAY-17](backend-prd.md#pay-17) | 香港强积金计算 | — | 有 | — | — |
| [PAY-05](backend-prd.md#pay-05) | 工资试算与逐项对账 | — | 有 | — | — |
| [PAY-10](backend-prd.md#pay-10) | 独立复核与确认更正 | 有 | — | — | — |
| [PAY-19](backend-prd.md#pay-19) | 离职结算预支与补差 | — | 有 | — | — |
| [PAY-20](backend-prd.md#pay-20) | 发放与申报任务 | — | — | — | — |
| [PAY-22](backend-prd.md#pay-22) | 薪酬关账与净差更正 | 有 | 有 | — | — |
| [PAY-11](backend-prd.md#pay-11) | 工资预览与财务导出 | — | — | — | — |
| [PAY-13](backend-prd.md#pay-13) | 工资单发布与异议 | — | 有 | 有 | — |
| [PAY-23](backend-prd.md#pay-23) | 人力成本归集与勾稽 | — | — | — | — |
| [RPT-07](backend-prd.md#rpt-07) | 历史数据迁移与对账 | — | 有 | — | — |
| [RPT-01](backend-prd.md#rpt-01) | 薪酬报表与工资单 | — | — | — | — |
| [RPT-02](backend-prd.md#rpt-02) | 导出预览保护及重传 | — | — | — | — |
| [RPT-04](backend-prd.md#rpt-04) | 异步导出与撤销 | — | 有 | — | — |
| [INT-04](backend-prd.md#int-04) | 回执校验与未知结果 | — | — | — | 有 |
| [INT-05](backend-prd.md#int-05) | 任务恢复与接管 | — | — | — | 有 |

### B5 · 23 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [ORG-03](backend-prd.md#org-03) | 部门档口与岗位职级 | — | 有 | — | — |
| [ORG-04](backend-prd.md#org-04) | 部门与岗位编制 | — | 有 | — | — |
| [ORG-05](backend-prd.md#org-05) | 组织架构图 | — | 有 | — | — |
| [ORG-09](backend-prd.md#org-09) | 外部编码与组织变更 | — | 有 | — | — |
| [PER-12](backend-prd.md#per-12) | 合同异动与到期提醒 | — | 有 | — | — |
| [TIME-01](backend-prd.md#time-01) | 核勤组与班次设置 | — | 有 | — | — |
| [TIME-02](backend-prd.md#time-02) | 周月排班工作台 | — | 有 | — | — |
| [TIME-03](backend-prd.md#time-03) | 排班批量复制 | — | 有 | — | — |
| [TIME-04](backend-prd.md#time-04) | 排班冲突与资格预检 | — | 有 | — | — |
| [TIME-05](backend-prd.md#time-05) | 班表发布与修订 | — | 有 | — | — |
| [TIME-06](backend-prd.md#time-06) | 调班换班与代班 | — | 有 | — | — |
| [TIME-07](backend-prd.md#time-07) | 跨店借调 | — | 有 | — | — |
| [TIME-15](backend-prd.md#time-15) | 假种与资格政策 | — | 有 | — | — |
| [TIME-16](backend-prd.md#time-16) | 假期余额与额度 | — | 有 | — | — |
| [TIME-17](backend-prd.md#time-17) | 假期单位与折算 | — | 有 | — | — |
| [TIME-18](backend-prd.md#time-18) | 请假审批与实际核销 | — | 有 | — | — |
| [TIME-19](backend-prd.md#time-19) | 事件假与资格补件 | — | 有 | — | — |
| [TIME-20](backend-prd.md#time-20) | 加班调休与给薪分配 | — | 有 | — | — |
| [TIME-21](backend-prd.md#time-21) | 假勤结果入薪 | — | 有 | — | — |
| [TIME-08](backend-prd.md#time-08) | 打卡与原卡对照 | — | 有 | — | — |
| [TIME-09](backend-prd.md#time-09) | 异常补卡与加班更正 | — | 有 | — | — |
| [TIME-10](backend-prd.md#time-10) | 考勤日报 | — | 有 | — | — |
| [TIME-11](backend-prd.md#time-11) | 考勤月报 | — | 有 | — | — |

### B6 · 19 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [PERF-01](backend-prd.md#perf-01) | 绩效方案与指标库 | — | 有 | — | — |
| [PERF-02](backend-prd.md#perf-02) | 经营与运营指标采集 | — | 有 | — | — |
| [PERF-03](backend-prd.md#perf-03) | 目标权重与保护规则 | — | 有 | — | — |
| [PERF-04](backend-prd.md#perf-04) | 跨店绩效与责任归属 | — | 有 | — | — |
| [PERF-05](backend-prd.md#perf-05) | 目标提交与多角色评分 | — | 有 | — | — |
| [PERF-06](backend-prd.md#perf-06) | 上级复核与校准 | — | 有 | — | — |
| [PERF-07](backend-prd.md#perf-07) | 成绩发布与申诉 | — | 有 | — | — |
| [PERF-08](backend-prd.md#perf-08) | 奖金算法与方案对比 | — | 有 | — | — |
| [PERF-09](backend-prd.md#perf-09) | 奖金资格与核算标准 | — | 有 | — | — |
| [PERF-10](backend-prd.md#perf-10) | 奖金申请与独立核准 | 有 | 有 | — | — |
| [PERF-11](backend-prd.md#perf-11) | 已核奖金入薪 | — | 有 | — | — |
| [PERF-12](backend-prd.md#perf-12) | 申诉改分与奖金净差 | — | 有 | — | — |
| [PERF-13](backend-prd.md#perf-13) | 绩效导入报表与导出 | — | 有 | — | — |
| [PERF-14](backend-prd.md#perf-14) | 绩效工作台 | — | 有 | — | — |
| [PAY-12](backend-prd.md#pay-12) | 工资总表调整重传 | — | 有 | — | — |
| [PAY-14](backend-prd.md#pay-14) | 内地社保公积金与保险 | — | 有 | — | — |
| [PAY-15](backend-prd.md#pay-15) | 内地个税累计计算 | — | 有 | — | — |
| [PAY-18](backend-prd.md#pay-18) | 香港薪俸税雇主申报 | — | 有 | — | — |
| [PAY-24](backend-prd.md#pay-24) | 人力成本分析与穿透 | 有 | — | — | — |

### B7 · 28 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [REC-07](backend-prd.md#rec-07) | 合同台账、模板与覆盖 | — | 有 | — | — |
| [REC-08](backend-prd.md#rec-08) | 纸签、电子签与归档 | — | 有 | — | — |
| [REC-09](backend-prd.md#rec-09) | 生效、续签、变更与终止 | — | 有 | — | — |
| [REC-10](backend-prd.md#rec-10) | 合同给薪与考勤联动 | — | 有 | — | — |
| [DOC-01](backend-prd.md#doc-01) | 持有人和类型规则 | — | 有 | — | — |
| [DOC-02](backend-prd.md#doc-02) | 台账、日期和适用范围 | — | 有 | — | — |
| [DOC-03](backend-prd.md#doc-03) | 新办、核验、续期与更正 | — | 有 | — | — |
| [DOC-04](backend-prd.md#doc-04) | 原件保管与借还 | — | 有 | — | — |
| [DOC-05](backend-prd.md#doc-05) | 到期待办及消息 | — | 有 | — | — |
| [DOC-06](backend-prd.md#doc-06) | 岗位与排班准入 | — | 有 | — | — |
| [DOC-07](backend-prd.md#doc-07) | 与培训、绩效和薪酬关联 | — | 有 | — | — |
| [DOC-08](backend-prd.md#doc-08) | 搜查、导出和外部核验 | — | 有 | — | — |
| [REC-01](backend-prd.md#rec-01) | 用人需求与编制 | — | 有 | — | — |
| [REC-02](backend-prd.md#rec-02) | 职位与来源收件箱 | — | 有 | — | — |
| [REC-03](backend-prd.md#rec-03) | 候选与应聘分开 | — | 有 | — | — |
| [REC-04](backend-prd.md#rec-04) | 面试与沟通 | — | 有 | — | — |
| [REC-05](backend-prd.md#rec-05) | Offer 版本与应答 | — | 有 | — | — |
| [REC-06](backend-prd.md#rec-06) | 待入职与正式入职 | — | 有 | — | — |
| [REC-11](backend-prd.md#rec-11) | 统计、权限与外部联调 | — | 有 | — | — |
| [LRN-01](backend-prd.md#lrn-01) | 课程与版本发布 | — | 有 | — | — |
| [LRN-02](backend-prd.md#lrn-02) | 分派、报名与培训班 | — | 有 | — | — |
| [LRN-03](backend-prd.md#lrn-03) | 实到、带教与纪律 | — | 有 | — | — |
| [LRN-04](backend-prd.md#lrn-04) | 题库、组卷与保密 | — | 有 | — | — |
| [LRN-05](backend-prd.md#lrn-05) | 考试状态与续答 | — | 有 | 有 | — |
| [LRN-06](backend-prd.md#lrn-06) | 判分、阅卷与申诉 | — | 有 | 有 | — |
| [LRN-07](backend-prd.md#lrn-07) | 岗位资格与时限 | — | 有 | — | — |
| [LRN-08](backend-prd.md#lrn-08) | 绩效、工资与金额采用 | — | 有 | — | — |
| [LRN-09](backend-prd.md#lrn-09) | 档案、提醒与外部学习 | — | 有 | 有 | — |

### B8 · 15 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [PAY-21](backend-prd.md#pay-21) | 银行支付与代发回执 | — | — | — | — |
| [PAY-25](backend-prd.md#pay-25) | 规则扩展与公式沙箱 | 有 | 有 | — | — |
| [WF-04](backend-prd.md#wf-04) | 流程模板会签与预演 | — | — | — | 有 |
| [WF-06](backend-prd.md#wf-06) | 待办已办及异常查询 | 有 | 有 | — | — |
| [WF-07](backend-prd.md#wf-07) | 通知投递与回执 | 有 | 有 | — | — |
| [UX-03](backend-prd.md#ux-03) | 全局搜索与组合筛选 | 有 | 有 | 有 | 有 |
| [UX-04](backend-prd.md#ux-04) | 列表分页与批量办理 | — | 有 | — | — |
| [UX-05](backend-prd.md#ux-05) | 单据和详情穿透 | — | 有 | — | — |
| [UX-06](backend-prd.md#ux-06) | 收藏与办事大厅 | 有 | 有 | 有 | 有 |
| [RPT-05](backend-prd.md#rpt-05) | 预置运营报表 | — | 有 | — | — |
| [RPT-06](backend-prd.md#rpt-06) | 自定义报表与定时生成 | 有 | 有 | — | — |
| [INT-01](backend-prd.md#int-01) | 连接与能力授权 | — | — | — | 有 |
| [INT-02](backend-prd.md#int-02) | 平台接口与外部契约 | — | — | — | 有 |
| [INT-03](backend-prd.md#int-03) | 同步分页与映射去重 | — | — | — | 有 |
| [INT-06](backend-prd.md#int-06) | 资料提取与人工核准 | — | — | — | 有 |

### H 暂缓 · 27 项

| 编号 | 功能 | 管理层 | HR 专员 | 普通员工 | 系统管理员 |
| --- | --- | --- | --- | --- | --- |
| [UX-02](backend-prd.md#ux-02) | 员工移动端办理 | — | — | 有 | — |
| [DOR-01](backend-prd.md#dor-01) | 房源至床位 | — | 有 | — | — |
| [DOR-02](backend-prd.md#dor-02) | 申请、分配与交接 | — | 有 | — | — |
| [DOR-03](backend-prd.md#dor-03) | 换退、离职与维修 | — | 有 | — | — |
| [DOR-04](backend-prd.md#dor-04) | 原始费用及计费依据 | — | 有 | — | — |
| [DOR-05](backend-prd.md#dor-05) | 分摊、发布与更正 | — | 有 | — | — |
| [DOR-06](backend-prd.md#dor-06) | 收费、扣结与退款余额 | — | 有 | — | — |
| [DOR-07](backend-prd.md#dor-07) | 宿舍待遇与成本 | — | 有 | — | — |
| [DOR-08](backend-prd.md#dor-08) | 本人门户、查询及接入 | — | 有 | 有 | — |
| [AST-01](backend-prd.md#ast-01) | 物品及用途目录 | — | 有 | — | — |
| [AST-02](backend-prd.md#ast-02) | 采购入库 | — | 有 | — | — |
| [AST-03](backend-prd.md#ast-03) | 申请与审批 | — | 有 | — | — |
| [AST-04](backend-prd.md#ast-04) | 实际出库和收货 | — | 有 | — | — |
| [AST-05](backend-prd.md#ast-05) | 退换、更正与补发 | — | 有 | — | — |
| [AST-06](backend-prd.md#ast-06) | 本人记录及成本 | — | 有 | 有 | — |
| [AST-07](backend-prd.md#ast-07) | 统计导出和承接 | — | 有 | — | — |
| [HRO-01](backend-prd.md#hro-01) | 供应商及准入 | — | 有 | — | — |
| [HRO-02](backend-prd.md#hro-02) | 服务合同、订单和预算 | — | 有 | — | — |
| [HRO-03](backend-prd.md#hro-03) | 永久人员、关系和派驻 | — | 有 | — | — |
| [HRO-04](backend-prd.md#hro-04) | 打卡与来源对照 | — | 有 | — | — |
| [HRO-05](backend-prd.md#hro-05) | 服务量核定与分摊 | — | 有 | — | — |
| [HRO-06](backend-prd.md#hro-06) | 价目与费用成本 | — | 有 | — | — |
| [HRO-07](backend-prd.md#hro-07) | 共享、争议与应付 | — | 有 | — | — |
| [HRO-08](backend-prd.md#hro-08) | 发票、预付与企业付款 | — | 有 | — | — |
| [HRO-09](backend-prd.md#hro-09) | 受托代算、资金用途与逐人代发 | — | 有 | — | — |
| [HRO-10](backend-prd.md#hro-10) | 门户、加密沟通及例外 | — | 有 | — | — |
| [HRO-11](backend-prd.md#hro-11) | 外部接入与结算扩展 | — | 有 | — | — |
