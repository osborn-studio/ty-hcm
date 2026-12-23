# 历史页面设计目录

> **历史需求研究与方案。** 仅供版本追溯，未确认与当前项目一致。原设计中的适用政策、地区规则和计划路由不得直接用于当前部署或签收。移除外部地址、证据附件及受限来源。

源为原页面设计目录 pages.json 中 90 页的业务字段。HR02 与 HR03 指早期方案，不能用来替代 104900 的独立详情稿。下列地址仅为当时提出的页面路径。

[早期人事设计](people.md) · [104900 详情资料](../../../../../../../plans/104900/0004-详情设计汇编.md)

## PY01 工资计算

从工资批次完成名单、输入校验、试算、差异、复核与确认；首页显示四项高频捷径。

**历史路径**　/payroll/calculations

## PY02 工资项目

维护工资项目性质、公式依赖、变量取数、精度、版本和受控高级规则。

**历史路径**　/payroll/items

## PY03 薪酬方案

配置工资组、日历、人群及CN/HK规则包；公司可单启用或双启用。

**历史路径**　/payroll/schemes

**子视图**　工资组与日历、适用关系、CN规则、HK规则、主体币种、公司门店体系启用、审批版本

## PY04 薪资档案

按真实工作关系维护定薪、调薪及支付配置，保留有效历史。

**历史路径**　/payroll/profiles

## PY05 考勤与其他输入

核对考勤、合同、人工和外部核定来源，明确采用范围及替代关系。

**历史路径**　/payroll/inputs

## PY06 绩效与奖金采用

将获批奖金映射到工资项，控制正式额度、跨批次防重和净补差。

**历史路径**　/payroll/performance-adoptions

## PY07 学习与资格采用

核对考证奖励、课酬和持续技能津贴的批准依据及工资采用。

**历史路径**　/payroll/learning-adoptions

## PY08 住宿福利与费用采用

采用获准住宿福利及个人费用；工资确认扣结与净工资支付分开。

**历史路径**　/payroll/housing-adoptions

## PY09 社保公积金与保险

办理内地参保资格、基数、增减员、补差、账单和实缴对账。

**历史路径**　/payroll/cn-contributions

## PY10 香港MPF

区分常规和餐饮临时雇员、计划、供款期、清单及回执。

**历史路径**　/payroll/hk-mpf

## PY11 税务申报

按体系办理内地个税或香港雇主申报、回执、缴款及更正。

**历史路径**　/payroll/tax-filings

**子视图**　内地个税、香港雇主申报、更正回执、缴款对账

## PY12 复核补差与关账

统一定位工资复核、追溯离职补差、锁定解锁及下游影响。

**历史路径**　/payroll/review-adjustments

## PY13 工资发放

管理稳定个人资金义务、审批、银行文件和逐笔结果，不把导出当已付。

**历史路径**　/payroll/disbursements

## PY14 工资单

管理发布及本人查看同一工资单事实，按角色展示模板或本人已发布内容。

**历史路径**　/payroll/payslips

## AT01 排班工作台

在同一草稿做日周月视图、手动画线、Ctrl复制、校验及发布。

**历史路径**　/attendance/schedules

## AT02 班次与休息

维护标准临时班次、休息段和可配置颜色；状态另有文字。

**历史路径**　/attendance/shifts

## AT03 岗位需求与排班规则

维护需求覆盖、班组自排资格及工时规则，不把人员维度和排法混成互斥模式。

**历史路径**　/attendance/demand-rules

## AT04 调班与跨店支援

办理调班互换替班及借调支援，保留派出接收、期间和回归。

**历史路径**　/attendance/shift-support-changes

## AT05 原始打卡

按来源查看不可改原卡、设备事件和解释版本，区别平台核算结果。

**历史路径**　/attendance/punch-events

## AT06 异常与补卡

核缺卡迟早到、无班卡、离线漂移和本人补卡；不改原始载荷。

**历史路径**　/attendance/exceptions

## AT07 考勤日报

HR核对一人一关系一工作日，穿透每班段及来源，支持授权调整版和Excel。

**历史路径**　/attendance/daily-reports

## AT08 考勤月报

核对日报汇总和月调项或外部核定基线，为算薪唯一采用提供版本。

**历史路径**　/attendance/monthly-reports

## AT09 假期台账与报表

查发放批次、预占核销、延期结转到期与离职余额；报表和计薪采用列P0。

**历史路径**　/attendance/leave-ledgers

## AT10 假期与加班规则

维护法定客户必要规则、资格和单位，按版本预演；高级算法细则仍须专项细化。

**历史路径**　/attendance/leave-overtime-rules

## PF01 考核计划与工作台

发起简易或多角色考核，追踪本期缺项待评待审和奖金任务。

**历史路径**　/performance/plans

## PF02 指标与模板

维护指标单位、权重、公式、考核表及奖金模板，不改运行中冻结版本。

**历史路径**　/performance/metrics-templates

## PF03 目标与进展

制定确认目标、跟进沟通与变更；简易客户可省略该阶段。

**历史路径**　/performance/goals

## PF04 绩效数据

核门店经营指标、学习来源、任职责任片段及数据缺口。

**历史路径**　/performance/data

## PF05 评分与审核

自评互评、评分人上级审核、校准及结果审批各有阶段与权限。

**历史路径**　/performance/scoring

## PF06 成绩发布与申诉

发布经核准成绩、通知、本人确认申诉及更正版，不把通知当确认。

**历史路径**　/performance/results

## PF07 奖金试算与提案

保留A/B等方案对照，选择正式方案并批准真实奖金义务。

**历史路径**　/performance/bonus-proposals

## PF08 绩效设置

独立配置周期、评分角色、互评权重、等级、流程绑定和成绩通知。

**历史路径**　/performance/settings

## HR01 人事工作台

以授权范围的人事全貌查看人数结构、流动、编制及风险，穿透原单。

**历史路径**　/people/workbench

## HR02 人事花名册

唯一人员列表入口，人员与公司关系视图切换，不复制跨店人档。

**历史路径**　/people/roster

**角色范围**

~~~json
{
  "candidate_roles": [
    "group_hr",
    "company_hr",
    "store_manager",
    "recruitment",
    "payroll",
    "training"
  ],
  "scope_dimensions": [
    "person",
    "actual_relationship",
    "company",
    "history_interval"
  ],
  "role_is_not_a_grant": true,
  "server_predicate_ref": "AUTH_COMPLETE_GRANT"
}
~~~

**操作**

~~~json
[
  {
    "label": "查找人员",
    "permission_key": "HR02.1",
    "status": "design_requires_domain_command_and_server_authorization"
  },
  {
    "label": "保存列视图",
    "permission_key": "HR02.2",
    "status": "design_requires_domain_command_and_server_authorization"
  },
  {
    "label": "授权批量发起",
    "permission_key": "HR02.3",
    "status": "design_requires_domain_command_and_server_authorization"
  },
  {
    "label": "导入预检",
    "permission_key": "HR02.4",
    "status": "design_requires_domain_command_and_server_authorization"
  },
  {
    "label": "导出",
    "permission_key": "HR02.5",
    "status": "design_requires_domain_command_and_server_authorization"
  }
]
~~~

**筛选**

~~~json
{
  "fuzzy_fields": [
    "授权对象名称",
    "稳定编号",
    "授权业务别名"
  ],
  "exact_and_range_filters": [
    "集团品牌门店部门",
    "岗位职级",
    "人员或关系视图",
    "观察日",
    "入离转区间",
    "资料缺口"
  ],
  "inherited_context": [
    "group_id",
    "观察日或业务期间",
    "当前授权范围"
  ],
  "sensitive_search_requires_explicit_grant": true,
  "query_filtering": "required_on_server_before_returning_candidates_counts_or_results"
}
~~~

**字段规则**

~~~json
{
  "profile": "FIELD_THREE_AXES",
  "sensitive_domains": [
    "个人档案",
    "身份",
    "联系方式",
    "薪资摘要"
  ],
  "export_permission_independent": true
}
~~~

**关联跳转**

~~~json
[
  {
    "target": "HR03",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "HR07",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "HR08",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "HR10",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "HR11",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "RT06",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  }
]
~~~

## HR03 员工全貌

永久身份下按授权关系与时间查看全部历程，各模块回到权威记录。

**历史路径**　/people/persons/:person_id

**角色范围**

~~~json
{
  "candidate_roles": [
    "group_hr",
    "company_hr",
    "store_manager",
    "payroll",
    "training",
    "employee",
    "outsourced_employee"
  ],
  "scope_dimensions": [
    "person",
    "actual_relationship",
    "history_record_scope"
  ],
  "role_is_not_a_grant": true,
  "server_predicate_ref": "AUTH_COMPLETE_GRANT"
}
~~~

**操作**

~~~json
[
  {
    "label": "切换关系时间",
    "permission_key": "HR03.1",
    "status": "design_requires_domain_command_and_server_authorization"
  },
  {
    "label": "查履历",
    "permission_key": "HR03.2",
    "status": "design_requires_domain_command_and_server_authorization"
  },
  {
    "label": "发起获准业务",
    "permission_key": "HR03.3",
    "status": "design_requires_domain_command_and_server_authorization"
  },
  {
    "label": "查看源记录",
    "permission_key": "HR03.4",
    "status": "design_requires_domain_command_and_server_authorization"
  }
]
~~~

**筛选**

~~~json
{
  "fuzzy_fields": [
    "授权对象名称",
    "稳定编号",
    "授权业务别名"
  ],
  "exact_and_range_filters": [
    "当前或全部授权经历",
    "关系",
    "业务期间",
    "模块",
    "来源状态"
  ],
  "inherited_context": [
    "group_id",
    "观察日或业务期间",
    "当前授权范围"
  ],
  "sensitive_search_requires_explicit_grant": true,
  "query_filtering": "required_on_server_before_returning_candidates_counts_or_results"
}
~~~

**字段规则**

~~~json
{
  "profile": "FIELD_THREE_AXES",
  "sensitive_domains": [
    "全档案按字段分权",
    "薪资",
    "健康",
    "纪律",
    "银行"
  ],
  "export_permission_independent": true
}
~~~

**上下文**　person_id

**子视图**　概览、基础档案与工作履历、任职合同、考勤假期、学习绩效、薪酬服务、手续文档审计

**关联跳转**

~~~json
[
  {
    "target": "HR07",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "HR08",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "AT07",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "AT09",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "PY04",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "PY14",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "PF06",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "RT10",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "HR10",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "HR11",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  },
  {
    "target": "SV09",
    "binding": "current_authorized_object_and_relation_or_explicit_scope",
    "must_reauthorize_target": true,
    "preserve_return_query_and_position": true
  }
]
~~~

## HR04 人事组织架构

同入口切换树图、关系网、清单与部门岗位维度，节点可点。

**历史路径**　/people/organization

## HR05 组织详情

组织全貌作为详情：人员、岗位编制、流动及模块摘要；门店设置在此。

**历史路径**　/people/organizations/:organization_id

**上下文**　organization_id

**子视图**　基本资料及门店设置、可见人员、部门岗位编制、流动合同证照、考勤假期、学习绩效、授权成本及来源

## HR06 部门岗位与编制

从集团到门店维护部门档口岗位职级与岗位/部门编制。

**历史路径**　/people/positions-establishment

## HR07 入转调离

办理入职转正调动离职复聘，未来生效、并发编制及下游任务可查。

**历史路径**　/people/lifecycle

## HR08 人事合同

统一合同台账及待签续签变更，不将任职事件自动视为签约。

**历史路径**　/people/contracts

## HR09 门店证照

独立查询门店经营证照、办理用证、到期及配置，不复制个人资格。

**历史路径**　/people/store-licenses

## HR10 个人证件与岗位资格

个人健康/职业证件与内部技能认定分来源展示，岗位要求可查差距。

**历史路径**　/people/credentials-qualifications

## HR11 物品领用

按客户自设用途做简单采购入库、领用出库、退回和统计，福利仅一种用途。

**历史路径**　/people/item-issues

## HR12 合同到期提醒

独立期限工作清单，续签草稿/已读不关闭实际未办事项。

**历史路径**　/people/contract-reminders

## RT01 招聘需求与职位

由编制需求建立职位、渠道及招聘进度，候选与员工身份衔接。

**历史路径**　/talent/recruitment-jobs

## RT02 候选人

管理授权候选、简历筛选及重复匹配，不混成人事花名册。

**历史路径**　/talent/candidates

## RT03 面试与Offer

安排面试评价及版本化Offer核准签收，成功录用再转待入职。

**历史路径**　/talent/interviews-offers

## RT04 待入职

核资料及入职准备，正式入职回同一人事生命周期服务。

**历史路径**　/talent/preboarding

## RT05 课程资源

维护课件与课程版本、审核发布；课程可独立使用不强制绑考试。

**历史路径**　/talent/courses

## RT06 学习任务与培训班

分派报名、组织多场次培训签到补签补训、结业及费用学时核定。

**历史路径**　/talent/learning-classes

## RT07 带教与实操

导师安排实操检查、证据、评定复核，结果回学习档案。

**历史路径**　/talent/practical-coaching

## RT08 题库与试卷

审题、模板、固定/随机组卷及快照，不把题库维护权开放给考生。

**历史路径**　/talent/questions-papers

## RT09 考试与阅卷

考试任务、本人作答、自动保存交卷及分配阅卷复核按角色分界。

**历史路径**　/talent/exams

## RT10 成绩与资格应用

发布成绩申诉补考及内部资格认定，目标业务预演采用与回执独立。

**历史路径**　/talent/learning-results

## SV01 用工工作台

HR/供应商按角色看需求缺员、资质、核勤对账和资金待办。

**历史路径**　/services/workforce

## SV02 供应商

维护法定主体、资质、服务范围及独立收款资料版本。

**历史路径**　/services/suppliers

## SV03 服务合同与价目

保存真实雇主、法定项目付款方、受托执行方职责和版本化计费公式。

**历史路径**　/services/contracts-rates

## SV04 用工需求与订单

需求审批、全部或部分接单及缺员补员，预算与真实到岗分开。

**历史路径**　/services/workforce-orders

## SV05 人员派驻与到退场

统一人员提报核验、派驻跨店任务、实际到退场及历史。

**历史路径**　/services/assignments

## SV06 工时与服务对账

核准事实按服务用途采用，分桶计量、双方差异、试算与累计目标确认。

**历史路径**　/services/reconciliation

## SV07 发票与供应商付款

区分服务应付、代发资金、发票、占用和逐笔实付；稳定资金防双付。

**历史路径**　/services/invoices-payments

## SV08 宿舍工作台

房屋卡片/列表/示意图查位置月租住户，按期间穿透房间床位和员工。

**历史路径**　/services/housing

**子视图**　房屋卡片、列表、本地楼栋房间示意、床位时间轴、点击房屋详情

## SV09 入住调宿与退宿

申请、预约、实际入住换宿退宿交接与清洁可用分开。

**历史路径**　/services/housing-stays

## SV10 租赁合同与房东收付

独立房东合同应付和押金，不与个人住宿收费混同。

**历史路径**　/services/housing-leases

## SV11 抄表费用与住宿账单

核水电来源、人夜分摊、福利个人承担、账单收付及工资采用。

**历史路径**　/services/housing-bills

## SV12 报修与检查

轻量报修检查、分派验收及物品交接，修好不自动等于已收费。

**历史路径**　/services/housing-maintenance

## RP01 报表目录与查看

集中查找已有业务报表，打开所属权威报表页或带口径的只读查看。

**历史路径**　/reports/library

## RP02 自定义报表

在获准语义数据集内选字段维度指标、筛选分组并授权发布，不开放任意SQL。

**历史路径**　/reports/designer

## RP03 人力成本与财务对账

工资/单位承担/服务费组成去重，门店分摊与计提实付外部入账各有口径。

**历史路径**　/reports/labor-cost-reconciliation

## SY01 操作人员

建停账号、绑定人或供应商联系人、分配有期限角色，员工和账号不互造。

**历史路径**　/settings/operators

## SY02 角色与功能权限

独立设置菜单与动作能力及职责冲突，权限配置不等于拥有业务数据。

**历史路径**　/settings/function-permissions

## SY03 数据权限

配置集团公司门店、本人关系、历史及供应商合同范围与拒绝优先。

**历史路径**　/settings/data-permissions

## SY04 字段权限

隐藏/脱敏/明文、编辑、阶段必填三轴与导出权独立，校验派生泄漏。

**历史路径**　/settings/field-permissions

## SY05 授权预演

用虚构或获准样例账号对象解释有效授权及拒绝，不靠菜单隐藏验收。

**历史路径**　/settings/authorization-preview

## SY06 表单设计

维护同一字段字典及业务对象绑定，PC/手机分步表单共用Schema。

**历史路径**　/settings/forms

## SY07 审批流设计

统一条件找人、会签代理及生效处理器，仿真发布不改变已发实例。

**历史路径**　/settings/workflows

## SY08 流程监控与审计

查审批与生效执行分离状态、失败恢复、敏感变更和导入导出审计。

**历史路径**　/settings/process-audit

## SY09 制度编码与导入模板

统一字典编码、法定/客户必要规则、业务模板及导入映射版本，业务设置仍可直达。

**历史路径**　/settings/policies-templates

**子视图**　制度字典与编码、模块政策及通知规则、业务模板、导入模板及字段映射、版本发布与影响

## SY10 门户与工作台配置

配置角色PC/手机组件及快捷入口，不改变底层角色和业务授权。

**历史路径**　/settings/portals

## IG01 应用连接

独立配置钉钉飞书企微、招聘电子签及获准薪税财务/AI连接的实际能力。

**历史路径**　/integrations/connections

## IG02 组织与人员对照

按企业应用ID类型和有效期对照组织人员，供应商和设备号不直接当永久人。

**历史路径**　/integrations/identity-mappings

## IG03 考勤设备与采集回写

按端点/机型管理原卡结果读取和可选回写，设备只读不默认开门下模板。

**历史路径**　/integrations/attendance-devices

**子视图**　端点能力授权、设备网关及有效绑定、读取与回补、可选回写及副作用、验证清单

## IG04 消息通知与回执

配置渠道投递及平台待办审批适配，业务已读、批准、生效不由消息回执决定。

**历史路径**　/integrations/notifications

## IG05 同步批次与接口对账

查分页水位覆盖、隔离/失败/未知和重放回补，不把空列表当零出勤。

**历史路径**　/integrations/runs-reconciliation

## WP01 角色工作台

按已授权角色切HR、薪酬、店长、员工、供应商、宿管、财务及老板组件。

**历史路径**　/work

## WP02 办事大厅

搜已发布可发起表单：资料、请病假调休、加班补卡换班、合同、住宿、领用等。

**历史路径**　/work/forms

## WP03 我的申请

查本人/代理申请从送审到实际生效的状态，撤回补料与更正各有界。

**历史路径**　/work/applications

## WP04 我的待办与审批

统一处理评分、审核、签收、审批、整改等当前有权任务，消息只是入口。

**历史路径**　/work/tasks

## WP05 本人打卡

手机或获准PC终端绑定本人和真实工作关系，弱网待传与服务端回执可见。

**历史路径**　/work/punch

## WP06 全局搜索与最近访问

按同一术语找页面、授权对象与原单，计数候选和最近记录均实时重验权限。

**历史路径**　/work/search
